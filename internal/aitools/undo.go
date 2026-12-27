package aitools

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"upload/internal/fsutil"
	"upload/internal/recorder"
)

var errMissingUndo = errors.New("未找到对应的可撤销快照")

func (s *AuditStore) loadUndosLocked() ([]UndoSnapshot, error) {
	b, err := os.ReadFile(s.undoPath())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var list []UndoSnapshot
	if err := json.Unmarshal(b, &list); err != nil {
		return nil, fmt.Errorf("撤销快照文件损坏: %w", err)
	}
	return list, nil
}

func (s *AuditStore) saveUndosLocked(list []UndoSnapshot) error {
	b, err := json.Marshal(list)
	if err != nil {
		return err
	}
	return fsutil.AtomicWrite(s.undoPath(), b, 0o600)
}

// 待提交记录不占用已提交名额。写操作由 Engine.writeMu 串行化，旧的中断记录不参与自动撤销。
func (s *AuditStore) PushUndo(snap UndoSnapshot) error {
	s.undoMu.Lock()
	defer s.undoMu.Unlock()
	list, err := s.loadUndosLocked()
	if err != nil {
		return err
	}
	active := list[:0]
	for _, prev := range list {
		if !prev.Pending {
			active = append(active, prev)
		}
	}
	active = append(active, snap)
	if !snap.Pending && len(active) > maxUndoSnapshots {
		active = active[len(active)-maxUndoSnapshots:]
	}
	return s.saveUndosLocked(active)
}

func (s *AuditStore) PeekUndo(auditID string) (*UndoSnapshot, error) {
	s.undoMu.Lock()
	defer s.undoMu.Unlock()
	list, err := s.loadUndosLocked()
	if err != nil {
		return nil, err
	}
	id := strings.TrimSpace(auditID)
	for i := len(list) - 1; i >= 0; i-- {
		if !list[i].Pending && (id == "" || list[i].AuditID == id) {
			return &list[i], nil
		}
	}
	return nil, errMissingUndo
}

// PopUndo 只在对应写操作未生效，或目标已成功恢复并校验后调用。
func (s *AuditStore) PopUndo(auditID string) (*UndoSnapshot, error) {
	s.undoMu.Lock()
	defer s.undoMu.Unlock()
	list, err := s.loadUndosLocked()
	if err != nil {
		return nil, err
	}
	for i := len(list) - 1; i >= 0; i-- {
		chosen := list[i]
		if chosen.AuditID != auditID {
			continue
		}
		list = append(list[:i], list[i+1:]...)
		if err := s.saveUndosLocked(list); err != nil {
			return nil, err
		}
		return &chosen, nil
	}
	return nil, errMissingUndo
}

func (s *AuditStore) ListUndos() []map[string]any {
	s.undoMu.Lock()
	defer s.undoMu.Unlock()
	list, err := s.loadUndosLocked()
	if err != nil {
		log.Printf("[AI] 读取撤销快照失败: %v", err)
	}
	out := make([]map[string]any, 0, len(list))
	for i := len(list) - 1; i >= 0; i-- {
		v := list[i]
		if !v.Pending {
			out = append(out, map[string]any{"audit_id": v.AuditID, "time": v.Time, "action": v.Action, "kind": v.Kind, "summary": v.Summary})
		}
	}
	return out
}

func (c *CallContext) beginUndo(snap UndoSnapshot) error {
	snap.AuditID = c.AuditID
	snap.Action = c.Action
	snap.Time = time.Now().Format(time.RFC3339)
	snap.Pending = true
	if err := c.Engine.audit.PushUndo(snap); err != nil {
		return errInternal("保存写前快照失败，操作未执行: " + err.Error())
	}
	c.pendingUndo = &snap
	return nil
}

func (c *CallContext) SaveUndoConfig(summary string) error {
	cfg := c.Engine.store.Get()
	fields, err := c.captureFields(&cfg)
	if err != nil {
		return err
	}
	return c.beginUndo(UndoSnapshot{Summary: summary, Kind: "config", Fields: fields})
}

