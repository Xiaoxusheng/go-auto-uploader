package aitools

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"upload/internal/config"
	"upload/internal/recorder"
)

func (e *Engine) registerRecorderActions() {
	// 1. recorder_list_anchors
	e.register(ActionSpec{
		Name:        "recorder_list_anchors",
		Domain:      "recorder",
		Title:       "筛选查询内置录制主播列表",
		Description: "支持按平台、状态（live/paused/monitoring/error）、关键词、策略标志（highlight/highlight_only/danmaku/title_block）过滤，并支持分页与 compact 精简字段模式节省 Token。",
		Scope:       ScopeRead,
		Risk:        RiskRead,
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"platform":        map[string]any{"type": "string", "description": "平台过滤：Douyin / Kuaishou / Bilibili / Twitch / Soop（支持中文）"},
				"status":          map[string]any{"type": "string", "description": "状态过滤：live（录制中） / paused（已暂停） / monitoring（待播监控中） / error（存在报错/花屏/重连）"},
				"keyword":         map[string]any{"type": "string", "description": "按主播名、房间号或直播标题搜索"},
				"only_errors":     map[string]any{"type": "boolean", "description": "仅显示有报错/花屏/重连记录的主播"},
				"highlight":       map[string]any{"type": "integer", "description": "按单主播高光三态过滤：0跟随/1强制开/2强制关"},
				"highlight_only":  map[string]any{"type": "integer", "description": "按只传高光三态过滤：0/1/2"},
				"danmaku":         map[string]any{"type": "integer", "description": "按弹幕录制三态过滤：0/1/2"},
				"has_title_block": map[string]any{"type": "boolean", "description": "仅看配置了单主播标题过滤词的"},
				"compact":         map[string]any{"type": "boolean", "description": "默认 true：返回精简高密度字段；false 返回全量策略字段"},
				"page":            map[string]any{"type": "integer", "description": "页码（从 1 开始）"},
				"limit":           map[string]any{"type": "integer", "description": "每页条数，默认 50（上限 300）"},
			},
		},
		Handler: func(ctx context.Context, call *CallContext) (*ActionResult, error) {
			var in struct {
				Platform      string `json:"platform"`
				Status        string `json:"status"`
				Keyword       string `json:"keyword"`
				OnlyErrors    bool   `json:"only_errors"`
				Highlight     *int   `json:"highlight"`
				HighlightOnly *int   `json:"highlight_only"`
				Danmaku       *int   `json:"danmaku"`
				HasTitleBlock bool   `json:"has_title_block"`
				Compact       *bool  `json:"compact"`
				Page          int    `json:"page"`
				Limit         int    `json:"limit"`
			}
			if err := call.DecodeArgs(&in); err != nil {
				return nil, err
			}
			compact := true
			if in.Compact != nil {
				compact = *in.Compact
			}
			if in.Page < 1 {
				in.Page = 1
			}
			if in.Limit <= 0 || in.Limit > 300 {
				in.Limit = 50
			}
			filtered, filterErr := filterAnchors(recorder.GetBuiltinRecorderTasks(), anchorFilter{
				Platform:      in.Platform,
				Status:        in.Status,
				Keyword:       in.Keyword,
				OnlyErrors:    in.OnlyErrors,
				Highlight:     in.Highlight,
				HighlightOnly: in.HighlightOnly,
				Danmaku:       in.Danmaku,
				HasTitleBlock: in.HasTitleBlock,
			})
			if filterErr != nil {
				return nil, filterErr
			}
			// 智能置顶排序：录制中 → 有错 → 监控中 → 已暂停
			sort.Slice(filtered, func(i, j int) bool {
				pi, pj := anchorSortPriority(filtered[i]), anchorSortPriority(filtered[j])
				if pi != pj {
					return pi < pj
				}
				return filtered[i].Platform+"_"+filtered[i].RoomID < filtered[j].Platform+"_"+filtered[j].RoomID
			})

			total := len(filtered)
			start := (in.Page - 1) * in.Limit
			var pageItems []any
			if start < total {
				end := min(start+in.Limit, total)
				pageItems = make([]any, 0, end-start)
				for _, t := range filtered[start:end] {
					if compact {
						pageItems = append(pageItems, map[string]any{
							"platform":        t.Platform,
							"room_id":         t.RoomID,
							"anchor_name":     t.AnchorName,
							"status":          t.Status,
							"is_paused":       t.IsPaused,
							"live_title":      t.LiveTitle,
							"duration":        t.Duration,
							"bitrate":         t.Bitrate,
							"file_size":       t.FileSize,
							"quality":         firstNonEmpty(t.QualityOverride, t.Quality),
							"window":          t.Window,
							"highlight":       t.Highlight,
							"highlight_only":  t.HighlightOnly,
							"last_error":      t.LastError,
							"flaw_count":      t.FlawCount,
							"reconnect_count": t.ReconnectCount,
						})
					} else {
						pageItems = append(pageItems, t)
					}
				}
			} else {
				pageItems = []any{}
			}
			return &ActionResult{
				OK:      true,
				Summary: fmt.Sprintf("共匹配 %d 位主播，当前返回第 %d 页共 %d 位", total, in.Page, len(pageItems)),
				Data:    map[string]any{"total": total, "page": in.Page, "limit": in.Limit, "items": pageItems},
			}, nil
		},
	})

	// 2. recorder_get_anchor
	e.register(ActionSpec{
		Name:        "recorder_get_anchor",
		Domain:      "recorder",
		Title:       "查询单个主播全量状态与策略",
		Description: "按主播名/房间号（target）或 platform+room_id 查询单个主播的完整实时指标与全部 12 项单主播覆盖策略。",
		Scope:       ScopeRead,
		Risk:        RiskRead,
		InputSchema: anchorTargetSchema(),
		Handler: func(ctx context.Context, call *CallContext) (*ActionResult, error) {
			var in anchorTargetInput
			if err := call.DecodeArgs(&in); err != nil {
				return nil, err
			}
			t, aerr := ResolveAnchor(in.Target, in.Platform, in.RoomID)
			if aerr != nil {
				return nil, aerr
			}
			_, hasCover := recorder.CoverImagePath(t.Platform, t.RoomID)
			return &ActionResult{
				OK:      true,
				Summary: fmt.Sprintf("%s·%s(%s) 当前状态：%s", t.Platform, t.AnchorName, t.RoomID, t.Status),
				Data:    map[string]any{"anchor": t, "has_cover": hasCover},
			}, nil
		},
	})

	// 3. recorder_add_anchors
	e.register(ActionSpec{
		Name:        "recorder_add_anchors",
		Domain:      "recorder",
		Title:       "添加单个或多个直播间",
		Description: "支持抖音/快手/B站/Twitch/SOOP 链接、抖音/B站短链、分享口令、备注名（,主播:名 或 【名】）及 # 开头暂停态；只对新主播写入可选初始策略。重复添加保留原状态和策略，恢复须显式调用 resume。",
		Scope:       ScopeOperate,
		Risk:        RiskWrite,
		InputSchema: map[string]any{
			"type":     "object",
			"required": []string{"urls"},
			"properties": map[string]any{
				"urls":     map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "待添加的直播间链接/分享文案列表（每条一行）"},
				"platform": map[string]any{"type": "string", "description": "默认平台（链接无法自动判断时回退使用）"},
				"policy":   policySchemaObject("可选：添加成功后立即应用到新增主播上的初始策略"),
			},
		},
		Handler: func(ctx context.Context, call *CallContext) (*ActionResult, error) {
			var in struct {
				URLs     []string      `json:"urls"`
				URL      string        `json:"url"` // 兼容单条传字符串
				Platform string        `json:"platform"`
				Policy   *policyFields `json:"policy"`
			}
			if err := call.DecodeArgs(&in); err != nil {
				return nil, err
			}
			lines := in.URLs
			if len(lines) == 0 && strings.TrimSpace(in.URL) != "" {
				lines = strings.Split(in.URL, "\n")
			}
			if len(lines) == 0 {
				return nil, errInvalidArgs("urls 不能为空", "请至少传入一个直播间链接或分享文案")
			}
			if call.DryRun {
				return &ActionResult{
					OK:      true,
					DryRun:  true,
					Summary: fmt.Sprintf("[预演] 将解析并尝试添加 %d 条直播间记录，重复项保持原状态和策略", len(lines)),
					Data:    map[string]any{"count": len(lines), "has_initial_policy": in.Policy != nil},
				}, nil
			}
			if err := call.SaveUndoBuiltinURLs(fmt.Sprintf("批量添加 %d 条直播间", len(lines))); err != nil {
				return nil, err
			}
			res := recorder.AddLines(NormalizePlatformName(in.Platform), lines)

			policyApplied := 0
			policyErrs := make([]string, 0)
			if in.Policy != nil {
				for _, item := range res.Items {
					if item.Status != "added" {
						continue
					}
					ctrl := in.Policy.toControlInput(item.Platform, item.RoomID)
					if _, err := recorder.ControlAnchor(ctrl); err != nil {
						policyErrs = append(policyErrs, fmt.Sprintf("%s/%s: %v", item.Platform, item.RoomID, err))
					} else {
						policyApplied++
					}
				}
			}
			summary := fmt.Sprintf("添加完成：新增 %d，重复 %d，跳过 %d，失败 %d", res.Added, res.Duplicates, res.Skipped, res.Errors)
			if policyApplied > 0 {
				summary += fmt.Sprintf("（已同步写入初始策略 %d 位）", policyApplied)
			}
			return &ActionResult{
				OK:      res.Errors == 0 && len(policyErrs) == 0,
				Summary: summary,
				Data:    map[string]any{"result": res, "policy_applied": policyApplied, "policy_errors": policyErrs},
			}, nil
		},
	})

	// 4. recorder_control_anchor
	e.register(ActionSpec{
		Name:        "recorder_control_anchor",
		Domain:      "recorder",
		Title:       "单主播状态控制（暂停/恢复/探测/切段）",
		Description: "对单个主播执行 pause（暂停）、resume（恢复）、probe_now（立即探测开播）、cut_now（录制中无缝切段续录）。支持按昵称/房间号模糊定位。",
		Scope:       ScopeOperate,
		Risk:        RiskWrite,
		InputSchema: mergeSchemas(anchorTargetSchema(), map[string]any{
			"action": map[string]any{
				"type":        "string",
				"enum":        []string{"pause", "resume", "probe_now", "cut_now"},
				"description": "状态控制动作",
			},
		}, []string{"action"}),
		Handler: func(ctx context.Context, call *CallContext) (*ActionResult, error) {
			var in struct {
				anchorTargetInput
				Action string `json:"action"`
			}
			if err := call.DecodeArgs(&in); err != nil {
				return nil, err
			}
			act := strings.ToLower(strings.TrimSpace(in.Action))
			switch act {
			case "pause", "resume", "probe_now", "cut_now":
			default:
				return nil, errInvalidArgs(fmt.Sprintf("不支持的动作 %q", in.Action), "可用动作: pause / resume / probe_now / cut_now（删除请用 recorder_delete_anchor）")
			}
			t, aerr := ResolveAnchor(in.Target, in.Platform, in.RoomID)
			if aerr != nil {
				return nil, aerr
			}
			if call.DryRun {
				return &ActionResult{
					OK:      true,
					DryRun:  true,
					Summary: fmt.Sprintf("[预演] 将对 %s·%s(%s) 执行 %s", t.Platform, t.AnchorName, t.RoomID, act),
				}, nil
			}
			if act == "pause" || act == "resume" {
				if err := call.SaveUndoBuiltinURLs(fmt.Sprintf("%s 主播 %s·%s", act, t.Platform, t.AnchorName)); err != nil {
					return nil, err
				}
			}
			out, err := recorder.ControlAnchor(recorder.AnchorControlInput{
				Action: act, Platform: t.Platform, RoomID: t.RoomID,
			})
			if err != nil {
				if errors.Is(err, recorder.ErrAnchorPersistence) {
					return nil, errInternal(err.Error())
				}
				return nil, errConflict(err.Error(), "请检查该主播当前是否处于允许执行该动作的状态")
			}
			return &ActionResult{
				OK:      true,
				Summary: fmt.Sprintf("%s·%s(%s)：%s", t.Platform, t.AnchorName, t.RoomID, out.Message),
				Data:    out,
			}, nil
		},
	})

	// 5. recorder_update_anchor_policy
	e.register(ActionSpec{
		Name:        "recorder_update_anchor_policy",
		Domain:      "recorder",
		Title:       "增量修改单主播 12 项录制策略",
		Description: "按 Patch 语义修改单个主播的 12 项专属策略（未传入的项保持不变）。若修改画质/切片时长/录屏截屏开关/水印/弹幕，会自动无缝重开活跃录制会话以生效。",
		Scope:       ScopeOperate,
		Risk:        RiskWrite,
		InputSchema: mergeSchemas(anchorTargetSchema(), policyFieldProps(), nil),
		Handler: func(ctx context.Context, call *CallContext) (*ActionResult, error) {
			var in struct {
				anchorTargetInput
				policyFields
			}
			if err := call.DecodeArgs(&in); err != nil {
				return nil, err
			}
			if !in.policyFields.hasAny() {
				return nil, errInvalidArgs("未提供任何策略字段", "请至少传入一个策略字段，如 quality / window / highlight / highlight_only / title_block / danmaku 等")
			}
			t, aerr := ResolveAnchor(in.Target, in.Platform, in.RoomID)
			if aerr != nil {
				return nil, aerr
			}
			if call.DryRun {
				return &ActionResult{
					OK:      true,
					DryRun:  true,
					Summary: fmt.Sprintf("[预演] 将更新 %s·%s(%s) 的单主播策略", t.Platform, t.AnchorName, t.RoomID),
				}, nil
			}
			if err := call.SaveUndoBuiltinURLs(fmt.Sprintf("修改单主播策略 %s·%s", t.Platform, t.AnchorName)); err != nil {
				return nil, err
			}
			out, err := recorder.ControlAnchor(in.policyFields.toControlInput(t.Platform, t.RoomID))
			if err != nil {
				if errors.Is(err, recorder.ErrAnchorPersistence) {
					return nil, errInternal(err.Error())
				}
				return nil, errInvalidArgs(err.Error(), "请核对参数取值范围（如画质 uhd/hd/sd、时段 HH:MM-HH:MM、三态 0/1/2）")
			}
			return &ActionResult{
				OK:      true,
				Summary: fmt.Sprintf("已更新 %s·%s(%s) 策略：%s", t.Platform, t.AnchorName, t.RoomID, out.Message),
				Data:    out,
			}, nil
		},
	})

	// 6. recorder_rename_anchor (新增效率动作)
	e.register(ActionSpec{
		Name:        "recorder_rename_anchor",
		Domain:      "recorder",
		Title:       "修改主播备注名",
		Description: "直接更新 builtin_urls.txt 与内存中的主播自定义备注名，免去手工编辑文本文件。",
		Scope:       ScopeOperate,
		Risk:        RiskWrite,
		InputSchema: mergeSchemas(anchorTargetSchema(), map[string]any{
			"new_name": map[string]any{"type": "string", "description": "新的自定义备注名"},
		}, []string{"new_name"}),
		Handler: func(ctx context.Context, call *CallContext) (*ActionResult, error) {
			var in struct {
				anchorTargetInput
				NewName string `json:"new_name"`
			}
			if err := call.DecodeArgs(&in); err != nil {
				return nil, err
			}
			t, aerr := ResolveAnchor(in.Target, in.Platform, in.RoomID)
			if aerr != nil {
				return nil, aerr
			}
			if call.DryRun {
				return &ActionResult{
					OK:      true,
					DryRun:  true,
					Summary: fmt.Sprintf("[预演] 将把 %s·%s(%s) 重命名为 %q", t.Platform, t.AnchorName, t.RoomID, in.NewName),
				}, nil
			}
			if err := call.SaveUndoBuiltinURLs(fmt.Sprintf("重命名主播 %s -> %s", t.AnchorName, in.NewName)); err != nil {
				return nil, err
			}
			if err := recorder.RenameAnchor(t.Platform, t.RoomID, in.NewName); err != nil {
				return nil, errInvalidArgs(err.Error(), "请确认 new_name 非空且 builtin_urls.txt 存在该记录")
			}
			return &ActionResult{
				OK:      true,
				Summary: fmt.Sprintf("已将 %s(%s) 备注名从 %q 修改为 %q", t.Platform, t.RoomID, t.AnchorName, strings.TrimSpace(in.NewName)),
			}, nil
		},
	})

	// 7. recorder_delete_anchor
	e.register(ActionSpec{
		Name:        "recorder_delete_anchor",
		Domain:      "recorder",
		Title:       "彻底删除指定主播",
		Description: "停止监控并从 builtin_urls.txt 彻底移除指定主播（不会删除磁盘已有历史录像）。属于高危动作，受确认闸保护。",
		Scope:       ScopeAdmin,
		Risk:        RiskDestructive,
		InputSchema: anchorTargetSchema(),
		Handler: func(ctx context.Context, call *CallContext) (*ActionResult, error) {
			var in anchorTargetInput
			if err := call.DecodeArgs(&in); err != nil {
				return nil, err
			}
			t, aerr := ResolveAnchor(in.Target, in.Platform, in.RoomID)
			if aerr != nil {
				return nil, aerr
			}
			if blocked, ok := call.CheckDestructiveConfirm(
				fmt.Sprintf("从监控名单彻底删除 %s·%s(%s)（历史录像不受影响）", t.Platform, t.AnchorName, t.RoomID),
				map[string]any{"platform": t.Platform, "room_id": t.RoomID, "anchor_name": t.AnchorName, "status": t.Status},
			); !ok {
				return blocked, nil
			}
			if err := call.SaveUndoBuiltinURLs(fmt.Sprintf("删除主播 %s·%s(%s)", t.Platform, t.AnchorName, t.RoomID)); err != nil {
				return nil, err
			}
			out, err := recorder.ControlAnchor(recorder.AnchorControlInput{
				Action: "delete", Platform: t.Platform, RoomID: t.RoomID,
			})
			if err != nil {
				return nil, errInternal(err.Error())
			}
			return &ActionResult{
				OK:      true,
				Summary: fmt.Sprintf("已删除主播 %s·%s(%s)", t.Platform, t.AnchorName, t.RoomID),
				Data:    out,
			}, nil
		},
	})

	// 8. recorder_batch_anchors
	e.register(ActionSpec{
		Name:        "recorder_batch_anchors",
		Domain:      "recorder",
		Title:       "按条件或名单批量操作主播",
		Description: "对符合筛选条件（平台/状态/关键词）或指定 targets 列表的一批主播执行批量 pause / resume / probe_now / cut_now / set_flags / delete。批量删除或单次影响 ≥5 位主播时自动触发确认闸。",
		Scope:       ScopeOperate,
		Risk:        RiskWrite,
		InputSchema: map[string]any{
			"type":     "object",
			"required": []string{"action"},
			"properties": map[string]any{
				"action":   map[string]any{"type": "string", "enum": []string{"pause", "resume", "probe_now", "cut_now", "set_flags", "delete"}},
				"platform": map[string]any{"type": "string", "description": "按平台筛选"},
				"status":   map[string]any{"type": "string", "description": "按状态筛选：live / paused / monitoring / error"},
				"keyword":  map[string]any{"type": "string", "description": "按昵称/房间号/标题关键字筛选"},
				"targets":  map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "显式指定目标列表（支持昵称/房间号/Platform_RoomID）"},
				"policy":   policySchemaObject("当 action=set_flags 时必填的策略字段"),
			},
		},
		Handler: func(ctx context.Context, call *CallContext) (*ActionResult, error) {
			var in struct {
				Action   string        `json:"action"`
				Platform string        `json:"platform"`
				Status   string        `json:"status"`
				Keyword  string        `json:"keyword"`
				Targets  []string      `json:"targets"`
				Policy   *policyFields `json:"policy"`
			}
			if err := call.DecodeArgs(&in); err != nil {
				return nil, err
			}
			act := strings.ToLower(strings.TrimSpace(in.Action))
			switch act {
			case "pause", "resume", "probe_now", "cut_now", "set_flags", "delete":
			default:
				return nil, errInvalidArgs("无效批量动作 "+in.Action, "可用: pause / resume / probe_now / cut_now / set_flags / delete")
			}
			if act == "delete" && !call.Caller.Scope.Allows(ScopeAdmin) {
				return nil, &ActionError{HTTPStatus: 403, Code: "FORBIDDEN_SCOPE", Message: "批量删除主播需要 admin 权限"}
			}
			if act == "set_flags" && (in.Policy == nil || !in.Policy.hasAny()) {
				return nil, errInvalidArgs("action=set_flags 时必须提供 policy 字段", "请传入至少一个要批量修改的策略字段")
			}

			var matched []recorder.BuiltinTaskStatus
			if in.Targets != nil {
				seen := map[string]bool{}
				for _, raw := range in.Targets {
					t, aerr := ResolveAnchor(raw, in.Platform, "")
					if aerr != nil {
						return nil, aerr
					}
					k := t.Platform + "_" + t.RoomID
					if !seen[k] {
						seen[k] = true
						matched = append(matched, *t)
					}
				}
			} else {
				if strings.TrimSpace(in.Platform) == "" && strings.TrimSpace(in.Status) == "" && strings.TrimSpace(in.Keyword) == "" {
					return nil, errInvalidArgs("批量操作必须至少指定 targets、platform、status 或 keyword 之一", "如要全员启停请使用 recorder_control_all")
				}
				matched = recorder.GetBuiltinRecorderTasks()
			}
			matched, filterErr := filterAnchors(matched, anchorFilter{
				Platform: in.Platform, Status: in.Status, Keyword: in.Keyword,
			})
			if filterErr != nil {
				return nil, filterErr
			}

			if len(matched) == 0 && call.ConfirmToken == "" {
				return &ActionResult{OK: true, Summary: "没有匹配到任何主播，未执行变更", Data: map[string]any{"matched": 0}}, nil
			}

			ids := sortedAnchorIDs(matched)
			names := make([]string, 0, len(matched))
			for _, t := range matched {
				names = append(names, fmt.Sprintf("%s·%s(%s)", t.Platform, t.AnchorName, t.RoomID))
			}
			impact := map[string]any{"action": act, "count": len(matched), "anchors": names, "anchor_ids": ids}

			// 批量删除或影响 ≥5 人时触发确认闸
			if act == "delete" || len(matched) >= 5 || call.DryRun || call.ConfirmToken != "" {
				if blocked, ok := call.CheckDestructiveConfirm(
					fmt.Sprintf("批量对 %d 位主播执行 %s", len(matched), act),
					impact,
				); !ok {
					return blocked, nil
				}
			}

			if act == "pause" || act == "resume" || act == "set_flags" || act == "delete" {
				if err := call.SaveUndoBuiltinURLs(fmt.Sprintf("批量 %s (%d 位主播)", act, len(matched))); err != nil {
					return nil, err
				}
			}

			succeeded := 0
			failures := make([]map[string]any, 0)
			for _, t := range matched {
				var ctrl recorder.AnchorControlInput
				if act == "set_flags" {
					ctrl = in.Policy.toControlInput(t.Platform, t.RoomID)
				} else {
					ctrl = recorder.AnchorControlInput{Action: act, Platform: t.Platform, RoomID: t.RoomID}
				}
				if _, err := recorder.ControlAnchor(ctrl); err != nil {
					failures = append(failures, map[string]any{"platform": t.Platform, "room_id": t.RoomID, "anchor_name": t.AnchorName, "error": err.Error()})
				} else {
					succeeded++
				}
			}
			return &ActionResult{
				OK:      len(failures) == 0,
				Summary: fmt.Sprintf("批量 %s 完成：成功 %d / %d，失败 %d", act, succeeded, len(matched), len(failures)),
				Data:    map[string]any{"succeeded": succeeded, "failed": len(failures), "failures": failures, "anchors": names},
			}, nil
		},
	})

	// 9. recorder_control_all
	e.register(ActionSpec{
		Name:        "recorder_control_all",
		Domain:      "recorder",
		Title:       "全员暂停或全员恢复监控",
		Description: "对所有内置直播间一键执行 pause_all（全部暂停并注释名单）或 resume_all（全部恢复监控）。属于高危动作，受确认闸保护。",
		Scope:       ScopeAdmin,
		Risk:        RiskDestructive,
		InputSchema: map[string]any{
			"type":     "object",
			"required": []string{"action"},
			"properties": map[string]any{
				"action": map[string]any{"type": "string", "enum": []string{"pause_all", "resume_all"}},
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
			if act != "pause_all" && act != "resume_all" {
				return nil, errInvalidArgs("action 必须为 pause_all 或 resume_all", "")
			}
			targets := recorder.GetBuiltinRecorderTasks()
			total := len(targets)
			if blocked, ok := call.CheckDestructiveConfirm(
				fmt.Sprintf("对全部 %d 位主播执行 %s", total, act),
				map[string]any{"action": act, "total_anchors": total, "anchor_ids": sortedAnchorIDs(targets)},
			); !ok {
				return blocked, nil
			}
			if err := call.SaveUndoBuiltinURLs("全员控制 " + act); err != nil {
				return nil, err
			}
			n, err := recorder.ControlAllTargets(act, targets)
			if errors.Is(err, recorder.ErrAnchorSetChanged) {
				return nil, errConflict(err.Error(), "请刷新名单后重新确认")
			}
			if err != nil {
				return nil, errInternal(err.Error())
			}
			return &ActionResult{
				OK:      true,
				Summary: fmt.Sprintf("已执行 %s，共影响 %d 位主播", act, n),
				Data:    map[string]any{"action": act, "affected": n},
			}, nil
		},
	})

	// 10. recorder_export_list (新增效率动作)
	e.register(ActionSpec{
		Name:        "recorder_export_list",
		Domain:      "recorder",
		Title:       "导出内置监控名单",
		Description: "导出当前 builtin_urls.txt 原文或结构化主播清单，便于备份、核对或批量迁移。",
		Scope:       ScopeRead,
		Risk:        RiskRead,
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"format": map[string]any{"type": "string", "enum": []string{"txt", "json"}, "description": "默认 txt"},
			},
		},
		Handler: func(ctx context.Context, call *CallContext) (*ActionResult, error) {
			var in struct {
				Format string `json:"format"`
			}
			if err := call.DecodeArgs(&in); err != nil {
				return nil, err
			}
			if strings.EqualFold(in.Format, "json") {
				tasks := recorder.GetBuiltinRecorderTasks()
				return &ActionResult{
					OK:      true,
					Summary: fmt.Sprintf("已导出 %d 条结构化监控记录", len(tasks)),
					Data:    tasks,
				}, nil
			}
			raw, err := recorder.ExportAnchorLines()
			if err != nil {
				return nil, errInternal("读取 builtin_urls.txt 失败: " + err.Error())
			}
			lines := 0
			for _, l := range strings.Split(raw, "\n") {
				if strings.TrimSpace(l) != "" {
					lines++
				}
			}
			return &ActionResult{
				OK:      true,
				Summary: fmt.Sprintf("已导出 builtin_urls.txt 共 %d 行", lines),
				Data:    map[string]any{"lines": lines, "content": raw},
			}, nil
		},
	})

	// 11. recorder_get_snapshot
	e.register(ActionSpec{
		Name:        "recorder_get_snapshot",
		Domain:      "recorder",
		Title:       "获取主播实时监控画面截图",
		Description: "读取指定主播最新本地无损封面截图（MCP 原生返回图像块，支持视觉大模型直接检查是否黑屏/绿屏花屏/挂机离席）。",
		Scope:       ScopeRead,
		Risk:        RiskRead,
		InputSchema: anchorTargetSchema(),
		Handler: func(ctx context.Context, call *CallContext) (*ActionResult, error) {
			var in anchorTargetInput
			if err := call.DecodeArgs(&in); err != nil {
				return nil, err
			}
			t, aerr := ResolveAnchor(in.Target, in.Platform, in.RoomID)
			if aerr != nil {
				return nil, aerr
			}
			coverPath, ok := recorder.CoverImagePath(t.Platform, t.RoomID)
			if !ok {
				return nil, errNotFound(
					fmt.Sprintf("主播 %s·%s(%s) 当前暂无本地监控截图", t.Platform, t.AnchorName, t.RoomID),
					"仅正在录制或开启截屏且已完成抽帧的主播会生成本地截图",
				)
			}
			raw, err := os.ReadFile(coverPath)
			if err != nil {
				return nil, errInternal("读取截图文件失败: " + err.Error())
			}
			fi, _ := os.Stat(coverPath)
			updatedAt := ""
			if fi != nil {
				updatedAt = fi.ModTime().Format("2006-01-02 15:04:05")
			}
			img := ImagePayload{
				MimeType:   "image/png",
				DataBase64: base64.StdEncoding.EncodeToString(raw),
				FileName:   filepath.Base(coverPath),
				UpdatedAt:  updatedAt,
				ByteSize:   len(raw),
			}
			return &ActionResult{
				OK:      true,
				Summary: fmt.Sprintf("已获取 %s·%s(%s) 最新实时画面（更新于 %s，%.1f KB）", t.Platform, t.AnchorName, t.RoomID, updatedAt, float64(len(raw))/1024),
				Data: map[string]any{
					"platform":    t.Platform,
					"room_id":     t.RoomID,
					"anchor_name": t.AnchorName,
					"status":      t.Status,
					"live_title":  t.LiveTitle,
					"updated_at":  updatedAt,
					"byte_size":   len(raw),
				},
				Images: []ImagePayload{img},
			}, nil
		},
	})

	// 12. recorder_get_stats
	e.register(ActionSpec{
		Name:        "recorder_get_stats",
		Domain:      "recorder",
		Title:       "获取内置录制磁盘与近 14 天趋势统计",
		Description: "按主播和日期聚合主目录及备选目录的磁盘占用、录像文件数、有录天数与近 14 天每日增长趋势。",
		Scope:       ScopeRead,
		Risk:        RiskRead,
		Handler: func(ctx context.Context, call *CallContext) (*ActionResult, error) {
			st := recorder.StatsSnapshot()
			return &ActionResult{
				OK:      true,
				Summary: fmt.Sprintf("录制总占用 %s，共 %d 个录像文件，覆盖 %d 位主播", st.TotalSize, st.TotalFiles, len(st.Anchors)),
				Data:    st,
			}, nil
		},
	})

	// 域 4：内置引擎全局配置与 Cookie（4 个 Action）

	// 13. recorder_get_config
	e.register(ActionSpec{
		Name:        "recorder_get_config",
		Domain:      "recorder_config",
		Title:       "查看内置录制引擎全局配置",
		Description: "读取内置引擎全部参数（画质、切片、保存路径、溢出备选目录、截图/视频水印、花屏检测、高光全部参数、姿态门参数、海外代理、全局标题黑名单、弹幕），自动剥离 Cookie 明文。",
		Scope:       ScopeRead,
		Risk:        RiskRead,
		Handler: func(ctx context.Context, call *CallContext) (*ActionResult, error) {
			snap := *recorder.Config()
			snap.Cookies = recorder.BuiltinCookieConfig{}
			return &ActionResult{OK: true, Summary: "已获取内置录制引擎配置（已剥离 Cookie）", Data: snap}, nil
		},
	})

	// 14. recorder_patch_config
	e.register(ActionSpec{
		Name:        "recorder_patch_config",
		Domain:      "recorder_config",
		Title:       "增量修改内置录制引擎配置",
		Description: "按 Patch 语义局部修改内置引擎参数（未传字段严格保留，绝不会误清水印文案/高光开关/备选目录）。若切换 video_watermark_enable（将触发全员重开录制并 FFmpeg 重编码），会触发确认闸提醒 CPU 影响。",
		Scope:       ScopeOperate,
		Risk:        RiskWrite,
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"quality":                         map[string]any{"type": "string", "enum": []string{"uhd", "hd", "sd"}},
				"segment_time":                    map[string]any{"type": "integer", "description": "自动分片时长（分钟，0=不分片）"},
				"save_path":                       map[string]any{"type": "string", "description": "主录制落盘根目录"},
				"save_path_fallbacks":             map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "备选溢出目录白名单（空数组=关闭）"},
				"min_free_gb":                     map[string]any{"type": "number", "description": "主目录剩余空间告警/切换阈值（GB）"},
				"screenshot_interval":             map[string]any{"type": "integer", "description": "截图间隔（秒）"},
				"watermark_enable":                map[string]any{"type": "boolean", "description": "截图水印开关"},
				"video_watermark_enable":          map[string]any{"type": "boolean", "description": "视频烧录水印开关（注意：开启将触发重编码吃 CPU 并重开活跃录制）"},
				"watermark_text":                  map[string]any{"type": "string"},
				"watermark_format":                map[string]any{"type": "string"},
				"watermark_position":              map[string]any{"type": "string"},
				"watermark_font_size":             map[string]any{"type": "integer"},
				"watermark_font_color":            map[string]any{"type": "string"},
				"flaw_detect_enable":              map[string]any{"type": "boolean", "description": "花屏检测开关"},
				"flaw_detect_action":              map[string]any{"type": "string", "enum": []string{"log", "restart"}},
				"flaw_detect_interval":            map[string]any{"type": "integer", "description": "检测间隔（秒，>=10）"},
				"flaw_detect_ratio":               map[string]any{"type": "number", "description": "异常纯色像素占比阈值 (0,1]"},
				"flaw_max_restarts":               map[string]any{"type": "integer", "description": "单场最多花屏重录次数"},
				"highlight_enable":                map[string]any{"type": "boolean"},
				"highlight_only_upload":           map[string]any{"type": "boolean"},
				"highlight_motion_weight":         map[string]any{"type": "number"},
				"highlight_audio_weight":          map[string]any{"type": "number"},
				"highlight_danmaku_weight":        map[string]any{"type": "number"},
				"highlight_threshold":             map[string]any{"type": "number"},
				"highlight_min_duration":          map[string]any{"type": "integer"},
				"highlight_max_duration":          map[string]any{"type": "integer"},
				"highlight_per_clip":              map[string]any{"type": "integer"},
				"highlight_merge_gap":             map[string]any{"type": "integer", "description": "相邻候选段合并间隔（秒，0=关闭合并）"},
				"highlight_smooth_window":         map[string]any{"type": "integer"},
				"highlight_exit_ratio":            map[string]any{"type": "number"},
				"highlight_min_ac1":               map[string]any{"type": "number"},
				"highlight_analyze_workers":       map[string]any{"type": "integer", "description": "高光分析并发路数（1-4）"},
				"highlight_claim_ttl_min":         map[string]any{"type": "integer", "description": "高光认领保留时长（分钟，10-10080）"},
				"highlight_source_retention_days": map[string]any{"type": "integer", "description": "异常源片兜底保留天数（0=关闭）"},
				"overseas_proxy":                  map[string]any{"type": "string", "description": "海外平台代理 URL（空串=清空）"},
				"title_block_keywords":            map[string]any{"type": "string", "description": "全局标题黑名单关键词"},
				"danmaku_enable":                  map[string]any{"type": "boolean"},
				"danmaku_upload":                  map[string]any{"type": "boolean"},
			},
		},
		Handler: func(ctx context.Context, call *CallContext) (*ActionResult, error) {
			var in struct {
				Quality                      *string   `json:"quality"`
				SegmentTime                  *int      `json:"segment_time"`
				SavePath                     *string   `json:"save_path"`
				SavePathFallbacks            *[]string `json:"save_path_fallbacks"`
				MinFreeGB                    *float64  `json:"min_free_gb"`
				ScreenshotInterval           *int      `json:"screenshot_interval"`
				WatermarkEnable              *bool     `json:"watermark_enable"`
				VideoWatermarkEnable         *bool     `json:"video_watermark_enable"`
				WatermarkText                *string   `json:"watermark_text"`
				WatermarkFormat              *string   `json:"watermark_format"`
				WatermarkPosition            *string   `json:"watermark_position"`
				WatermarkFontSize            *int      `json:"watermark_font_size"`
				WatermarkFontColor           *string   `json:"watermark_font_color"`
				FlawDetectEnable             *bool     `json:"flaw_detect_enable"`
				FlawDetectAction             *string   `json:"flaw_detect_action"`
				FlawDetectInterval           *int      `json:"flaw_detect_interval"`
				FlawDetectRatio              *float64  `json:"flaw_detect_ratio"`
				FlawMaxRestarts              *int      `json:"flaw_max_restarts"`
				HighlightEnable              *bool     `json:"highlight_enable"`
				HighlightOnlyUpload          *bool     `json:"highlight_only_upload"`
				HighlightMotionW             *float64  `json:"highlight_motion_weight"`
				HighlightAudioW              *float64  `json:"highlight_audio_weight"`
				HighlightDanmakuW            *float64  `json:"highlight_danmaku_weight"`
				HighlightThreshold           *float64  `json:"highlight_threshold"`
				HighlightMinDur              *int      `json:"highlight_min_duration"`
				HighlightMaxDur              *int      `json:"highlight_max_duration"`
				HighlightPerClip             *int      `json:"highlight_per_clip"`
				HighlightMergeGap            *int      `json:"highlight_merge_gap"`
				HighlightSmoothWindow        *int      `json:"highlight_smooth_window"`
				HighlightExitRatio           *float64  `json:"highlight_exit_ratio"`
				HighlightMinAC1              *float64  `json:"highlight_min_ac1"`
				HighlightAnalyzeWorkers      *int      `json:"highlight_analyze_workers"`
				HighlightClaimTTLMin         *int      `json:"highlight_claim_ttl_min"`
				HighlightSourceRetentionDays *int      `json:"highlight_source_retention_days"`
				OverseasProxy                *string   `json:"overseas_proxy"`
				TitleBlockKeywords           *string   `json:"title_block_keywords"`
				DanmakuEnable                *bool     `json:"danmaku_enable"`
				DanmakuUpload                *bool     `json:"danmaku_upload"`
			}
			if err := call.DecodeArgs(&in); err != nil {
				return nil, err
			}
			changes := make([]string, 0)
			cur := recorder.Config()
			wmSwitching := in.VideoWatermarkEnable != nil && *in.VideoWatermarkEnable != cur.VideoWatermarkEnable

			mutate := func(b *config.BuiltinSettings) error {
				if in.Quality != nil {
					q := strings.TrimSpace(*in.Quality)
					if q != "uhd" && q != "hd" && q != "sd" {
						return fmt.Errorf("无效画质 %q（可用: uhd / hd / sd）", q)
					}
					b.Quality = q
					changes = append(changes, "quality="+q)
				}
				if in.SegmentTime != nil {
					if *in.SegmentTime < 0 {
						return fmt.Errorf("segment_time 不能为负数")
					}
					b.SegmentTime = *in.SegmentTime
					changes = append(changes, fmt.Sprintf("segment_time=%d", *in.SegmentTime))
				}
				if in.SavePath != nil && strings.TrimSpace(*in.SavePath) != "" {
					b.SavePath = strings.TrimSpace(*in.SavePath)
					changes = append(changes, "save_path="+b.SavePath)
				}
				if in.SavePathFallbacks != nil {
					b.SavePathFallbacks = *in.SavePathFallbacks
					changes = append(changes, fmt.Sprintf("save_path_fallbacks(%d个)", len(*in.SavePathFallbacks)))
				}
				if in.MinFreeGB != nil {
					b.MinFreeGB = *in.MinFreeGB
					changes = append(changes, fmt.Sprintf("min_free_gb=%.1f", *in.MinFreeGB))
				}
				if in.ScreenshotInterval != nil && *in.ScreenshotInterval > 0 {
					b.ScreenshotInterval = *in.ScreenshotInterval
					changes = append(changes, fmt.Sprintf("screenshot_interval=%d", *in.ScreenshotInterval))
				}
				if in.WatermarkEnable != nil {
					b.WatermarkEnable = *in.WatermarkEnable
					changes = append(changes, fmt.Sprintf("watermark_enable=%v", *in.WatermarkEnable))
				}
				if in.VideoWatermarkEnable != nil {
					b.VideoWatermarkEnable = *in.VideoWatermarkEnable
					changes = append(changes, fmt.Sprintf("video_watermark_enable=%v", *in.VideoWatermarkEnable))
				}
				if in.WatermarkText != nil {
					b.WatermarkText = *in.WatermarkText
					changes = append(changes, "watermark_text")
				}
				if in.WatermarkFormat != nil {
					b.WatermarkFormat = *in.WatermarkFormat
					changes = append(changes, "watermark_format")
				}
				if in.WatermarkPosition != nil {
					b.WatermarkPosition = *in.WatermarkPosition
					changes = append(changes, "watermark_position="+*in.WatermarkPosition)
				}
				if in.WatermarkFontSize != nil && *in.WatermarkFontSize > 0 {
					b.WatermarkFontSize = *in.WatermarkFontSize
					changes = append(changes, fmt.Sprintf("watermark_font_size=%d", *in.WatermarkFontSize))
				}
				if in.WatermarkFontColor != nil && *in.WatermarkFontColor != "" {
					b.WatermarkFontColor = *in.WatermarkFontColor
					changes = append(changes, "watermark_font_color="+*in.WatermarkFontColor)
				}
				if in.FlawDetectEnable != nil {
					b.FlawDetectEnable = *in.FlawDetectEnable
					changes = append(changes, fmt.Sprintf("flaw_detect_enable=%v", *in.FlawDetectEnable))
				}
				if in.FlawDetectAction != nil {
					if *in.FlawDetectAction != "log" && *in.FlawDetectAction != "restart" {
						return fmt.Errorf("flaw_detect_action 仅支持 log 或 restart")
					}
					b.FlawDetectAction = *in.FlawDetectAction
					changes = append(changes, "flaw_detect_action="+*in.FlawDetectAction)
				}
				if in.FlawDetectInterval != nil && *in.FlawDetectInterval > 0 {
					b.FlawDetectInterval = *in.FlawDetectInterval
					changes = append(changes, fmt.Sprintf("flaw_detect_interval=%d", *in.FlawDetectInterval))
				}
				if in.FlawDetectRatio != nil && *in.FlawDetectRatio > 0 {
					b.FlawDetectRatio = *in.FlawDetectRatio
					changes = append(changes, fmt.Sprintf("flaw_detect_ratio=%.2f", *in.FlawDetectRatio))
				}
				if in.FlawMaxRestarts != nil && *in.FlawMaxRestarts > 0 {
					b.FlawMaxRestarts = *in.FlawMaxRestarts
					changes = append(changes, fmt.Sprintf("flaw_max_restarts=%d", *in.FlawMaxRestarts))
				}
				if in.HighlightEnable != nil {
					b.HighlightEnable = *in.HighlightEnable
					changes = append(changes, fmt.Sprintf("highlight_enable=%v", *in.HighlightEnable))
				}
				if in.HighlightOnlyUpload != nil {
					b.HighlightOnlyUpload = *in.HighlightOnlyUpload
					changes = append(changes, fmt.Sprintf("highlight_only_upload=%v", *in.HighlightOnlyUpload))
				}
				if in.HighlightMotionW != nil {
					b.HighlightMotionW = *in.HighlightMotionW
					changes = append(changes, fmt.Sprintf("highlight_motion_weight=%.2f", *in.HighlightMotionW))
				}
				if in.HighlightAudioW != nil {
					b.HighlightAudioW = *in.HighlightAudioW
					changes = append(changes, fmt.Sprintf("highlight_audio_weight=%.2f", *in.HighlightAudioW))
				}
				if in.HighlightDanmakuW != nil {
					if *in.HighlightDanmakuW < 0 {
						return fmt.Errorf("highlight_danmaku_weight 不能为负数")
					}
					b.HighlightDanmakuW = *in.HighlightDanmakuW
					changes = append(changes, fmt.Sprintf("highlight_danmaku_weight=%.2f", *in.HighlightDanmakuW))
				}
				if in.HighlightThreshold != nil && *in.HighlightThreshold > 0 {
					b.HighlightThreshold = *in.HighlightThreshold
					changes = append(changes, fmt.Sprintf("highlight_threshold=%.2f", *in.HighlightThreshold))
				}
				if in.HighlightMinDur != nil && *in.HighlightMinDur > 0 {
					b.HighlightMinDur = *in.HighlightMinDur
					changes = append(changes, fmt.Sprintf("highlight_min_duration=%d", *in.HighlightMinDur))
				}
				if in.HighlightMaxDur != nil && *in.HighlightMaxDur > 0 {
					b.HighlightMaxDur = *in.HighlightMaxDur
					changes = append(changes, fmt.Sprintf("highlight_max_duration=%d", *in.HighlightMaxDur))
				}
				if in.HighlightPerClip != nil && *in.HighlightPerClip > 0 {
					b.HighlightPerClip = *in.HighlightPerClip
					changes = append(changes, fmt.Sprintf("highlight_per_clip=%d", *in.HighlightPerClip))
				}
				if in.HighlightMergeGap != nil {
					if *in.HighlightMergeGap < 0 {
						return fmt.Errorf("highlight_merge_gap 不能为负数")
					}
					b.HighlightMergeGap = *in.HighlightMergeGap
					b.HighlightMergeGapSet = true
					changes = append(changes, fmt.Sprintf("highlight_merge_gap=%d", *in.HighlightMergeGap))
				}
				if in.HighlightSmoothWindow != nil && *in.HighlightSmoothWindow > 0 {
					b.HighlightSmoothWindow = *in.HighlightSmoothWindow
					changes = append(changes, fmt.Sprintf("highlight_smooth_window=%d", *in.HighlightSmoothWindow))
				}
				if in.HighlightExitRatio != nil {
					b.HighlightExitRatio = *in.HighlightExitRatio
					changes = append(changes, fmt.Sprintf("highlight_exit_ratio=%.2f", *in.HighlightExitRatio))
				}
				if in.HighlightMinAC1 != nil {
					b.HighlightMinAC1 = *in.HighlightMinAC1
					changes = append(changes, fmt.Sprintf("highlight_min_ac1=%.2f", *in.HighlightMinAC1))
				}
				if in.HighlightAnalyzeWorkers != nil && *in.HighlightAnalyzeWorkers > 0 {
					b.HighlightAnalyzeWorkers = *in.HighlightAnalyzeWorkers
					changes = append(changes, fmt.Sprintf("highlight_analyze_workers=%d", *in.HighlightAnalyzeWorkers))
				}
				if in.HighlightClaimTTLMin != nil && *in.HighlightClaimTTLMin > 0 {
					v := *in.HighlightClaimTTLMin
					b.HighlightClaimTTLMin = &v
					changes = append(changes, fmt.Sprintf("highlight_claim_ttl_min=%d", v))
				}
				if in.HighlightSourceRetentionDays != nil {
					v := *in.HighlightSourceRetentionDays
					b.HighlightSourceRetentionDays = &v
					changes = append(changes, fmt.Sprintf("highlight_source_retention_days=%d", v))
				}
				if in.OverseasProxy != nil {
					if err := recorder.ValidateOverseasProxy(*in.OverseasProxy); err != nil {
						return err
					}
					b.OverseasProxy = strings.TrimSpace(*in.OverseasProxy)
					changes = append(changes, "overseas_proxy")
				}
				if in.TitleBlockKeywords != nil {
					b.TitleBlockKeywords = strings.TrimSpace(*in.TitleBlockKeywords)
					changes = append(changes, "title_block_keywords")
				}
				if in.DanmakuEnable != nil {
					b.DanmakuEnable = *in.DanmakuEnable
					changes = append(changes, fmt.Sprintf("danmaku_enable=%v", *in.DanmakuEnable))
				}
				if in.DanmakuUpload != nil {
					b.DanmakuUpload = *in.DanmakuUpload
					changes = append(changes, fmt.Sprintf("danmaku_upload=%v", *in.DanmakuUpload))
				}
				return nil
			}

			probe := *cur
			if err := mutate(&probe); err != nil {
				return nil, errInvalidArgs(err.Error(), "请核对内置配置参数取值范围")
			}
			if len(changes) == 0 {
				return nil, errInvalidArgs("未提供任何需要修改的内置引擎配置字段", "")
			}

			// 切换视频烧录水印会重开全部活跃录制并触发 FFmpeg 重编码，强制触发确认闸提醒
			if wmSwitching || call.DryRun || call.ConfirmToken != "" {
				warn := "修改内置引擎配置：" + strings.Join(changes, ", ")
				if wmSwitching {
					warn += "（⚠️ 切换视频烧录水印会立即重开所有活跃录制会话，开启后会由直通转为 FFmpeg 重编码，显著增加 CPU 占用）"
				}
				impact := map[string]any{"changes": changes, "will_restart_recordings": wmSwitching}
				if wmSwitching {
					impact["anchor_ids"] = sortedAnchorIDs(recorder.GetBuiltinRecorderTasks())
				}
				if blocked, ok := call.CheckDestructiveConfirm(warn, impact); !ok {
					return blocked, nil
				}
			}

			if err := call.SaveUndoConfig("修改内置引擎配置：" + strings.Join(changes, ", ")); err != nil {
				return nil, err
			}
			changes = changes[:0]
			restarted, err := recorder.PatchBuiltinSettings(mutate)
			if err != nil {
				return nil, errInternal("保存内置引擎配置失败: " + err.Error())
			}
			summary := "已增量更新内置引擎配置：" + strings.Join(changes, ", ")
			if restarted {
				summary += "（已自动按新配置重开活跃录制会话）"
			}
			return &ActionResult{
				OK:      true,
				Summary: summary,
				Data:    map[string]any{"changes": changes, "restarted_recordings": restarted},
			}, nil
		},
	})

	// 15. recorder_get_cookie_health
	e.register(ActionSpec{
		Name:        "recorder_get_cookie_health",
		Domain:      "recorder_config",
		Title:       "查看各平台 Cookie 配置与健康状态",
		Description: "返回 5 大平台（Douyin/Kuaishou/Soop/Bilibili/Twitch）是否已配置 Cookie 及最新探活健康状态与原因，绝不暴露 Cookie 明文。",
		Scope:       ScopeRead,
		Risk:        RiskRead,
		Handler: func(ctx context.Context, call *CallContext) (*ActionResult, error) {
			flags := recorder.CookieSetFlags()
			health := recorder.GetBuiltinCookieHealth()
			return &ActionResult{
				OK:      true,
				Summary: "已获取 5 平台 Cookie 配置与健康状态（已脱敏）",
				Data:    map[string]any{"configured": flags, "health": health},
			}, nil
		},
	})

	// 16. recorder_set_cookie
	e.register(ActionSpec{
		Name:        "recorder_set_cookie",
		Domain:      "recorder_config",
		Title:       "单平台增量更新 Cookie",
		Description: "仅更新或清空指定单个平台的防爬虫 Cookie（绝不影响其余 4 个平台），更新后自动重置探活错误计数并触发即时校验。",
		Scope:       ScopeOperate,
		Risk:        RiskWrite,
		InputSchema: map[string]any{
			"type":     "object",
			"required": []string{"platform", "cookie"},
			"properties": map[string]any{
				"platform": map[string]any{"type": "string", "enum": []string{"douyin", "kuaishou", "soop", "bilibili", "twitch"}},
				"cookie":   map[string]any{"type": "string", "description": "新 Cookie 字符串（空串表示清空该平台 Cookie）"},
			},
		},
		Handler: func(ctx context.Context, call *CallContext) (*ActionResult, error) {
			var in struct {
				Platform string  `json:"platform"`
				Cookie   *string `json:"cookie"`
			}
			if err := call.DecodeArgs(&in); err != nil {
				return nil, err
			}
			if strings.TrimSpace(in.Platform) == "" {
				return nil, errInvalidArgs("platform 不能为空", "可用: douyin / kuaishou / soop / bilibili / twitch")
			}
			if in.Cookie == nil || (*in.Cookie != "" && strings.TrimSpace(*in.Cookie) == "") {
				return nil, errInvalidArgs("cookie 必须为有效字符串", "如需清空请显式传入空字符串")
			}
			if call.DryRun {
				if *in.Cookie == "" {
					return &ActionResult{OK: true, DryRun: true, Summary: fmt.Sprintf("[预演] 将清空平台 %s 的 Cookie", in.Platform)}, nil
				}
				return &ActionResult{OK: true, DryRun: true, Summary: fmt.Sprintf("[预演] 将更新平台 %s 的 Cookie（长度 %d）", in.Platform, len(*in.Cookie))}, nil
			}
			if err := call.SaveUndoConfig("更新平台 Cookie: " + in.Platform); err != nil {
				return nil, err
			}
			if err := recorder.SetPlatformCookie(in.Platform, *in.Cookie); err != nil {
				return nil, errInvalidArgs(err.Error(), "")
			}
			actionDesc := "已更新"
			if *in.Cookie == "" {
				actionDesc = "已清空"
			}
			return &ActionResult{
				OK:      true,
				Summary: fmt.Sprintf("%s平台 %s 的 Cookie（其余平台未改动，探活状态已重置）", actionDesc, in.Platform),
			}, nil
		},
	})
}

