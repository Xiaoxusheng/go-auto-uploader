package aitools

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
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
	AuditID     string         `json:"audit_id"`
	Time        string         `json:"time"`
	Action      string         `json:"action"`
	Summary     string         `json:"summary"`
	Kind        string         `json:"kind"` // "config" | "builtin_urls" | "ext_streamers"
	ConfigState *config.Config `json:"config_state,omitempty"`
	TextState   string         `json:"text_state,omitempty"`
}

// AuditStore 管理审计日志落盘查询与写前快照撤销。
type AuditStore struct {
	dataDirFn func() string
	auditMu   sync.Mutex
	undoMu    sync.Mutex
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

// Append 追加一条审计日志（JSONL 格式，超体积自动滚动备份）。
func (s *AuditStore) Append(entry AuditEntry) {
	s.auditMu.Lock()
	defer s.auditMu.Unlock()

	p := s.auditPath()
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	if fi, err := os.Stat(p); err == nil && fi.Size() >= maxAuditFileSize {
		_ = os.Rename(p, p+".1")
	}
	raw, err := json.Marshal(entry)
	if err != nil {
		return
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.Write(append(raw, '\n'))
}

// List 查询最近审计记录（按时间倒序）。
func (s *AuditStore) List(limit int, actionFilter, keyFilter string, onlyErrors bool) []AuditEntry {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	s.auditMu.Lock()
	p := s.auditPath()
	s.auditMu.Unlock()

	f, err := os.Open(p)
	if err != nil {
		return []AuditEntry{}
	}
	defer f.Close()

	var all []AuditEntry
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var e AuditEntry
		if json.Unmarshal([]byte(line), &e) != nil {
			continue
		}
		if actionFilter != "" && !strings.Contains(strings.ToLower(e.Action), strings.ToLower(actionFilter)) {
			continue
		}
		if keyFilter != "" && !strings.Contains(strings.ToLower(e.KeyName+" "+e.KeyID), strings.ToLower(keyFilter)) {
			continue
		}
		if onlyErrors && e.OK {
			continue
		}
		all = append(all, e)
	}
	// 倒序取最新 limit 条
	out := make([]AuditEntry, 0, min(limit, len(all)))
	for i := len(all) - 1; i >= 0 && len(out) < limit; i-- {
		out = append(out, all[i])
	}
	return out
}

// PushUndo 记录一条写前快照，最多保留最近 maxUndoSnapshots 条。
func (s *AuditStore) PushUndo(snap UndoSnapshot) {
	s.undoMu.Lock()
	defer s.undoMu.Unlock()

	list := s.loadUndosLocked()
	list = append(list, snap)
	if len(list) > maxUndoSnapshots {
		list = list[len(list)-maxUndoSnapshots:]
	}
	s.saveUndosLocked(list)
}

// PeekUndo 获取最新（或指定 audit_id）的可撤销快照，不移除。
func (s *AuditStore) PeekUndo(auditID string) (*UndoSnapshot, error) {
	s.undoMu.Lock()
	defer s.undoMu.Unlock()
	list := s.loadUndosLocked()
	if len(list) == 0 {
		return nil, fmt.Errorf("当前没有可撤销的 AI 写操作快照")
	}
	if strings.TrimSpace(auditID) == "" {
		cp := list[len(list)-1]
		return &cp, nil
	}
	for i := len(list) - 1; i >= 0; i-- {
		if list[i].AuditID == auditID {
			cp := list[i]
			return &cp, nil
		}
	}
	return nil, fmt.Errorf("未找到审计流水 %q 对应的可撤销快照", auditID)
}

// PopUndo 消费并移除指定快照（防止重复撤销）。
func (s *AuditStore) PopUndo(auditID string) (*UndoSnapshot, error) {
	s.undoMu.Lock()
	defer s.undoMu.Unlock()
	list := s.loadUndosLocked()
	if len(list) == 0 {
		return nil, fmt.Errorf("当前没有可撤销的 AI 写操作快照")
	}
	idx := len(list) - 1
	if strings.TrimSpace(auditID) != "" {
		idx = -1
		for i := len(list) - 1; i >= 0; i-- {
			if list[i].AuditID == auditID {
				idx = i
				break
			}
		}
		if idx == -1 {
			return nil, fmt.Errorf("未找到审计流水 %q 对应的可撤销快照", auditID)
		}
	}
	chosen := list[idx]
	list = append(list[:idx], list[idx+1:]...)
	s.saveUndosLocked(list)
	return &chosen, nil
}

// ListUndos 返回当前所有可撤销快照摘要（倒序）。
func (s *AuditStore) ListUndos() []map[string]any {
	s.undoMu.Lock()
	defer s.undoMu.Unlock()
	list := s.loadUndosLocked()
	out := make([]map[string]any, 0, len(list))
	for i := len(list) - 1; i >= 0; i-- {
		out = append(out, map[string]any{
			"audit_id": list[i].AuditID,
			"time":     list[i].Time,
			"action":   list[i].Action,
			"kind":     list[i].Kind,
			"summary":  list[i].Summary,
		})
	}
	return out
}

func (s *AuditStore) loadUndosLocked() []UndoSnapshot {
	b, err := os.ReadFile(s.undoPath())
	if err != nil || len(b) == 0 {
		return nil
	}
	var list []UndoSnapshot
	if json.Unmarshal(b, &list) != nil {
		return nil
	}
	return list
}

func (s *AuditStore) saveUndosLocked(list []UndoSnapshot) {
	p := s.undoPath()
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	b, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return
	}
	_ = fsutil.AtomicWrite(p, b, 0o600)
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