func (c *CallContext) SaveUndoBuiltinURLs(summary string) error {
	return c.saveTextUndo(summary, "builtin_urls")
}

func (c *CallContext) SaveUndoExtStreamers(summary string) error {
	return c.saveTextUndo(summary, "ext_streamers")
}

func (c *CallContext) saveTextUndo(summary, kind string) error {
	snap := UndoSnapshot{Kind: kind, Summary: summary}
	if kind == "ext_streamers" {
		snap.Path = c.Engine.store.Get().LiveConfigPath
	}
	text, err := c.Engine.readUndoText(&snap)
	if err != nil {
		return err
	}
	snap.TextState = text
	return c.beginUndo(snap)
}

func (e *Engine) readUndoText(snap *UndoSnapshot) (string, error) {
	var text string
	var err error
	switch snap.Kind {
	case "builtin_urls":
		text, err = recorder.ExportAnchorLines()
	case "ext_streamers":
		if e.deps.ReadExtRawFile == nil || e.deps.RestoreExtRawFile == nil {
			return "", errInternal("外置名单读写器未注入")
		}
		if snap.Path != e.store.Get().LiveConfigPath {
			return "", errConflict("外置名单路径已变化，未执行回滚", "请核对名单路径")
		}
		text, err = e.deps.ReadExtRawFile()
	default:
		return "", errInternal("未知快照类型")
	}
	if err != nil {
		return "", errInternal("读取名单失败: " + err.Error())
	}
	return text, nil
}

// FinishUndo 串行完成版本绑定。批量动作部分失败时也需为已经落盘的变动保留快照。
func (c *CallContext) FinishUndo(success bool) error {
	snap := c.pendingUndo
	if snap == nil {
		return nil
	}
	c.pendingUndo = nil
	changed := false
	if snap.Kind == "config" {
		if success {
			cfg := c.Engine.store.Get()
			if err := snap.bindFields(&cfg); err != nil {
				return err
			}
			changed = len(snap.Fields) > 0
		}
	} else {
		current, err := c.Engine.readUndoText(snap)
		if err != nil {
			return err
		}
		changed = current != snap.TextState
		snap.AfterDigest = fmt.Sprintf("%x", sha256.Sum256([]byte(current)))
	}
	if !changed {
		_, err := c.Engine.audit.PopUndo(snap.AuditID)
		return err
	}
	snap.Pending = false
	if err := c.Engine.audit.PushUndo(*snap); err != nil {
		return err
	}
	c.Undoable = true
	return nil
}

// restoreUndo 在引擎写锁内执行，恢复失败时保留可重试的原始快照。
func (e *Engine) restoreUndo(snap *UndoSnapshot, dryRun bool) error {
	if snap.Kind == "config" {
		if err := e.restoreUndoConfig(snap, dryRun); err != nil {
			return err
		}
	} else {
		current, err := e.readUndoText(snap)
		if err != nil {
			return err
		}
		if current != snap.TextState {
			if fmt.Sprintf("%x", sha256.Sum256([]byte(current))) != snap.AfterDigest {
				return errConflict("名单在写入后已变化或缺少版本，未执行回滚", "请先核对当前名单和原操作")
			}
			if dryRun {
				return nil
			}
			if snap.Kind == "builtin_urls" {
				err = recorder.RestoreAnchorLines(snap.TextState)
			} else {
				err = e.deps.RestoreExtRawFile(snap.TextState)
			}
			if err != nil {
				return errInternal("恢复名单失败，已保留快照: " + err.Error())
			}
			actual, err := e.readUndoText(snap)
			if err != nil {
				return err
			}
			if actual != snap.TextState {
				return errConflict("名单恢复校验失败，已保留快照", "请核对当前名单")
			}
		}
	}
	if dryRun {
		return nil
	}
	if _, err := e.audit.PopUndo(snap.AuditID); err != nil {
		return errInternal("已恢复，但快照状态保存失败: " + err.Error())
	}
	return nil
}
