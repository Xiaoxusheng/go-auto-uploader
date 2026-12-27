package aitools

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"upload/internal/config"
	"upload/internal/fsutil"
)

const (
	auditFileName    = "ai_audit.jsonl"
	undoFileName     = "ai_undo_snapshots.json"
	maxUndoSnapshots = 10
	maxAuditFileSize = 8 << 20 // 8MB 滚动归档
)

// AuditEntry 单条 AI 调用审计记录。
type AuditEntry struct {
	ID         string `json:"id"`
	Time       string `json:"time"`
	Source     string `json:"source"`
	KeyID      string `json:"key_id"`
	KeyName    string `json:"key_name"`
	Scope      string `json:"scope"`
	Action     string `json:"action"`
	DryRun     bool   `json:"dry_run,omitempty"`
	OK         bool   `json:"ok"`
	ErrorCode  string `json:"error_code,omitempty"`
	Summary    string `json:"summary,omitempty"`
	ArgsBrief  string `json:"args_brief,omitempty"`
	DurationMs int64  `json:"duration_ms"`
	Undoable   bool   `json:"undoable,omitempty"`
}

// UndoSnapshot 写前自动保存的轻量配置/名单快照，支持一键撤销。
type UndoSnapshot struct {
	AuditID     string               `json:"audit_id"`
	Time        string               `json:"time"`
	Action      string               `json:"action"`
	Summary     string               `json:"summary"`
	Kind        string               `json:"kind"`                   // "config" | "builtin_urls" | "ext_streamers"
	ConfigState *config.Config       `json:"config_state,omitempty"` // 仅兼容旧快照，缺少写后版本时不执行整包覆盖
	Fields      map[string]undoField `json:"fields,omitempty"`
	AfterDigest string               `json:"after_digest,omitempty"`
	Pending     bool                 `json:"pending,omitempty"`
	Path        string               `json:"path,omitempty"`
	TextState   string               `json:"text_state,omitempty"`
}

// AuditStore 管理审计日志落盘查询与写前快照撤销。
type AuditStore struct {
	dataDirFn     func() string
	auditMu       sync.Mutex
	retentionDays func() int
	lastSweep     string
	undoMu        sync.Mutex
}

// NewAuditStore 创建审计与撤销管理器。
func NewAuditStore(dataDirFn func() string) *AuditStore {
	return &AuditStore{dataDirFn: dataDirFn}
}

func (s *AuditStore) auditPath() string {
	return filepath.Join(s.dataDirFn(), auditFileName)
}

func (s *AuditStore) undoPath() string {
	return filepath.Join(s.dataDirFn(), undoFileName)
}

// NewAuditID 生成全局唯一审计流水号。
func NewAuditID() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return fmt.Sprintf("aud_%s_%s", time.Now().Format("20060102_150405"), hex.EncodeToString(b))
}

// SetRetentionDays 在每次访问时取当前配置，修改后无需重启。
func (s *AuditStore) SetRetentionDays(days func() int) {
	s.auditMu.Lock()
	defer s.auditMu.Unlock()
	s.retentionDays = days
	s.lastSweep = ""
}

const archiveStamp = "20060102T150405.000000000"

// auditFiles 按新到旧枚举，只匹配本程序的归档与历史 .1 归档。
func auditFiles(p string) ([]string, error) {
	dir := filepath.Dir(p)
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	files := []string{p}
	prefix := filepath.Base(p) + "."
	for _, entry := range entries {
		if !entry.Type().IsRegular() || !strings.HasPrefix(entry.Name(), prefix) {
			continue
		}
		suffix := strings.TrimPrefix(entry.Name(), prefix)
		if _, err := time.Parse(archiveStamp, suffix); suffix != "1" && err != nil {
			continue
		}
		files = append(files, filepath.Join(dir, entry.Name()))
	}
	slices.Reverse(files[1:])
	return files, nil
}

// 按本地自然日保留今天及最近 N-1 天。每天首次访问、热更新天数时物理清理。
func (s *AuditStore) sweepLocked(p string) (time.Time, error) {
	days := 30
	if s.retentionDays != nil {
		if n := s.retentionDays(); n > 0 {
			days = n
		}
	}
	now := time.Now()
	cutoff := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).AddDate(0, 0, 1-days)
	stamp := p + "|" + cutoff.Format(time.DateOnly)
	if stamp == s.lastSweep {
		return cutoff, nil
	}
	files, err := auditFiles(p)
	if err != nil {
		return cutoff, err
	}
	for _, file := range files {
		if err := pruneAuditFile(file, cutoff); err != nil {
			return cutoff, err
		}
	}
	s.lastSweep = stamp
	return cutoff, nil
}

