package aitools

import (
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"

	"upload/internal/app"
)

func (e *Engine) registerHighlightAndPoseActions() {
	// ---------- 域 6：高光切片管线（4 个） ----------

	// 1. highlight_get_live
	e.register(ActionSpec{
		Name:        "highlight_get_live",
		Domain:      "highlight",
		Title:       "查看高光实时分析队列与今日统计",
		Description: "返回高光分析管线的待分析积压数、队头列表、当前正在分析的片与阶段、今日产出统计及最近判定结果。",
		Scope:       ScopeRead,
		Risk:        RiskRead,
		Handler: func(ctx context.Context, call *CallContext) (*ActionResult, error) {
			snap := app.HighlightLiveStatus()
			return &ActionResult{OK: true, Summary: "已获取高光切片实时分析队列快照", Data: snap}, nil
		},
	})

	// 2. highlight_get_thumb
	e.register(ActionSpec{
		Name:        "highlight_get_thumb",
		Domain:      "highlight",
		Title:       "获取高光源片缩略图",
		Description: "返回指定高光源片的 JPEG 缩略图（MCP 原生返回图像块，供视觉 AI 复核画面）。",
		Scope:       ScopeRead,
		Risk:        RiskRead,
		InputSchema: map[string]any{
			"type":     "object",
			"required": []string{"clip"},
			"properties": map[string]any{
				"clip": map[string]any{"type": "string", "description": "高光源片文件名（防路径穿越仅取文件名）"},
			},
		},
		Handler: func(ctx context.Context, call *CallContext) (*ActionResult, error) {
			var in struct {
				Clip string `json:"clip"`
			}
			if err := call.DecodeArgs(&in); err != nil {
				return nil, err
			}
			clip := filepath.Base(in.Clip)
			if clip == "" || clip == "." || clip == "/" || clip == "\\" {
				return nil, errInvalidArgs("clip 必填", "请传入高光源片文件名")
			}
			pos, err := app.HighlightThumb(clip)
			if err != nil {
				return nil, errNotFound("未找到该切片缩略图: "+err.Error(), "请先通过 highlight_get_live 或 highlight_list_results 确认切片名")
			}
			raw, err := os.ReadFile(pos)
			if err != nil {
				return nil, errInternal("读取缩略图失败: " + err.Error())
			}
			return &ActionResult{
				OK:      true,
				Summary: fmt.Sprintf("已获取高光切片 %s 缩略图（%.1f KB）", clip, float64(len(raw))/1024),
				Data:    map[string]any{"clip": clip, "byte_size": len(raw)},
				Images: []ImagePayload{{
					MimeType:   "image/jpeg",
					DataBase64: base64.StdEncoding.EncodeToString(raw),
					FileName:   filepath.Base(pos),
					ByteSize:   len(raw),
				}},
			}, nil
		},
	})

	// 3. highlight_list_results (新增效率动作)
	e.register(ActionSpec{
		Name:        "highlight_list_results",
		Domain:      "highlight",
		Title:       "检索高光历史分析记录",
		Description: "按主播/切片名关键字与状态（produced/empty/failed/retrying）检索 highlight_status.json 历史分析结果与失败原因。",
		Scope:       ScopeRead,
		Risk:        RiskRead,
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"keyword": map[string]any{"type": "string", "description": "主播名或切片名子串"},
				"status":  map[string]any{"type": "string", "enum": []string{"produced", "empty", "failed", "retrying"}},
				"limit":   map[string]any{"type": "integer", "description": "返回条数，默认 50（上限 200）"},
			},
		},
		Handler: func(ctx context.Context, call *CallContext) (*ActionResult, error) {
			var in struct {
				Keyword string `json:"keyword"`
				Status  string `json:"status"`
				Limit   int    `json:"limit"`
			}
			if err := call.DecodeArgs(&in); err != nil {
				return nil, err
			}
			items, total := app.HighlightResultsList(in.Keyword, in.Status, in.Limit)
			return &ActionResult{
				OK:      true,
				Summary: fmt.Sprintf("共匹配 %d 条高光分析历史，返回最新 %d 条", total, len(items)),
				Data:    map[string]any{"total": total, "items": items},
			}, nil
		},
	})

	// 4. highlight_retry_clip (新增效率动作)
	e.register(ActionSpec{
		Name:        "highlight_retry_clip",
		Domain:      "highlight",
		Title:       "重置并强制重跑指定切片的高光分析",
		Description: "清除指定切片的失败/冷却记录，使其在下一轮扫描立刻重新进入高光分析队列（要求本地源片仍在磁盘）。",
		Scope:       ScopeOperate,
		Risk:        RiskWrite,
		InputSchema: map[string]any{
			"type":     "object",
			"required": []string{"clip"},
			"properties": map[string]any{
				"clip": map[string]any{"type": "string", "description": "切片路径、clip_key 或唯一文件名子串"},
			},
		},
		Handler: func(ctx context.Context, call *CallContext) (*ActionResult, error) {
			var in struct {
				Clip string `json:"clip"`
			}
			if err := call.DecodeArgs(&in); err != nil {
				return nil, err
			}
			if call.DryRun {
				return &ActionResult{OK: true, DryRun: true, Summary: fmt.Sprintf("[预演] 将重置切片 %q 的高光分析状态以重新排队", in.Clip)}, nil
			}
			key, err := app.HighlightRetryClip(in.Clip)
			if err != nil {
				return nil, errNotFound(err.Error(), "请先调用 highlight_list_results 核对准确 clip_key 或文件名")
			}
			return &ActionResult{
				OK:      true,
				Summary: fmt.Sprintf("已重置切片 %s 的高光分析记录，将在下轮调度自动重跑", filepath.Base(key)),
				Data:    map[string]any{"clip_key": key},
			}, nil
		},
	})

	// ---------- 域 7：姿态语义门与自动训练管线（6 个） ----------

	// 5. pose_get_summary
	e.register(ActionSpec{
		Name:        "pose_get_summary",
		Domain:      "pose",
		Title:       "获取姿态训练总览与最优参数对比",
		Description: "返回姿态训练片池规模、特征进度、最近一次重定标最优三阈值（vis/face/det）与当前线上参数的指标对比。",
		Scope:       ScopeRead,
		Risk:        RiskRead,
		Handler: func(ctx context.Context, call *CallContext) (*ActionResult, error) {
			if e.deps.PoseSummary == nil {
				return nil, errInternal("姿态训练摘要服务未注入")
			}
			data, err := e.deps.PoseSummary()
			if err != nil {
				return nil, errInternal(err.Error())
			}
			return &ActionResult{OK: true, Summary: "已获取姿态训练总览", Data: data}, nil
		},
	})

	// 6. pose_get_live
	e.register(ActionSpec{
		Name:        "pose_get_live",
		Domain:      "pose",
		Title:       "获取姿态训练实时入池进度",
		Description: "返回训练管线是否运行中、当前正在处理的切片、待入池队列余量与队头、最近完成/跳过切片、自动应用状态与尾部训练日志。",
		Scope:       ScopeRead,
		Risk:        RiskRead,
		Handler: func(ctx context.Context, call *CallContext) (*ActionResult, error) {
			if e.deps.PoseLive == nil {
				return nil, errInternal("姿态训练实时服务未注入")
			}
			data, err := e.deps.PoseLive()
			if err != nil {
				return nil, errInternal(err.Error())
			}
			return &ActionResult{OK: true, Summary: "已获取姿态训练实时过程", Data: data}, nil
		},
	})

	// 7. pose_list_clips
	e.register(ActionSpec{
		Name:        "pose_list_clips",
		Domain:      "pose",
		Title:       "分页检索姿态训练片池",
		Description: "按关键字与分页参数检索已入池的姿态训练切片清单（新入池在前）。",
		Scope:       ScopeRead,
		Risk:        RiskRead,
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"q":      map[string]any{"type": "string", "description": "切片名或主播名关键字"},
				"offset": map[string]any{"type": "integer", "description": "偏移量（默认 0）"},
				"limit":  map[string]any{"type": "integer", "description": "每页数量（默认 20，上限 100）"},
			},
		},
		Handler: func(ctx context.Context, call *CallContext) (*ActionResult, error) {
			var in struct {
				Q      string `json:"q"`
				Offset int    `json:"offset"`
				Limit  int    `json:"limit"`
			}
			if err := call.DecodeArgs(&in); err != nil {
				return nil, err
			}
			if e.deps.PoseClips == nil {
				return nil, errInternal("姿态训练片池服务未注入")
			}
			data, err := e.deps.PoseClips(in.Offset, in.Limit, in.Q)
			if err != nil {
				return nil, errInternal(err.Error())
			}
			return &ActionResult{OK: true, Summary: "已获取姿态训练片池列表", Data: data}, nil
		},
	})

	// 8. pose_get_clip_detail
	e.register(ActionSpec{
		Name:        "pose_get_clip_detail",
		Domain:      "pose",
		Title:       "查看单个训练片的预标段与姿态特征",
		Description: "返回指定训练切片的预标段 spans、每秒姿态特征与 8 秒窗口聚合判定 windows 及帧数。",
		Scope:       ScopeRead,
		Risk:        RiskRead,
		InputSchema: map[string]any{
			"type":     "object",
			"required": []string{"clip"},
			"properties": map[string]any{
				"clip": map[string]any{"type": "string", "description": "训练切片名"},
			},
		},
		Handler: func(ctx context.Context, call *CallContext) (*ActionResult, error) {
			var in struct {
				Clip string `json:"clip"`
			}
			if err := call.DecodeArgs(&in); err != nil {
				return nil, err
			}
			if e.deps.PoseClipDetail == nil {
				return nil, errInternal("姿态切片详情服务未注入")
			}
			data, err := e.deps.PoseClipDetail(in.Clip)
			if err != nil {
				return nil, errNotFound(err.Error(), "请先调用 pose_list_clips 核对切片名")
			}
			return &ActionResult{OK: true, Summary: fmt.Sprintf("已获取训练片 %s 详情", in.Clip), Data: data}, nil
		},
	})

	// 9. pose_get_thumb
	e.register(ActionSpec{
		Name:        "pose_get_thumb",
		Domain:      "pose",
		Title:       "获取训练片指定帧图像",
		Description: "读取指定姿态训练片的抽帧 JPEG 图像（MCP 原生返回图像块，不传 idx 默认取中间帧）。",
		Scope:       ScopeRead,
		Risk:        RiskRead,
		InputSchema: map[string]any{
			"type":     "object",
			"required": []string{"clip"},
			"properties": map[string]any{
				"clip": map[string]any{"type": "string", "description": "训练切片名"},
				"idx":  map[string]any{"type": "integer", "description": "0 基帧序号（可选，不传取中间帧）"},
			},
		},
		Handler: func(ctx context.Context, call *CallContext) (*ActionResult, error) {
			var in struct {
				Clip string `json:"clip"`
				Idx  *int   `json:"idx"`
			}
			if err := call.DecodeArgs(&in); err != nil {
				return nil, err
			}
			if e.deps.PoseThumb == nil {
				return nil, errInternal("姿态抽帧服务未注入")
			}
			raw, err := e.deps.PoseThumb(in.Clip, in.Idx)
			if err != nil {
				return nil, errNotFound(err.Error(), "请确认切片名存在且已生成帧目录")
			}
			return &ActionResult{
				OK:      true,
				Summary: fmt.Sprintf("已获取训练片 %s 帧图像（%.1f KB）", in.Clip, float64(len(raw))/1024),
				Data:    map[string]any{"clip": in.Clip, "idx": in.Idx, "byte_size": len(raw)},
				Images: []ImagePayload{{
					MimeType:   "image/jpeg",
					DataBase64: base64.StdEncoding.EncodeToString(raw),
					ByteSize:   len(raw),
				}},
			}, nil
		},
	})

	// 10. pose_manage_apply
	e.register(ActionSpec{
		Name:        "pose_manage_apply",
		Domain:      "pose",
		Title:       "应用姿态门最优参数或开关自动应用",
		Description: "支持 action=apply_best（将最新重定标最优三阈值写入线上 config.json）或 action=set_auto_apply（开关自动应用）。",
		Scope:       ScopeOperate,
		Risk:        RiskWrite,
		InputSchema: map[string]any{
			"type":     "object",
			"required": []string{"action"},
			"properties": map[string]any{
				"action": map[string]any{"type": "string", "enum": []string{"apply_best", "set_auto_apply"}},
				"enable": map[string]any{"type": "boolean", "description": "当 action=set_auto_apply 时必填"},
			},
		},
		Handler: func(ctx context.Context, call *CallContext) (*ActionResult, error) {
			var in struct {
				Action string `json:"action"`
				Enable *bool  `json:"enable"`
			}
			if err := call.DecodeArgs(&in); err != nil {
				return nil, err
			}
			switch in.Action {
			case "apply_best":
				if call.DryRun {
					return &ActionResult{OK: true, DryRun: true, Summary: "[预演] 将把最近一次重定标最优三阈值写入线上姿态门配置"}, nil
				}
				if e.deps.PoseApplyBest == nil {
					return nil, errInternal("姿态参数发布服务未注入")
				}
				if err := call.SaveUndoConfig("应用姿态重定标最优参数"); err != nil {
					return nil, err
				}
				res, err := e.deps.PoseApplyBest()
				if err != nil {
					return nil, errConflict(err.Error(), "请确认姿态门已开启且存在可读的重定标结果")
				}
				return &ActionResult{OK: true, Summary: "已应用重定标最优姿态门参数到线上配置", Data: res}, nil

			case "set_auto_apply":
				if in.Enable == nil {
					return nil, errInvalidArgs("action=set_auto_apply 时必须提供 enable 布尔值", "")
				}
				if call.DryRun {
					return &ActionResult{OK: true, DryRun: true, Summary: fmt.Sprintf("[预演] 将把姿态参数自动应用开关设为 %v", *in.Enable)}, nil
				}
				if e.deps.PoseAutoApply == nil {
					return nil, errInternal("姿态自动应用服务未注入")
				}
				res, err := e.deps.PoseAutoApply(*in.Enable)
				if err != nil {
					return nil, errInternal(err.Error())
				}
				return &ActionResult{OK: true, Summary: fmt.Sprintf("已将姿态最优参数自动应用设为 %v", *in.Enable), Data: res}, nil

			default:
				return nil, errInvalidArgs("action 仅支持 apply_best 或 set_auto_apply", "")
			}
		},
	})
}