// ---------- 辅助结构体与筛选工具 ----------

type anchorTargetInput struct {
	Target   string `json:"target"`
	Platform string `json:"platform"`
	RoomID   string `json:"room_id"`
}

func anchorTargetSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"target":   map[string]any{"type": "string", "description": "主播昵称、自定义备注名、房间号或 Platform_RoomID（模糊匹配，重名时自动返回候选消歧）"},
			"platform": map[string]any{"type": "string", "description": "可选精确平台：Douyin / Kuaishou / Bilibili / Twitch / Soop"},
			"room_id":  map[string]any{"type": "string", "description": "可选精确房间号"},
		},
	}
}

type policyFields struct {
	Record        *bool   `json:"record,omitempty"`
	Screenshot    *bool   `json:"screenshot,omitempty"`
	ShotInterval  *int    `json:"shot_interval,omitempty"`
	Watermark     *int    `json:"watermark,omitempty"`
	Quality       *string `json:"quality,omitempty"`
	MaxDuration   *int    `json:"max_duration,omitempty"`
	SegmentTime   *int    `json:"segment_time,omitempty"`
	Window        *string `json:"window,omitempty"`
	Highlight     *int    `json:"highlight,omitempty"`
	HighlightOnly *int    `json:"highlight_only,omitempty"`
	TitleBlock    *string `json:"title_block,omitempty"`
	Danmaku       *int    `json:"danmaku,omitempty"`
}

