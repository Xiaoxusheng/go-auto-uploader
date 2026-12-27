package aitools

import (
	"context"
	"fmt"
	"os"
	"strings"
)

func (e *Engine) registerExternalActions() {
	// 1. external_recorder_status
	e.register(ActionSpec{
		Name:        "external_recorder_status",
		Domain:      "external",
		Title:       "查看外置 Docker 录制容器状态与活跃主播",
		Description: "获取外置录制引擎容器状态（running/exited/未配置）以及近期有文件写入的活跃主播列表。",
		Scope:       ScopeRead,
		Risk:        RiskRead,
		Handler: func(ctx context.Context, call *CallContext) (*ActionResult, error) {
			status := "unknown"
			if e.deps.DockerStatus != nil {
				status = e.deps.DockerStatus()
			}
			streamers := []ExternalStreamer{}
			if e.deps.ReadExtStreamers != nil {
				streamers = e.deps.ReadExtStreamers()
			}
			return &ActionResult{
				OK:      true,
				Summary: fmt.Sprintf("外置录制容器状态：%s，名单共 %d 条", status, len(streamers)),
				Data: map[string]any{
					"container_name":   e.store.Get().RecorderContainer,
					"container_status": status,
					"streamers_count":  len(streamers),
				},
			}, nil
		},
	})

	// 2. external_recorder_control
	e.register(ActionSpec{
		Name:        "external_recorder_control",
		Domain:      "external",
		Title:       "启停或重启外置 Docker 录制容器",
		Description: "对外置录制 Docker 容器执行 start / stop / restart。stop 与 restart 属于高危操作，受确认闸保护。",
		Scope:       ScopeAdmin,
		Risk:        RiskDestructive,
		InputSchema: map[string]any{
			"type":     "object",
			"required": []string{"action"},
			"properties": map[string]any{
				"action": map[string]any{"type": "string", "enum": []string{"start", "stop", "restart"}},
			},
		},
		Handler: func(ctx context.Context, call *CallContext) (*ActionResult, error) {
			var in struct {
				Action string `json:"action"`
			}
			if err := call.DecodeArgs(&in); err != nil {
				return nil, err
			}
			act := strings.ToLower(strings.TrimSpace(in.Action))
			if act != "start" && act != "stop" && act != "restart" {
				return nil, errInvalidArgs("action 必须为 start / stop / restart", "")
			}
			container := e.store.Get().RecorderContainer
			if blocked, ok := call.CheckDestructiveConfirm(
				fmt.Sprintf("对外置录制容器 %s 执行 %s", container, act),
				map[string]any{"container": container, "action": act},
			); !ok {
				return blocked, nil
			}
			if e.deps.DockerControl == nil {
				return nil, errInternal("Docker 控制器未注入")
			}
			if err := e.deps.DockerControl(act); err != nil {
				return nil, errInternal("外置容器操作失败: " + err.Error())
			}
			return &ActionResult{OK: true, Summary: fmt.Sprintf("已对外置容器 %s 执行 %s", container, act)}, nil
		},
	})

	// 3. external_recorder_logs
	e.register(ActionSpec{
		Name:        "external_recorder_logs",
		Domain:      "external",
		Title:       "查看外置 Docker 容器日志",
		Description: "拉取外置录制 Docker 容器尾部日志（默认 100 行，上限 500 行）。",
		Scope:       ScopeRead,
		Risk:        RiskRead,
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"lines": map[string]any{"type": "integer", "description": "尾部行数，默认 100（上限 500）"},
			},
		},
		Handler: func(ctx context.Context, call *CallContext) (*ActionResult, error) {
			var in struct {
				Lines int `json:"lines"`
			}
			if err := call.DecodeArgs(&in); err != nil {
				return nil, err
			}
			if in.Lines <= 0 || in.Lines > 500 {
				in.Lines = 100
			}
			if e.deps.DockerLogs == nil {
				return nil, errInternal("Docker 日志接口未注入")
			}
			logs, err := e.deps.DockerLogs(in.Lines)
			if err != nil {
				return nil, errInternal("获取外置容器日志失败: " + err.Error())
			}
			return &ActionResult{
				OK:      true,
				Summary: fmt.Sprintf("已获取外置容器最近 %d 行日志", in.Lines),
				Data:    map[string]any{"lines": in.Lines, "logs": logs},
			}, nil
		},
	})

	// 4. external_streamers_manage
	e.register(ActionSpec{
		Name:        "external_streamers_manage",
		Domain:      "external",
		Title:       "增量管理外置引擎主播名单（URL_config.ini）",
		Description: "支持 list（查询）、add（安全追加不丢原行）、toggle（按 URL 或名称启停）、remove（删除指定条目）、replace（整表替换，受确认闸保护）。",
		Scope:       ScopeOperate,
		Risk:        RiskWrite,
		InputSchema: map[string]any{
			"type":     "object",
			"required": []string{"action"},
			"properties": map[string]any{
				"action": map[string]any{"type": "string", "enum": []string{"list", "add", "toggle", "remove", "replace"}},
				"items": map[string]any{
					"type":        "array",
					"description": "add 或 replace 时的主播列表 [{url, name, active}]",
					"items": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"url":    map[string]any{"type": "string"},
							"name":   map[string]any{"type": "string"},
							"active": map[string]any{"type": "boolean"},
						},
					},
				},
				"target": map[string]any{"type": "string", "description": "toggle 或 remove 时的目标 URL 或主播名"},
				"active": map[string]any{"type": "boolean", "description": "toggle 时的目标启停状态（不传则自动翻转）"},
			},
		},
		Handler: func(ctx context.Context, call *CallContext) (*ActionResult, error) {
			var in struct {
				Action string             `json:"action"`
				Items  []ExternalStreamer `json:"items"`
				Target string             `json:"target"`
				Active *bool              `json:"active"`
			}
			if err := call.DecodeArgs(&in); err != nil {
				return nil, err
			}
			if e.deps.ReadExtStreamers == nil || e.deps.WriteExtStreamers == nil {
				return nil, errInternal("外置名单读写器未注入")
			}
			act := strings.ToLower(strings.TrimSpace(in.Action))
			cur := e.deps.ReadExtStreamers()

			switch act {
			case "list":
				return &ActionResult{
					OK:      true,
					Summary: fmt.Sprintf("外置名单共 %d 条记录", len(cur)),
					Data:    cur,
				}, nil

			case "add":
				if len(in.Items) == 0 {
					return nil, errInvalidArgs("items 不能为空", "请至少提供一个包含 url 的主播条目")
				}
				if call.DryRun {
					return &ActionResult{OK: true, DryRun: true, Summary: fmt.Sprintf("[预演] 将向外置名单追加 %d 条记录", len(in.Items))}, nil
				}
				if err := call.SaveUndoExtStreamers(fmt.Sprintf("外置名单追加 %d 条", len(in.Items))); err != nil {
					return nil, err
				}
				if err := e.deps.WriteExtStreamers(in.Items, true); err != nil {
					return nil, errInternal("追加外置名单失败: " + err.Error())
				}
				return &ActionResult{OK: true, Summary: fmt.Sprintf("已向外置名单安全追加 %d 条记录", len(in.Items))}, nil

			case "toggle":
				tgt := strings.ToLower(strings.TrimSpace(in.Target))
				if tgt == "" {
					return nil, errInvalidArgs("target 不能为空", "请传入要切换启停的 URL 或主播名")
				}
				idx := -1
				for i, st := range cur {
					if strings.EqualFold(st.URL, in.Target) || strings.EqualFold(st.Name, in.Target) ||
						strings.Contains(strings.ToLower(st.URL), tgt) || (st.Name != "" && strings.Contains(strings.ToLower(st.Name), tgt)) {
						idx = i
						break
					}
				}
				if idx == -1 {
					return nil, errNotFound("外置名单中未找到 "+in.Target, "请先执行 action=list 查看全部条目")
				}
				nextActive := !cur[idx].Active
				if in.Active != nil {
					nextActive = *in.Active
				}
				if call.DryRun {
					return &ActionResult{OK: true, DryRun: true, Summary: fmt.Sprintf("[预演] 将把外置主播 %s 设为 active=%v", cur[idx].URL, nextActive)}, nil
				}
				if err := call.SaveUndoExtStreamers(fmt.Sprintf("外置名单切换 %s -> active=%v", cur[idx].URL, nextActive)); err != nil {
					return nil, err
				}
				cur[idx].Active = nextActive
				if err := e.deps.WriteExtStreamers(cur, false); err != nil {
					return nil, errInternal("写回外置名单失败: " + err.Error())
				}
				return &ActionResult{OK: true, Summary: fmt.Sprintf("已将外置主播 %s 设为 active=%v", firstNonEmpty(cur[idx].Name, cur[idx].URL), nextActive)}, nil

			case "remove":
				if !call.Caller.Scope.Allows(ScopeAdmin) {
					return nil, &ActionError{HTTPStatus: 403, Code: "FORBIDDEN_SCOPE", Message: "删除外置名单条目需要 admin 权限"}
				}
				tgt := strings.ToLower(strings.TrimSpace(in.Target))
				if tgt == "" {
					return nil, errInvalidArgs("target 不能为空", "")
				}
				next := make([]ExternalStreamer, 0, len(cur))
				removed := make([]ExternalStreamer, 0)
				for _, st := range cur {
					if strings.EqualFold(st.URL, in.Target) || strings.EqualFold(st.Name, in.Target) ||
						strings.Contains(strings.ToLower(st.URL), tgt) {
						removed = append(removed, st)
						continue
					}
					next = append(next, st)
				}
				if len(removed) == 0 {
					return nil, errNotFound("外置名单中未找到 "+in.Target, "")
				}
				if blocked, ok := call.CheckDestructiveConfirm(
					fmt.Sprintf("从外置名单移除 %d 条记录", len(removed)),
					removed,
				); !ok {
					return blocked, nil
				}
				if err := call.SaveUndoExtStreamers(fmt.Sprintf("外置名单移除 %d 条", len(removed))); err != nil {
					return nil, err
				}
				if err := e.deps.WriteExtStreamers(next, false); err != nil {
					return nil, errInternal("写回外置名单失败: " + err.Error())
				}
				return &ActionResult{OK: true, Summary: fmt.Sprintf("已从外置名单移除 %d 条记录", len(removed)), Data: removed}, nil

			case "replace":
				if !call.Caller.Scope.Allows(ScopeAdmin) {
					return nil, &ActionError{HTTPStatus: 403, Code: "FORBIDDEN_SCOPE", Message: "整表替换外置名单需要 admin 权限"}
				}
				if blocked, ok := call.confirmTargets(
					fmt.Sprintf("用新列表(%d 条)整表覆盖当前外置名单(%d 条)", len(in.Items), len(cur)),
					map[string]any{"old_count": len(cur), "new_count": len(in.Items)}, cur,
				); !ok {
					return blocked, nil
				}
				if err := call.SaveUndoExtStreamers(fmt.Sprintf("外置名单整表替换(%d->%d)", len(cur), len(in.Items))); err != nil {
					return nil, err
				}
				if err := e.deps.WriteExtStreamers(in.Items, false); err != nil {
					return nil, errInternal("写回外置名单失败: " + err.Error())
				}
				return &ActionResult{OK: true, Summary: fmt.Sprintf("已整表更新外置名单为 %d 条记录", len(in.Items))}, nil

			default:
				return nil, errInvalidArgs("action 仅支持 list / add / toggle / remove / replace", "")
			}
		},
	})

	// 5. external_cookies_manage
	e.register(ActionSpec{
		Name:        "external_cookies_manage",
		Domain:      "external",
		Title:       "外置引擎 config.ini Cookie 与路径管理",
		Description: "查看外置 config.ini 的保存路径与各平台 Cookie 配置状态（脱敏，绝不吐明文），或按字段增量更新 douyin / kuaishou / sooplive / live_save_path（未传字段严格保留）。",
		Scope:       ScopeOperate,
		Risk:        RiskWrite,
		InputSchema: map[string]any{
			"type":     "object",
			"required": []string{"action"},
			"properties": map[string]any{
				"action":         map[string]any{"type": "string", "enum": []string{"get", "patch"}},
				"douyin":         map[string]any{"type": "string", "description": "增量更新 douyin_cookie"},
				"kuaishou":       map[string]any{"type": "string", "description": "增量更新 kuaishou_cookie"},
				"sooplive":       map[string]any{"type": "string", "description": "增量更新 sooplive_cookie"},
				"live_save_path": map[string]any{"type": "string", "description": "增量更新 live_path"},
			},
		},
		Handler: func(ctx context.Context, call *CallContext) (*ActionResult, error) {
			var in struct {
				Action       string  `json:"action"`
				Douyin       *string `json:"douyin"`
				Kuaishou     *string `json:"kuaishou"`
				Sooplive     *string `json:"sooplive"`
				LiveSavePath *string `json:"live_save_path"`
			}
			if err := call.DecodeArgs(&in); err != nil {
				return nil, err
			}
			cfgPath := e.store.Get().RecorderConfigPath
			if strings.TrimSpace(cfgPath) == "" {
				return nil, errConflict("尚未配置外置引擎 config.ini 路径 (recorder_config_path)", "请先通过 config_patch_global 设置 recorder_config_path")
			}

			readKV := func() (map[string]string, []string, error) {
				b, err := os.ReadFile(cfgPath)
				if err != nil {
					return nil, nil, err
				}
				lines := strings.Split(string(b), "\n")
				kv := map[string]string{"douyin_cookie": "", "kuaishou_cookie": "", "sooplive_cookie": "", "live_path": ""}
				for _, l := range lines {
					tr := strings.TrimSpace(l)
					for k := range kv {
						if strings.HasPrefix(tr, k) {
							if parts := strings.SplitN(tr, "=", 2); len(parts) == 2 {
								kv[k] = strings.TrimSpace(parts[1])
							}
						}
					}
				}
				return kv, lines, nil
			}

			switch strings.ToLower(strings.TrimSpace(in.Action)) {
			case "get":
				kv, _, err := readKV()
				if err != nil {
					return nil, errNotFound("读取外置 config.ini 失败: "+err.Error(), "")
				}
				return &ActionResult{
					OK:      true,
					Summary: "已获取外置 config.ini 配置状态（Cookie 已脱敏）",
					Data: map[string]any{
						"config_path":    cfgPath,
						"live_save_path": kv["live_path"],
						"douyin_set":     kv["douyin_cookie"] != "",
						"kuaishou_set":   kv["kuaishou_cookie"] != "",
						"sooplive_set":   kv["sooplive_cookie"] != "",
					},
				}, nil

			case "patch":
				updates := map[string]string{}
				if in.Douyin != nil {
					updates["douyin_cookie"] = *in.Douyin
				}
				if in.Kuaishou != nil {
					updates["kuaishou_cookie"] = *in.Kuaishou
				}
				if in.Sooplive != nil {
					updates["sooplive_cookie"] = *in.Sooplive
				}
				if in.LiveSavePath != nil {
					updates["live_path"] = *in.LiveSavePath
				}
				if len(updates) == 0 {
					return nil, errInvalidArgs("未提供任何需要更新的字段", "")
				}
				if call.DryRun {
					keys := make([]string, 0, len(updates))
					for k := range updates {
						keys = append(keys, k)
					}
					return &ActionResult{OK: true, DryRun: true, Summary: "[预演] 将增量更新外置 config.ini 字段：" + strings.Join(keys, ", ")}, nil
				}
				_, lines, err := readKV()
				if err != nil {
					return nil, errInternal("读取外置 config.ini 失败: " + err.Error())
				}
				found := map[string]bool{}
				for i, l := range lines {
					tr := strings.TrimSpace(l)
					for k, v := range updates {
						if strings.HasPrefix(tr, k) {
							lines[i] = k + "=" + v
							found[k] = true
						}
					}
				}
				insertAfter := func(section, k, v string) {
					for i, l := range lines {
						if strings.TrimSpace(l) == section {
							lines = append(lines[:i+1], append([]string{k + "=" + v}, lines[i+1:]...)...)
							return
						}
					}
					lines = append(lines, "", section, k+"="+v)
				}
				for k, v := range updates {
					if !found[k] {
						sec := "[cookie]"
						if k == "live_path" {
							sec = "[base]"
						}
						insertAfter(sec, k, v)
					}
				}
				if err := os.WriteFile(cfgPath, []byte(strings.Join(lines, "\n")), 0o644); err != nil {
					return nil, errInternal("写回外置 config.ini 失败: " + err.Error())
				}
				return &ActionResult{OK: true, Summary: fmt.Sprintf("已增量更新外置 config.ini 共 %d 个字段", len(updates))}, nil

			default:
				return nil, errInvalidArgs("action 仅支持 get 或 patch", "")
			}
		},
	})
}