func pruneAuditFile(p string, cutoff time.Time) error {
	raw, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var kept bytes.Buffer
	expired := false
	for line := range bytes.Lines(raw) {
		var stamp struct{ Time string }
		if json.Unmarshal(line, &stamp) == nil {
			if t, err := time.Parse(time.RFC3339, stamp.Time); err == nil && t.Before(cutoff) {
				expired = true
				continue
			}
		}
		kept.Write(line)
	}
	if !expired {
		return nil
	}
	if len(bytes.TrimSpace(kept.Bytes())) == 0 {
		return os.Remove(p)
	}
	return fsutil.AtomicWrite(p, kept.Bytes(), 0o600)
}

// Append 追加审计日志，单个文件轮换后保留独立归档，避免覆盖保留期内的旧记录。
func (s *AuditStore) Append(entry AuditEntry) error {
	s.auditMu.Lock()
	defer s.auditMu.Unlock()
	p := s.auditPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	cutoff, err := s.sweepLocked(p)
	if err != nil {
		log.Printf("[AI] 审计过期清理失败: %v", err)
	}
	if entry.Time == "" {
		entry.Time = time.Now().Format(time.RFC3339)
	}
	if t, err := time.Parse(time.RFC3339, entry.Time); err == nil && t.Before(cutoff) {
		return nil
	}
	if fi, err := os.Stat(p); err == nil && fi.Size() >= maxAuditFileSize {
		if err := os.Rename(p, p+"."+time.Now().UTC().Format(archiveStamp)); err != nil {
			return err
		}
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	if err := json.NewEncoder(f).Encode(entry); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

// List 按写入顺序倒序跨归档查询，只保留本页命中项。
func (s *AuditStore) List(limit int, actionFilter, keyFilter string, onlyErrors bool) []AuditEntry {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	s.auditMu.Lock()
	defer s.auditMu.Unlock()
	p := s.auditPath()
	cutoff, err := s.sweepLocked(p)
	if err != nil {
		log.Printf("[AI] 审计过期清理失败: %v", err)
	}
	files, err := auditFiles(p)
	if err != nil {
		log.Printf("[AI] 审计目录读取失败: %v", err)
		return []AuditEntry{}
	}
	out := make([]AuditEntry, 0, limit)
	actionFilter = strings.ToLower(actionFilter)
	keyFilter = strings.ToLower(keyFilter)
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				log.Printf("[AI] 审计读取失败: %v", err)
			}
			continue
		}
		for len(raw) > 0 {
			raw = bytes.TrimRight(raw, "\r\n")
			i := bytes.LastIndexByte(raw, '\n') + 1
			line := raw[i:]
			raw = raw[:i]
			var e AuditEntry
			if json.Unmarshal(line, &e) != nil || onlyErrors && e.OK {
				continue
			}
			if t, err := time.Parse(time.RFC3339, e.Time); err == nil && t.Before(cutoff) {
				continue
			}
			if actionFilter != "" && !strings.Contains(strings.ToLower(e.Action), actionFilter) {
				continue
			}
			if keyFilter != "" && !strings.Contains(strings.ToLower(e.KeyName+" "+e.KeyID), keyFilter) {
				continue
			}
			out = append(out, e)
			if len(out) == limit {
				return out
			}
		}
	}
	return out
}

// sanitizeArgsForAudit 脱敏入参摘要，确保密码/Cookie/Token 不落进审计日志。
func sanitizeArgsForAudit(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		s := string(raw)
		if len(s) > 200 {
			return s[:200] + "..."
		}
		return s
	}
	scrubMap(m)
	b, _ := json.Marshal(m)
	s := string(b)
	if len(s) > 400 {
		return s[:400] + "..."
	}
	return s
}

func scrubMap(m map[string]any) {
	sensitive := []string{"cookie", "pass", "token", "secret", "auth", "sessdata", "bili_jct", "key", "douyin", "kuaishou", "sooplive"}
	for k, v := range m {
		lk := strings.ToLower(k)
		isSecret := false
		for _, kw := range sensitive {
			if strings.Contains(lk, kw) && lk != "confirm_token" && lk != "key_id" && lk != "keyword" && lk != "title_block_keywords" {
				isSecret = true
				break
			}
		}
		if isSecret {
			if s, ok := v.(string); ok && len(s) > 0 {
				m[k] = fmt.Sprintf("***(%d chars)", len(s))
				continue
			}
		}
		if sub, ok := v.(map[string]any); ok {
			scrubMap(sub)
		}
	}
}