func (p policyFields) hasAny() bool {
	return p.Record != nil || p.Screenshot != nil || p.ShotInterval != nil || p.Watermark != nil ||
		p.Quality != nil || p.MaxDuration != nil || p.SegmentTime != nil || p.Window != nil ||
		p.Highlight != nil || p.HighlightOnly != nil || p.TitleBlock != nil || p.Danmaku != nil
}

func (p policyFields) toControlInput(platform, roomID string) recorder.AnchorControlInput {
	return recorder.AnchorControlInput{
		Action:        "set_flags",
		Platform:      platform,
		RoomID:        roomID,
		Record:        p.Record,
		Screenshot:    p.Screenshot,
		ShotInterval:  p.ShotInterval,
		Watermark:     p.Watermark,
		Quality:       p.Quality,
		MaxDuration:   p.MaxDuration,
		SegmentTime:   p.SegmentTime,
		Window:        p.Window,
		Highlight:     p.Highlight,
		HighlightOnly: p.HighlightOnly,
		TitleBlock:    p.TitleBlock,
		Danmaku:       p.Danmaku,
	}
}

func policyFieldProps() map[string]any {
	return map[string]any{
		"record":         map[string]any{"type": "boolean", "description": "是否录制视频"},
		"screenshot":     map[string]any{"type": "boolean", "description": "是否定期截屏"},
		"shot_interval":  map[string]any{"type": "integer", "description": "单主播截图间隔（秒，0=跟随全局）"},
		"watermark":      map[string]any{"type": "integer", "enum": []int{0, 1, 2}, "description": "水印三态：0跟随全局/1强制开/2强制关"},
		"quality":        map[string]any{"type": "string", "description": "画质覆盖：uhd/hd/sd 或空串跟随全局"},
		"max_duration":   map[string]any{"type": "integer", "description": "单场最长录制时长（分钟，0=不限）"},
		"segment_time":   map[string]any{"type": "integer", "description": "单主播切片时长（分钟，0=跟随全局）"},
		"window":         map[string]any{"type": "string", "description": "录制时段 HH:MM-HH:MM（空串=全天）"},
		"highlight":      map[string]any{"type": "integer", "enum": []int{0, 1, 2}, "description": "高光切片三态：0跟随/1强制开/2强制关"},
		"highlight_only": map[string]any{"type": "integer", "enum": []int{0, 1, 2}, "description": "只传高光三态：0跟随/1只传高光/2原片高光都传"},
		"title_block":    map[string]any{"type": "string", "description": "单主播标题过滤词（逗号或竖线分隔，空串=清空）"},
		"danmaku":        map[string]any{"type": "integer", "enum": []int{0, 1, 2}, "description": "弹幕录制三态：0跟随/1强制开/2强制关"},
	}
}

