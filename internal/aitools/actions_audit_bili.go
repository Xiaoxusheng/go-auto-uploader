package aitools

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"upload/internal/app"
	"upload/internal/bilibili"
	"upload/internal/config"
	"upload/internal/recorder"
)

func (e *Engine) registerAuditAndBiliActions() {
	// 1. logs_query
	e.register(ActionSpec{
		Name:        "logs_query",
		Domain:      "logs",
		Title:       "检索或尾部读取系统运行日志",
		Description: "按日志级别（info/warn/error）、关键字与分页/尾部条数检索纯文本系统运行日志（不受前端加密影响）。",
		Scope:       ScopeRead,
		Risk:        RiskRead,
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"level":   map[string]any{"type": "string", "enum": []string{"", "info", "warn", "error"}, "description": "按级别过滤"},
				"keyword": map[string]any{"type": "string", "description": "关键字或模块标签，如 [BUILTIN] / [UPLOAD] / [COOKIE] / 主播名"},
				"page":    map[string]any{"type": "integer", "description": "页码（从 1 开始，最新在前）"},
				"limit":   map[string]any{"type": "integer", "description": "每页条数，默认 50（上限 300）"},
				"asc":     map[string]any{"type": "boolean", "description": "true 按时间正序取最后 limit 条（tail 风格）"},
			},
		},
		Handler: func(ctx context.Context, call *CallContext) (*ActionResult, error) {
			var in struct {
				Level   string `json:"level"`
				Keyword string `json:"keyword"`
				Page    int    `json:"page"`
				Limit   int    `json:"limit"`
				Asc     bool   `json:"asc"`
			}
			if err := call.DecodeArgs(&in); err != nil {
				return nil, err
			}
			if in.Page < 1 {
				in.Page = 1
			}
			if in.Limit <= 0 || in.Limit > 300 {
				in.Limit = 50
			}
			lvl := strings.ToLower(strings.TrimSpace(in.Level))
			if lvl == "warning" {
				lvl = "warn"
			} else if lvl == "err" {
				lvl = "error"
			}
			if in.Asc {
				all := app.AppLogs.SnapshotAsc(lvl, in.Keyword)
				total := len(all)
				if total > in.Limit {
					all = all[total-in.Limit:]
				}
				return &ActionResult{
					OK:      true,
					Summary: fmt.Sprintf("共匹配 %d 条日志，返回尾部 %d 条", total, len(all)),
					Data:    map[string]any{"total": total, "items": all},
				}, nil
			}
			all := app.AppLogs.Snapshot(lvl, in.Keyword)
			total := len(all)
			start := (in.Page - 1) * in.Limit
			items := all[:0]
			if start < total {
				items = all[start:min(start+in.Limit, total)]
			}
			return &ActionResult{
				OK:      true,
				Summary: fmt.Sprintf("共匹配 %d 条日志，返回第 %d 页共 %d 条", total, in.Page, len(items)),
				Data:    map[string]any{"total": total, "page": in.Page, "limit": in.Limit, "items": items},
			}, nil
		},
	})

	// 2. ai_list_audit
	e.register(ActionSpec{
		Name:        "ai_list_audit",
		Domain:      "audit",
		Title:       "查询 AI 调用审计流水与可撤销快照",
		Description: "查看近期 AI 接口调用审计记录（时间、来源、Key、Action、脱敏入参、结果、耗时）以及当前可用的回滚快照列表。",
		Scope:       ScopeRead,
		Risk:        RiskRead,
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"limit":       map[string]any{"type": "integer", "description": "返回条数，默认 30（上限 200）"},
				"action":      map[string]any{"type": "string", "description": "按 Action 名称关键字过滤"},
				"key":         map[string]any{"type": "string", "description": "按 API Key 名称或 ID 过滤"},
				"only_errors": map[string]any{"type": "boolean", "description": "仅看失败/被拦截的调用"},
			},
		},
		Handler: func(ctx context.Context, call *CallContext) (*ActionResult, error) {
			var in struct {
				Limit      int    `json:"limit"`
				Action     string `json:"action"`
				Key        string `json:"key"`
				OnlyErrors bool   `json:"only_errors"`
			}
			if err := call.DecodeArgs(&in); err != nil {
				return nil, err
			}
			if in.Limit <= 0 {
				in.Limit = 30
			}
			entries := e.audit.List(in.Limit, in.Action, in.Key, in.OnlyErrors)
			undos := e.audit.ListUndos()
			return &ActionResult{
				OK:      true,
				Summary: fmt.Sprintf("返回最近 %d 条 AI 审计记录，当前保留 %d 个可撤销快照", len(entries), len(undos)),
				Data:    map[string]any{"entries": entries, "undo_snapshots": undos},
			}, nil
		},
	})

	// 3. ai_undo_last_write
	e.register(ActionSpec{
		Name:        "ai_undo_last_write",
		Domain:      "audit",
		Title:       "撤销 AI 最近一次配置或名单修改",
		Description: "从写前自动快照中恢复 config.json / builtin_urls.txt / 外置名单到修改前的状态，支持 dry_run 预览将要回滚哪一步。",
		Scope:       ScopeOperate,
		Risk:        RiskWrite,
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"audit_id": map[string]any{"type": "string", "description": "可选：指定要撤销的快照 audit_id；留空默认撤销最新一条"},
			},
		},
		Handler: func(ctx context.Context, call *CallContext) (*ActionResult, error) {
			var in struct {
				AuditID string `json:"audit_id"`
			}
			if err := call.DecodeArgs(&in); err != nil {
				return nil, err
			}
			snap, err := e.audit.PeekUndo(in.AuditID)
			if err != nil {
				return nil, errNotFound(err.Error(), "可先调用 ai_list_audit 查看当前可撤销的快照清单")
			}
			if call.DryRun {
				return &ActionResult{
					OK:      true,
					DryRun:  true,
					Summary: fmt.Sprintf("[预演] 将回滚快照 %s（原操作：%s / %s / 种类：%s）", snap.AuditID, snap.Action, snap.Summary, snap.Kind),
					Data:    map[string]any{"audit_id": snap.AuditID, "time": snap.Time, "action": snap.Action, "kind": snap.Kind, "summary": snap.Summary},
				}, nil
			}
			snap, err = e.audit.PopUndo(in.AuditID)
			if err != nil {
				return nil, errNotFound(err.Error(), "")
			}
			switch snap.Kind {
			case "config":
				if snap.ConfigState == nil {
					return nil, errInternal("快照配置状态为空")
				}
				// 恢复配置时保护当前 AI 密钥表不被意外回滚覆盖
				if err := e.store.UpdateAndSave(func(cur *config.Config) {
					keepAI := cur.AI
					keepUser, keepPass := cur.DashboardUser, cur.DashboardPass
					*cur = *snap.ConfigState
					cur.AI = keepAI
					cur.DashboardUser = keepUser
					cur.DashboardPass = keepPass
				}); err != nil {
					return nil, errInternal("回滚 config.json 失败: " + err.Error())
				}
				nextB := e.store.Get().Builtin
				recorder.SetConfig(&nextB)
				app.TriggerScan("ai-undo-config")
			case "builtin_urls":
				if err := recorder.RestoreAnchorLines(snap.TextState); err != nil {
					return nil, errInternal("回滚 builtin_urls.txt 失败: " + err.Error())
				}
			case "ext_streamers":
				if e.deps.RestoreExtRawFile == nil {
					return nil, errInternal("外置名单恢复器未注入")
				}
				if err := e.deps.RestoreExtRawFile(snap.TextState); err != nil {
					return nil, errInternal("回滚外置名单失败: " + err.Error())
				}
			default:
				return nil, errInternal("未知快照类型: " + snap.Kind)
			}
			return &ActionResult{
				OK:      true,
				Summary: fmt.Sprintf("已成功撤销原操作「%s」（%s），目标 %s 已恢复", snap.Summary, snap.Action, snap.Kind),
				Data:    map[string]any{"restored_audit_id": snap.AuditID, "kind": snap.Kind, "original_action": snap.Action},
			}, nil
		},
	})

	// 4. bilibili_check_login（可选功能：需 ai.enable_bpublish = true）
	e.register(ActionSpec{
		Name:            "bilibili_check_login",
		Domain:          "bilibili",
		Title:           "检查 B 站投稿凭据登录态",
		Description:     "使用 config.json 的 bilibili 段凭据调用 Nav 接口校验当前登录态与用户名（不泄露凭据明文）。",
		Scope:           ScopeRead,
		Risk:            RiskRead,
		OptionalFeature: "bpublish",
		Handler: func(ctx context.Context, call *CallContext) (*ActionResult, error) {
			b := e.store.Get().Bilibili
			if b.SessData == "" || b.BiliJct == "" || b.DedeUserID == "" {
				return nil, errConflict("config.json 中缺少 B 站投稿凭据 (sessdata / bili_jct / dedeuserid)", "")
			}
			cctx, cancel := context.WithTimeout(ctx, 15*time.Second)
			defer cancel()
			cli := bilibili.NewClient(b.SessData, b.BiliJct, b.DedeUserID)
			info, err := cli.Nav(cctx)
			if err != nil {
				return &ActionResult{OK: true, Summary: "B 站登录态已失效: " + err.Error(), Data: map[string]any{"logged_in": false, "error": err.Error()}}, nil
			}
			return &ActionResult{
				OK:      true,
				Summary: fmt.Sprintf("B 站登录态正常：%s (mid=%d)", info.Uname, info.Mid),
				Data:    map[string]any{"logged_in": true, "uname": info.Uname, "mid": info.Mid},
			}, nil
		},
	})

	// 5. bilibili_publish_video（可选功能：需 ai.enable_bpublish = true）
	e.register(ActionSpec{
		Name:            "bilibili_publish_video",
		Domain:          "bilibili",
		Title:           "投稿本地录制/高光视频到 B 站",
		Description:     "将录制根目录内的指定本地视频文件上传并投稿到 B 站（复用 internal/bilibili 校验与投稿逻辑）。属于外部发布高危动作，受确认闸保护，强烈建议先 dry_run=true 验证登录态与参数。",
		Scope:           ScopeAdmin,
		Risk:            RiskDestructive,
		OptionalFeature: "bpublish",
		InputSchema: map[string]any{
			"type":     "object",
			"required": []string{"video_path", "title"},
			"properties": map[string]any{
				"video_path": map[string]any{"type": "string", "description": "本地视频路径（必须位于已配置的录制目录内）"},
				"cover_path": map[string]any{"type": "string", "description": "可选封面图片路径"},
				"title":      map[string]any{"type": "string", "description": "稿件标题"},
				"desc":       map[string]any{"type": "string", "description": "稿件简介（留空用配置默认）"},
				"tag":        map[string]any{"type": "string", "description": "标签，逗号分隔（留空用配置默认）"},
				"tid":        map[string]any{"type": "integer", "description": "分区 ID（留空用配置默认）"},
				"copyright":  map[string]any{"type": "integer", "enum": []int{1, 2}, "description": "1=自制 2=转载"},
				"source":     map[string]any{"type": "string", "description": "转载来源（copyright=2 时必填）"},
				"dynamic":    map[string]any{"type": "string", "description": "同步动态文案"},
				"no_reprint": map[string]any{"type": "boolean", "description": "声明禁止转载"},
			},
		},
		Handler: func(ctx context.Context, call *CallContext) (*ActionResult, error) {
			var in struct {
				VideoPath string `json:"video_path"`
				CoverPath string `json:"cover_path"`
				Title     string `json:"title"`
				Desc      string `json:"desc"`
				Tag       string `json:"tag"`
				Tid       int    `json:"tid"`
				Copyright int    `json:"copyright"`
				Source    string `json:"source"`
				Dynamic   string `json:"dynamic"`
				NoReprint *bool  `json:"no_reprint"`
			}
			if err := call.DecodeArgs(&in); err != nil {
				return nil, err
			}
			if strings.TrimSpace(in.VideoPath) == "" || strings.TrimSpace(in.Title) == "" {
				return nil, errInvalidArgs("video_path 与 title 均为必填", "")
			}
			cleanVideo, err := verifyInsideRecordRoots(in.VideoPath)
			if err != nil {
				return nil, errInvalidArgs(err.Error(), "安全限制：仅允许投稿已配置录制目录内的视频文件")
			}
			fi, err := os.Stat(cleanVideo)
			if err != nil || fi.IsDir() {
				return nil, errNotFound("视频文件不存在或不可读: "+cleanVideo, "")
			}
			b := e.store.Get().Bilibili
			if b.SessData == "" || b.BiliJct == "" || b.DedeUserID == "" {
				return nil, errConflict("config.json 中缺少 B 站投稿凭据", "")
			}
			tag := firstNonEmpty(in.Tag, b.Tag)
			desc := firstNonEmpty(in.Desc, b.Desc)
			tid := in.Tid
			if tid <= 0 {
				tid = b.Tid
			}
			cp := in.Copyright
			if cp == 0 {
				cp = b.Copyright
			}
			src := firstNonEmpty(in.Source, b.Source)
			noRep := b.NoReprint
			if in.NoReprint != nil {
				noRep = *in.NoReprint
			}
			if strings.TrimSpace(tag) == "" {
				return nil, errInvalidArgs("tag 不能为空（至少一个标签）", "")
			}
			if cp == 2 && strings.TrimSpace(src) == "" {
				return nil, errInvalidArgs("转载稿件（copyright=2）必须填写 source 来源", "")
			}

			impact := map[string]any{
				"video": filepath.Base(cleanVideo), "size_mb": fmt.Sprintf("%.1f MB", float64(fi.Size())/1048576),
				"title": in.Title, "tag": tag, "tid": tid, "copyright": cp,
			}
			if blocked, ok := call.CheckDestructiveConfirm(fmt.Sprintf("向 B 站公开投稿视频「%s」", in.Title), impact); !ok {
				return blocked, nil
			}

			cctx, cancel := context.WithTimeout(ctx, 30*time.Minute)
			defer cancel()
			cli := bilibili.NewClient(b.SessData, b.BiliJct, b.DedeUserID)
			if _, err := cli.Nav(cctx); err != nil {
				return nil, errConflict("B 站登录态校验失败: "+err.Error(), "")
			}
			coverURL := ""
			if strings.TrimSpace(in.CoverPath) != "" {
				cleanCover, cerr := verifyInsideRecordRoots(in.CoverPath)
				if cerr != nil {
					return nil, errInvalidArgs("封面路径不合法: "+cerr.Error(), "")
				}
				if coverURL, err = cli.UploadCover(cctx, cleanCover); err != nil {
					return nil, errInternal("封面上传失败: " + err.Error())
				}
			}
			up, err := cli.UploadVideo(cctx, cleanVideo, nil)
			if err != nil {
				return nil, errInternal("视频上传失败: " + err.Error())
			}
			aid, bvid, err := cli.SubmitArchive(cctx, bilibili.ArchiveParams{
				Title: in.Title, Desc: desc, Tag: tag, Cover: coverURL, Tid: tid,
				Copyright: cp, Source: src, Dynamic: in.Dynamic, NoReprint: noRep,
				BizID: up.BizID, VideoFilename: up.Filename,
			})
			if err != nil {
				return nil, errInternal("投稿提交失败: " + err.Error())
			}
			return &ActionResult{
				OK:      true,
				Summary: fmt.Sprintf("B 站投稿成功：%s (bvid=%s)", in.Title, bvid),
				Data:    map[string]any{"aid": aid, "bvid": bvid, "url": "https://www.bilibili.com/video/" + bvid},
			}, nil
		},
	})
}

func verifyInsideRecordRoots(p string) (string, error) {
	absP, err := filepath.Abs(strings.TrimSpace(p))
	if err != nil {
		return "", err
	}
	for _, root := range recorder.RecordRoots() {
		absR, rerr := filepath.Abs(root)
		if rerr != nil {
			continue
		}
		rel, rerr := filepath.Rel(absR, absP)
		if rerr == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
			return absP, nil
		}
	}
	return "", fmt.Errorf("路径 %q 不在已配置的录制目录白名单内", p)
}
