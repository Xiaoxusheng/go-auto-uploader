package aitools

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	"upload/internal/app"
	"upload/internal/config"
	"upload/internal/recorder"
)

// 只保存本次要改的字段；写后的值只留摘要。凭据、Cookie 不能随无关的配置修改被复制或覆盖。
type undoField struct {
	Before      json.RawMessage `json:"before"`
	AfterDigest string          `json:"after_digest,omitempty"`
}

// 用字段 JSON 标签匹配动作参数。单独处理指针和省略空值，避免零值和 int64 往返失真。
func configFields(cfg *config.Config, action string) map[string]reflect.Value {
	fields := map[string]reflect.Value{}
	var section any
	switch action {
	case "config_patch_global":
		section = cfg
	case "recorder_patch_config":
		section = &cfg.Builtin
	case "recorder_set_cookie":
		section = &cfg.Builtin.Cookies
	case "pose_manage_apply":
		if cfg.Builtin.HighlightPoseGate == nil {
			return fields
		}
		section = cfg.Builtin.HighlightPoseGate
	default:
		return fields
	}
	v := reflect.ValueOf(section).Elem()
	for i := 0; i < v.NumField(); i++ {
		k, _, _ := strings.Cut(v.Type().Field(i).Tag.Get("json"), ",")
		switch k {
		case "", "-", "ai", "dashboardUser", "dashboardPass", "dataDir", "builtin", "running", "cookies", "highlight_pose_gate":
			continue
		case "bilibili":
			if action != "recorder_set_cookie" {
				continue
			}
		}
		fields[k] = v.Field(i)
	}
	return fields
}

func (c *CallContext) captureFields(cfg *config.Config) (map[string]undoField, error) {
	var args map[string]json.RawMessage
	if err := json.Unmarshal(c.RawArgs, &args); err != nil {
		return nil, errInvalidArgs("读取配置变更字段失败", "请检查参数")
	}
	target := make(map[string]bool)
	switch c.Action {
	case "pose_manage_apply":
		target = map[string]bool{"vis_min": true, "face_max": true, "det_min": true}
	case "recorder_set_cookie":
		var platform string
		if err := json.Unmarshal(args["platform"], &platform); err != nil {
			return nil, errInvalidArgs("缺少平台", "")
		}
		target[strings.ToLower(NormalizePlatformName(platform))] = true
	default:
		for k := range args {
			target[strings.ReplaceAll(strings.ToLower(k), "_", "")] = true
		}
	}
	out := map[string]undoField{}
	for k, v := range configFields(cfg, c.Action) {
		if !target[k] && !target[strings.ReplaceAll(strings.ToLower(k), "_", "")] {
			continue
		}
		old, err := json.Marshal(v.Interface())
		if err != nil {
			return nil, errInternal("配置字段无法生成快照")
		}
		out[k] = undoField{Before: old}
	}
	if len(out) == 0 && c.Action != "pose_manage_apply" {
		return nil, errInvalidArgs("没有匹配到可修改的配置字段", "请核对参数")
	}
	return out, nil
}

func digestRemote(cfg *config.Config) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(cfg.RemoteServer+"\x00"+cfg.RemoteUser+"\x00"+cfg.RemotePass)))
}

// 对外部账号与服务地址进行整体版本检查，避免把旧凭据装到后来更换的目标上。
func (s *UndoSnapshot) bindFields(cfg *config.Config) error {
	current := configFields(cfg, s.Action)
	for k, field := range s.Fields {
		v, ok := current[k]
		if !ok {
			return errConflict("写后配置结构发生变化", "请核对变更")
		}
		raw, err := json.Marshal(v.Interface())
		if err != nil {
			return err
		}
		if bytes.Equal(field.Before, raw) {
			delete(s.Fields, k)
			continue
		}
		field.AfterDigest = fmt.Sprintf("%x", sha256.Sum256(raw))
		s.Fields[k] = field
		switch k {
		case "remoteServer", "remoteUser", "remotePass":
			s.AfterDigest = digestRemote(cfg)
		}
	}
	return nil
}

// applyFields 在副本上先检查所有变更；任一字段冲突均不发布其他字段。
func (s *UndoSnapshot) applyFields(cfg *config.Config) (bool, error) {
	if len(s.Fields) == 0 {
		return false, errConflict("旧配置快照缺少变更字段与写后版本，未执行整包回滚", "请核对原操作后手动恢复对应字段")
	}
	if s.AfterDigest != "" && digestRemote(cfg) != s.AfterDigest {
		return false, errConflict("远端连接配置已变化，未执行回滚", "请核对远端配置")
	}
	current := configFields(cfg, s.Action)
	changed := false
	for k, field := range s.Fields {
		v, ok := current[k]
		if !ok || field.AfterDigest == "" {
			return false, errConflict("配置结构已变化或缺少版本", "请核对原操作")
		}
		raw, err := json.Marshal(v.Interface())
		if err != nil {
			return false, errInternal("读取当前配置字段失败")
		}
		if bytes.Equal(field.Before, raw) {
			continue
		}
		if fmt.Sprintf("%x", sha256.Sum256(raw)) != field.AfterDigest {
			return false, errConflict("配置字段 "+k+" 已再次修改，未执行回滚", "请核对后续修改")
		}
		changed = true
	}
	if !changed {
		return false, nil
	}
	for k, field := range s.Fields {
		v := current[k]
		if err := json.Unmarshal(field.Before, v.Addr().Interface()); err != nil {
			return false, errInternal("配置快照字段解析失败: " + k)
		}
	}
	return true, nil
}

func (e *Engine) restoreUndoConfig(snap *UndoSnapshot, dryRun bool) error {
	probe := e.store.Get()
	changed, err := snap.applyFields(&probe)
	if err != nil || dryRun || !changed {
		return err
	}
	var conflict error
	if err := e.store.UpdateAndSave(func(cur *config.Config) {
		// 在仓库锁内再次校验，避免用预览时的旧配置覆盖控制台新修改。
		_, conflict = snap.applyFields(cur)
	}); err != nil {
		return errInternal("回滚配置失败，已保留快照: " + err.Error())
	}
	if conflict != nil {
		return conflict
	}
	saved := e.store.Get()
	for k, v := range configFields(&saved, snap.Action) {
		if field, ok := snap.Fields[k]; ok {
			raw, err := json.Marshal(v.Interface())
			if err != nil || !bytes.Equal(raw, field.Before) {
				return errConflict("恢复配置后校验失败，已保留快照", "请核对字段 "+k)
			}
		}
	}
	if snap.Action != "config_patch_global" {
		recorder.RestoreBuiltinSettings(&saved.Builtin)
	}
	if snap.AfterDigest != "" && app.RemoteCli != nil {
		app.RemoteCli.SetCredentials(saved.RemoteServer, saved.RemoteUser, saved.RemotePass)
	}
	app.TriggerScan("ai-undo-config")
	app.TriggerReportReset()
	return nil
}