func policySchemaObject(desc string) map[string]any {
	return map[string]any{
		"type":        "object",
		"description": desc,
		"properties":  policyFieldProps(),
	}
}

func mergeSchemas(base map[string]any, extraProps map[string]any, required []string) map[string]any {
	props := map[string]any{}
	if bp, ok := base["properties"].(map[string]any); ok {
		for k, v := range bp {
			props[k] = v
		}
	}
	for k, v := range extraProps {
		props[k] = v
	}
	out := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		out["required"] = required
	}
	return out
}

type anchorFilter struct {
	Platform      string
	Status        string
	Keyword       string
	OnlyErrors    bool
	Highlight     *int
	HighlightOnly *int
	Danmaku       *int
	HasTitleBlock bool
}

// sortedAnchorIDs 对预览、确认、执行使用同一份排序后的房间快照。
func sortedAnchorIDs(tasks []recorder.BuiltinTaskStatus) []string {
	sort.Slice(tasks, func(i, j int) bool {
		if tasks[i].Platform != tasks[j].Platform {
			return tasks[i].Platform < tasks[j].Platform
		}
		return tasks[i].RoomID < tasks[j].RoomID
	})
	ids := make([]string, 0, len(tasks))
	for _, t := range tasks {
		ids = append(ids, t.Platform+"_"+t.RoomID)
	}
	return ids
}

func filterAnchors(all []recorder.BuiltinTaskStatus, f anchorFilter) ([]recorder.BuiltinTaskStatus, *ActionError) {
	normPlat := NormalizePlatformName(f.Platform)
	st := strings.ToLower(strings.TrimSpace(f.Status))
	var matchStatus func(recorder.BuiltinTaskStatus) bool
	switch st {
	case "":
	case "live", "recording", "录制中":
		matchStatus = func(t recorder.BuiltinTaskStatus) bool { return recorder.IsLiveStatus(t.Status) }
	case "paused", "已暂停":
		matchStatus = func(t recorder.BuiltinTaskStatus) bool { return t.IsPaused }
	case "monitoring", "idle", "待播", "监控中":
		matchStatus = func(t recorder.BuiltinTaskStatus) bool { return !t.IsPaused && !recorder.IsLiveStatus(t.Status) }
	case "error", "异常":
		matchStatus = func(t recorder.BuiltinTaskStatus) bool {
			return t.LastError != "" || t.FlawCount > 0 || t.ReconnectCount > 0
		}
	default:
		return nil, errInvalidArgs("未知的主播状态 "+f.Status, "可用状态：live / paused / monitoring / error")
	}
	kw := strings.ToLower(strings.TrimSpace(f.Keyword))
	out := make([]recorder.BuiltinTaskStatus, 0, len(all))
	for _, t := range all {
		if normPlat != "" && !strings.EqualFold(t.Platform, normPlat) {
			continue
		}
		if matchStatus != nil && !matchStatus(t) {
			continue
		}
		if f.OnlyErrors && t.LastError == "" && t.FlawCount == 0 && t.ReconnectCount == 0 {
			continue
		}
		if f.Highlight != nil && t.Highlight != *f.Highlight {
			continue
		}
		if f.HighlightOnly != nil && t.HighlightOnly != *f.HighlightOnly {
			continue
		}
		if f.Danmaku != nil && t.Danmaku != *f.Danmaku {
			continue
		}
		if f.HasTitleBlock && strings.TrimSpace(t.TitleBlock) == "" {
			continue
		}
		if kw != "" {
			hay := strings.ToLower(t.AnchorName + " " + t.RoomID + " " + t.LiveTitle + " " + t.Platform)
			if !strings.Contains(hay, kw) {
				continue
			}
		}
		out = append(out, t)
	}
	return out, nil
}

func anchorSortPriority(t recorder.BuiltinTaskStatus) int {
	if recorder.IsLiveStatus(t.Status) {
		return 0
	}
	if t.LastError != "" || t.FlawCount > 0 {
		return 1
	}
	if !t.IsPaused {
		return 2
	}
	return 3
}
