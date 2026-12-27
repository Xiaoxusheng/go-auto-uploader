package aitools

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"upload/internal/app"
	"upload/internal/config"
	"upload/internal/notification"
	"upload/internal/recorder"
	"upload/internal/remote"
	"upload/internal/storage"
)

func (e *Engine) registerSystemActions() {
	// 1. system_health_check
	e.register(ActionSpec{
		Name:        "system_health_check",
		Domain:      "system",
		Title:       "全系统综合体检",
		Description: "一键聚合诊断：运行态、磁盘与备选溢出目录水位、5 平台 Cookie 健康异常、高频重连/花屏/报错主播、上传队列失败积压、高光队列状态以及最近 ERROR 日志摘要。",
		Scope:       ScopeRead,
		Risk:        RiskRead,
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"error_log_limit": map[string]any{"type": "integer", "description": "返回的最近 ERROR 日志条数，默认 10（上限 50）"},
			},
		},
		Handler: func(ctx context.Context, call *CallContext) (*ActionResult, error) {
			var in struct {
				ErrorLogLimit int `json:"error_log_limit"`
			}
			if err := call.DecodeArgs(&in); err != nil {
				return nil, err
			}
			if in.ErrorLogLimit <= 0 || in.ErrorLogLimit > 50 {
				in.ErrorLogLimit = 10
			}

			var sysStatus map[string]any
			if e.deps.BuildStatusData != nil {
				sysStatus = e.deps.BuildStatusData()
			}
			var queue map[string]any
			if e.deps.BuildQueueData != nil {
				queue = e.deps.BuildQueueData()
			}

			tasks := recorder.GetBuiltinRecorderTasks()
			var liveCount, pausedCount, errorCount int
			problemAnchors := make([]map[string]any, 0)
			for _, t := range tasks {
				if t.IsPaused {
					pausedCount++
				} else if recorder.IsLiveStatus(t.Status) {
					liveCount++
				}
				if t.LastError != "" || t.FlawCount > 0 || t.ReconnectCount >= 3 {
					errorCount++
					problemAnchors = append(problemAnchors, map[string]any{
						"platform":        t.Platform,
						"room_id":         t.RoomID,
						"anchor_name":     t.AnchorName,
						"status":          t.Status,
						"last_error":      t.LastError,
						"flaw_count":      t.FlawCount,
						"reconnect_count": t.ReconnectCount,
					})
				}
			}

			cookieHealth := recorder.GetBuiltinCookieHealth()
			cookieIssues := make([]recorder.CookieHealth, 0)
			for _, h := range cookieHealth {
				if h.State == "invalid" || h.State == "suspect" {
					cookieIssues = append(cookieIssues, h)
				}
			}

			errLogs := app.AppLogs.Snapshot("error", "")
			if len(errLogs) > in.ErrorLogLimit {
				errLogs = errLogs[:in.ErrorLogLimit]
			}

			hlLive := app.HighlightLiveStatus()
			cfg := e.store.Get()

			issues := make([]string, 0)
			if len(cookieIssues) > 0 {
				issues = append(issues, fmt.Sprintf("%d 个平台 Cookie 异常", len(cookieIssues)))
			}
			if len(problemAnchors) > 0 {
				issues = append(issues, fmt.Sprintf("%d 个主播存在报错/花屏/高频重连", len(problemAnchors)))
			}
			if qFail, ok := queue["failed"].(int64); ok && qFail > 0 {
				issues = append(issues, fmt.Sprintf("上传失败队列积压 %d 条", qFail))
			}
			if diskFree, ok := sysStatus["diskFree"].(int64); ok && diskFree > 0 && float64(diskFree)/1073741824 < max(cfg.Builtin.MinFreeGB, 10) {
				issues = append(issues, fmt.Sprintf("主目录磁盘剩余仅 %.2f GB", float64(diskFree)/1073741824))
			}

			summary := fmt.Sprintf("体检完成：监控 %d 人（录制中 %d / 已暂停 %d），", len(tasks), liveCount, pausedCount)
			if len(issues) == 0 {
				summary += "未发现严重异常。"
			} else {
				summary += "发现 " + strings.Join(issues, "；") + "。"
			}

			return &ActionResult{
				OK:      true,
				Summary: summary,
				Data: map[string]any{
					"issues":          issues,
					"system":          sysStatus,
					"queue":           queue,
					"recorder_counts": map[string]int{"total": len(tasks), "live": liveCount, "paused": pausedCount, "with_issues": errorCount},
					"problem_anchors": problemAnchors,
					"cookie_health":   cookieHealth,
					"cookie_issues":   cookieIssues,
					"highlight_live":  hlLive,
					"recent_errors":   errLogs,
					"enable_upload":   cfg.EnableUpload,
					"min_free_gb":     cfg.Builtin.MinFreeGB,
					"fallbacks":       cfg.Builtin.SavePathFallbacks,
				},
			}, nil
		},
	})

	// 2. system_get_status
	e.register(ActionSpec{
		Name:        "system_get_status",
		Domain:      "system",
		Title:       "获取系统运行状态",
		Description: "返回上传与扫描运行态、OpenList Token 有效性、并发工作线程、扫描间隔、当前与日/夜限速、运行时长、磁盘剩余、FFmpeg 内存占用及各目录状态。",
		Scope:       ScopeRead,
		Risk:        RiskRead,
		Handler: func(ctx context.Context, call *CallContext) (*ActionResult, error) {
			if e.deps.BuildStatusData == nil {
				return nil, errInternal("系统状态构建器未注入")
			}
			data := e.deps.BuildStatusData()
			return &ActionResult{OK: true, Summary: "已获取系统运行状态", Data: data}, nil
		},
	})

	// 3. system_get_dirs
	e.register(ActionSpec{
		Name:        "system_get_dirs",
		Domain:      "system",
		Title:       "获取监控目录统计",
		Description: "返回所有监控目录及备选落盘目录的文件总数、已上传数、待上传数、体积及最后扫描时间。",
		Scope:       ScopeRead,
		Risk:        RiskRead,
		Handler: func(ctx context.Context, call *CallContext) (*ActionResult, error) {
			statuses := make([]*storage.DirStatus, 0)
			for _, dir := range app.ScanRoots() {
				dir = strings.TrimSpace(dir)
				if dir == "" {
					continue
				}
				if ds, exists := app.DirStatusStore.Get(dir); exists {
					ds.Mu.RLock()
					clone := &storage.DirStatus{
						Path: ds.Path, TotalFiles: ds.TotalFiles, UploadedFiles: ds.UploadedFiles,
						PendingFiles: ds.PendingFiles, TotalSize: ds.TotalSize,
						UploadedSize: ds.UploadedSize, LastScanTime: ds.LastScanTime,
					}
					ds.Mu.RUnlock()
					statuses = append(statuses, clone)
				} else {
					statuses = append(statuses, &storage.DirStatus{Path: dir, LastScanTime: time.Now().UnixMilli()})
				}
			}
			return &ActionResult{
				OK:      true,
				Summary: fmt.Sprintf("共返回 %d 个监控/备选目录状态", len(statuses)),
				Data:    statuses,
			}, nil
		},
	})

	// 4. upload_service_control
	e.register(ActionSpec{
		Name:        "upload_service_control",
		Domain:      "system",
		Title:       "上传与扫描总控",
		Description: "控制上传扫描引擎总开关：start（启动并扫描）、pause（暂停新任务，保留在途上传）、stop（停止并取消在途上传）、rescan（立即重扫）、relogin（刷新 OpenList 登录授权）。",
		Scope:       ScopeOperate,
		Risk:        RiskWrite,
		InputSchema: map[string]any{
			"type":     "object",
			"required": []string{"action"},
			"properties": map[string]any{
				"action": map[string]any{
					"type":        "string",
					"enum":        []string{"start", "pause", "stop", "rescan", "relogin"},
					"description": "总控动作名称",
				},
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
			if call.DryRun {
				return &ActionResult{OK: true, DryRun: true, Summary: fmt.Sprintf("[预演] 将执行系统总控动作: %s", act)}, nil
			}
			switch act {
			case "start":
				app.SetRunning(true)
				app.SetStartTime(time.Now())
				app.TriggerScan("start")
				return &ActionResult{OK: true, Summary: "已启动上传扫描服务并触发立即扫描"}, nil
			case "pause":
				app.PauseScanning()
				return &ActionResult{OK: true, Summary: "已暂停上传扫描服务（不影响正在录制的直播流）"}, nil
			case "stop":
				app.SetRunning(false)
				return &ActionResult{OK: true, Summary: "已停止上传服务并通知在途上传取消（录制不受影响）"}, nil
			case "rescan":
				app.TriggerScan("rescan")
				return &ActionResult{OK: true, Summary: "已触发深度目录重新扫描"}, nil
			case "relogin":
				if err := app.Login(); err != nil {
					return nil, errInternal("刷新 OpenList 授权失败: " + err.Error())
				}
				return &ActionResult{OK: true, Summary: "OpenList 远端授权凭证已刷新成功"}, nil
			default:
				return nil, errInvalidArgs(fmt.Sprintf("不支持的总控动作 %q", in.Action), "可用动作: start / pause / stop / rescan / relogin")
			}
		},
	})

	// 5. remote_check_path
	e.register(ActionSpec{
		Name:        "remote_check_path",
		Domain:      "system",
		Title:       "校验 OpenList 远端路径",
		Description: "实时验证 OpenList 登录及指定远端挂载根目录是否存在（仅原地址可复用现有凭据，更换服务需管理员和新凭据）。",
		Scope:       ScopeRead,
		Risk:        RiskRead,
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"remote_server":    map[string]any{"type": "string", "description": "OpenList 服务地址（可选，留空用当前配置）"},
				"remote_user":      map[string]any{"type": "string", "description": "用户名（可选）"},
				"remote_pass":      map[string]any{"type": "string", "description": "密码（可选）"},
				"remote_base_path": map[string]any{"type": "string", "description": "远端挂载根目录，如 /home 或 /百度网盘（可选）"},
			},
		},
		Handler: func(ctx context.Context, call *CallContext) (*ActionResult, error) {
			var in struct {
				RemoteServer   string `json:"remote_server"`
				RemoteUser     string `json:"remote_user"`
				RemotePass     string `json:"remote_pass"`
				RemoteBasePath string `json:"remote_base_path"`
			}
			if err := call.DecodeArgs(&in); err != nil {
				return nil, err
			}
			cur := e.store.Get()
			srv, user, pass, err := remote.ResolveCheckCredentials(cur.RemoteServer, cur.RemoteUser, cur.RemotePass, in.RemoteServer, in.RemoteUser, in.RemotePass, call.Caller.Scope.Allows(ScopeAdmin))
			if err != nil {
				return nil, errInvalidArgs(err.Error(), "请使用已配置的 OpenList 地址检查挂载路径")
			}
			baseInput := in.RemoteBasePath
			if strings.TrimSpace(baseInput) == "" {
				baseInput = cur.RemoteBasePath
			}
			tmpCfg := config.Config{RemoteBasePath: baseInput}
			resolvedBase := tmpCfg.RemoteBaseDir()
			resolvedSafe := tmpCfg.SafeBaseDir()

			cli := remote.NewOpenListClient(srv, user, pass, &http.Client{Timeout: 12 * time.Second})
			cctx, cancel := context.WithTimeout(ctx, 15*time.Second)
			defer cancel()
			if err := cli.Login(cctx); err != nil {
				return &ActionResult{
					OK:      true,
					Summary: "OpenList 登录失败: " + err.Error(),
					Data: map[string]any{
						"ok": false, "resolved_base": resolvedBase, "resolved_safe_base": resolvedSafe, "message": err.Error(),
					},
				}, nil
			}
			exists, mountOK, detail, err := cli.VerifyBasePath(cctx, resolvedBase)
			if err != nil {
				return &ActionResult{
					OK:      true,
					Summary: "路径校验请求失败: " + err.Error(),
					Data:    map[string]any{"ok": false, "resolved_base": resolvedBase, "message": err.Error()},
				}, nil
			}
			return &ActionResult{
				OK:      true,
				Summary: fmt.Sprintf("远端路径 %s 校验结果：%s", resolvedBase, detail),
				Data: map[string]any{
					"ok": exists || mountOK, "exists": exists, "mount_ok": mountOK,
					"resolved_base": resolvedBase, "resolved_safe_base": resolvedSafe, "message": detail,
				},
			}, nil
		},
	})

	// 6. system_get_trend
	e.register(ActionSpec{
		Name:        "system_get_trend",
		Domain:      "system",
		Title:       "获取近 7 日上传趋势与主播排行",
		Description: "返回近 7 天每日上传体积/文件数，以及上传占用 Top5 主播排行。",
		Scope:       ScopeRead,
		Risk:        RiskRead,
		Handler: func(ctx context.Context, call *CallContext) (*ActionResult, error) {
			if e.deps.BuildStatsTrendData == nil {
				return nil, errInternal("统计趋势构建器未注入")
			}
			return &ActionResult{OK: true, Summary: "已获取近 7 日上传趋势与 Top5 主播", Data: e.deps.BuildStatsTrendData()}, nil
		},
	})

	// 7. system_send_notify (新增效率动作)
	e.register(ActionSpec{
		Name:        "system_send_notify",
		Domain:      "system",
		Title:       "主动推送通知消息",
		Description: "通过系统已配置的通知通道（Telegram / 微信 PushPlus / 邮件）向管理员手机发送一条自定义消息或巡检简报。",
		Scope:       ScopeOperate,
		Risk:        RiskWrite,
		InputSchema: map[string]any{
			"type":     "object",
			"required": []string{"title", "body"},
			"properties": map[string]any{
				"title": map[string]any{"type": "string", "description": "通知标题"},
				"body":  map[string]any{"type": "string", "description": "通知正文内容"},
			},
		},
		Handler: func(ctx context.Context, call *CallContext) (*ActionResult, error) {
			var in struct {
				Title string `json:"title"`
				Body  string `json:"body"`
			}
			if err := call.DecodeArgs(&in); err != nil {
				return nil, err
			}
			if strings.TrimSpace(in.Title) == "" || strings.TrimSpace(in.Body) == "" {
				return nil, errInvalidArgs("title 与 body 均不能为空", "请提供通知标题与正文")
			}
			if call.DryRun {
				return &ActionResult{OK: true, DryRun: true, Summary: fmt.Sprintf("[预演] 将推送通知：%s", in.Title)}, nil
			}
			app.NotifySync(notification.Message{Title: in.Title, Body: in.Body})
			return &ActionResult{OK: true, Summary: fmt.Sprintf("已向已配置的通知通道推送消息：%s", in.Title)}, nil
		},
	})

	// 域 9：全局系统配置（config_get_global / config_patch_global）
	e.register(ActionSpec{
		Name:        "config_get_global",
		Domain:      "config",
		Title:       "查看全局系统配置（脱敏）",
		Description: "查看 config.json 主区块参数（扫描间隔、并发、全天/日夜限速、重试、监控目录、OpenList 地址与挂载路径、上传开关、TS转MP4、加密开关、外置引擎路径、通知配置状态等）。所有密码、授权码、Token 均物理脱敏不暴露明文。",
		Scope:       ScopeRead,
		Risk:        RiskRead,
		Handler: func(ctx context.Context, call *CallContext) (*ActionResult, error) {
			c := e.store.Get()
			safe := map[string]any{
				"scan_interval":          c.ScanInterval,
				"workers":                c.Workers,
				"rate":                   c.Rate,
				"day_rate":               c.DayRate,
				"night_rate":             c.NightRate,
				"email_interval":         c.EmailInterval,
				"running":                c.Running,
				"auto_retry":             c.AutoRetry,
				"max_retry":              c.MaxRetry,
				"enable_logs":            c.EnableLogs,
				"log_level":              c.LogLevel,
				"dirs":                   c.Dirs,
				"remote_server":          c.RemoteServer,
				"remote_user":            c.RemoteUser,
				"remote_pass_set":        strings.TrimSpace(c.RemotePass) != "",
				"remote_base_path":       c.RemoteBaseDir(),
				"safe_base_dir":          c.SafeBaseDir(),
				"live_config_path":       c.LiveConfigPath,
				"recorder_container":     c.RecorderContainer,
				"recorder_config_path":   c.RecorderConfigPath,
				"mail_from":              c.MailFrom,
				"mail_to":                c.MailTo,
				"mail_smtp_host":         c.MailSMTPHost,
				"mail_smtp_port":         c.MailSMTPPort,
				"mail_auth_code_set":     strings.TrimSpace(c.MailAuthCode) != "",
				"enable_encryption":      c.EnableEncryption,
				"enable_upload":          c.EnableUpload,
				"convert_mp4":            c.ConvertMP4,
				"wechat_token_set":       strings.TrimSpace(c.WechatToken) != "",
				"telegram_token_set":     strings.TrimSpace(c.TelegramToken) != "",
				"telegram_chat_id":       c.TelegramChatID,
				"data_dir":               c.DataDirPath(),
				"ai_mcp_enable":          c.AI.MCPEnabled(),
				"ai_rest_enable":         c.AI.RESTEnabled(),
				"ai_enable_bpublish":     c.AI.EnableBPublish,
				"ai_confirm_ttl_seconds": c.AI.ConfirmTTLSeconds,
			}
			return &ActionResult{OK: true, Summary: "已获取脱敏后的全局系统配置", Data: safe}, nil
		},
	})

	e.register(ActionSpec{
		Name:        "config_patch_global",
		Domain:      "config",
		Title:       "增量修改全局系统配置",
		Description: "按 Patch 语义局部修改全局配置（未传入的字段严格保留原值，绝不会清空监控目录、内置设置、B站凭据或 AI 密钥）。支持修改限速、并发、扫描间隔、上传开关、TS转MP4、重试策略、监控目录、OpenList 路径、通知设置等。",
		Scope:       ScopeOperate,
		Risk:        RiskWrite,
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"scan_interval":        map[string]any{"type": "integer", "description": "目录扫描间隔（分钟，>=1）"},
				"workers":              map[string]any{"type": "integer", "description": "上传并发数（>=1）"},
				"rate":                 map[string]any{"type": "integer", "description": "手动固定限速 MB/s（0=按日夜分时段）"},
				"day_rate":             map[string]any{"type": "integer", "description": "白天限速 MB/s"},
				"night_rate":           map[string]any{"type": "integer", "description": "夜间限速 MB/s"},
				"email_interval":       map[string]any{"type": "integer", "description": "邮件汇总报告间隔（分钟）"},
				"auto_retry":           map[string]any{"type": "boolean", "description": "失败自动重试开关"},
				"max_retry":            map[string]any{"type": "integer", "description": "最大重试次数"},
				"enable_logs":          map[string]any{"type": "boolean", "description": "运行日志开关"},
				"log_level":            map[string]any{"type": "string", "description": "日志级别"},
				"dirs":                 map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "监控扫描目录列表"},
				"remote_server":        map[string]any{"type": "string", "description": "OpenList 服务地址"},
				"remote_user":          map[string]any{"type": "string", "description": "OpenList 用户名"},
				"remote_pass":          map[string]any{"type": "string", "description": "OpenList 密码（只写不读）"},
				"remote_base_path":     map[string]any{"type": "string", "description": "OpenList 远端挂载根目录"},
				"live_config_path":     map[string]any{"type": "string", "description": "外置名单 URL_config.ini 路径"},
				"recorder_container":   map[string]any{"type": "string", "description": "外置录制 Docker 容器名"},
				"recorder_config_path": map[string]any{"type": "string", "description": "外置 config.ini 路径"},
				"enable_encryption":    map[string]any{"type": "boolean", "description": "控制台前端 RSA+AES 加密开关"},
				"enable_upload":        map[string]any{"type": "boolean", "description": "自动上传总开关"},
				"convert_mp4":          map[string]any{"type": "boolean", "description": "TS 自动转 MP4 开关"},
				"mail_from":            map[string]any{"type": "string"},
				"mail_to":              map[string]any{"type": "string"},
				"mail_smtp_host":       map[string]any{"type": "string"},
				"mail_smtp_port":       map[string]any{"type": "integer"},
				"mail_auth_code":       map[string]any{"type": "string", "description": "邮箱授权码（只写不读）"},
				"wechat_token":         map[string]any{"type": "string", "description": "PushPlus 微信推送 Token（只写不读）"},
				"telegram_token":       map[string]any{"type": "string", "description": "Telegram Bot Token（只写不读）"},
				"telegram_chat_id":     map[string]any{"type": "integer", "description": "Telegram 授权 ChatID"},
			},
		},
		Handler: func(ctx context.Context, call *CallContext) (*ActionResult, error) {
			var in struct {
				ScanInterval       *int      `json:"scan_interval"`
				Workers            *int      `json:"workers"`
				Rate               *int      `json:"rate"`
				DayRate            *int      `json:"day_rate"`
				NightRate          *int      `json:"night_rate"`
				EmailInterval      *int      `json:"email_interval"`
				AutoRetry          *bool     `json:"auto_retry"`
				MaxRetry           *int      `json:"max_retry"`
				EnableLogs         *bool     `json:"enable_logs"`
				LogLevel           *string   `json:"log_level"`
				Dirs               *[]string `json:"dirs"`
				RemoteServer       *string   `json:"remote_server"`
				RemoteUser         *string   `json:"remote_user"`
				RemotePass         *string   `json:"remote_pass"`
				RemoteBasePath     *string   `json:"remote_base_path"`
				LiveConfigPath     *string   `json:"live_config_path"`
				RecorderContainer  *string   `json:"recorder_container"`
				RecorderConfigPath *string   `json:"recorder_config_path"`
				EnableEncryption   *bool     `json:"enable_encryption"`
				EnableUpload       *bool     `json:"enable_upload"`
				ConvertMP4         *bool     `json:"convert_mp4"`
				MailFrom           *string   `json:"mail_from"`
				MailTo             *string   `json:"mail_to"`
				MailSMTPHost       *string   `json:"mail_smtp_host"`
				MailSMTPPort       *int      `json:"mail_smtp_port"`
				MailAuthCode       *string   `json:"mail_auth_code"`
				WechatToken        *string   `json:"wechat_token"`
				TelegramToken      *string   `json:"telegram_token"`
				TelegramChatID     *int64    `json:"telegram_chat_id"`
			}
			if err := call.DecodeArgs(&in); err != nil {
				return nil, err
			}
			if in.Workers != nil && *in.Workers < 1 {
				return nil, errInvalidArgs("workers 必须 >= 1", "请传入正整数并发数")
			}
			if in.ScanInterval != nil && *in.ScanInterval < 1 {
				return nil, errInvalidArgs("scan_interval 必须 >= 1", "请传入正整数分钟")
			}

			changes := make([]string, 0)
			applyFn := func(c *config.Config) {
				if in.ScanInterval != nil {
					c.ScanInterval = *in.ScanInterval
					changes = append(changes, fmt.Sprintf("scan_interval=%d", *in.ScanInterval))
				}
				if in.Workers != nil {
					c.Workers = *in.Workers
					changes = append(changes, fmt.Sprintf("workers=%d", *in.Workers))
				}
				if in.Rate != nil {
					c.Rate = *in.Rate
					changes = append(changes, fmt.Sprintf("rate=%d", *in.Rate))
				}
				if in.DayRate != nil {
					c.DayRate = *in.DayRate
					changes = append(changes, fmt.Sprintf("day_rate=%d", *in.DayRate))
				}
				if in.NightRate != nil {
					c.NightRate = *in.NightRate
					changes = append(changes, fmt.Sprintf("night_rate=%d", *in.NightRate))
				}
				if in.EmailInterval != nil {
					c.EmailInterval = *in.EmailInterval
					changes = append(changes, fmt.Sprintf("email_interval=%d", *in.EmailInterval))
				}
				if in.AutoRetry != nil {
					c.AutoRetry = *in.AutoRetry
					changes = append(changes, fmt.Sprintf("auto_retry=%v", *in.AutoRetry))
				}
				if in.MaxRetry != nil {
					c.MaxRetry = *in.MaxRetry
					changes = append(changes, fmt.Sprintf("max_retry=%d", *in.MaxRetry))
				}
				if in.EnableLogs != nil {
					c.EnableLogs = *in.EnableLogs
					changes = append(changes, fmt.Sprintf("enable_logs=%v", *in.EnableLogs))
				}
				if in.LogLevel != nil {
					c.LogLevel = *in.LogLevel
					changes = append(changes, "log_level="+*in.LogLevel)
				}
				if in.Dirs != nil {
					c.Dirs = *in.Dirs
					changes = append(changes, fmt.Sprintf("dirs(%d个)", len(*in.Dirs)))
				}
				if in.RemoteServer != nil {
					c.RemoteServer = strings.TrimSpace(*in.RemoteServer)
					changes = append(changes, "remote_server="+c.RemoteServer)
				}
				if in.RemoteUser != nil {
					c.RemoteUser = *in.RemoteUser
					changes = append(changes, "remote_user="+*in.RemoteUser)
				}
				if in.RemotePass != nil {
					c.RemotePass = *in.RemotePass
					changes = append(changes, "remote_pass=***")
				}
				if in.RemoteBasePath != nil {
					c.RemoteBasePath = config.NormalizeRemoteBasePath(*in.RemoteBasePath)
					changes = append(changes, "remote_base_path="+c.RemoteBasePath)
				}
				if in.LiveConfigPath != nil {
					c.LiveConfigPath = *in.LiveConfigPath
					changes = append(changes, "live_config_path")
				}
				if in.RecorderContainer != nil {
					c.RecorderContainer = *in.RecorderContainer
					changes = append(changes, "recorder_container="+*in.RecorderContainer)
				}
				if in.RecorderConfigPath != nil {
					c.RecorderConfigPath = *in.RecorderConfigPath
					changes = append(changes, "recorder_config_path")
				}
				if in.EnableEncryption != nil {
					c.EnableEncryption = *in.EnableEncryption
					changes = append(changes, fmt.Sprintf("enable_encryption=%v", *in.EnableEncryption))
				}
				if in.EnableUpload != nil {
					c.EnableUpload = *in.EnableUpload
					changes = append(changes, fmt.Sprintf("enable_upload=%v", *in.EnableUpload))
				}
				if in.ConvertMP4 != nil {
					c.ConvertMP4 = *in.ConvertMP4
					changes = append(changes, fmt.Sprintf("convert_mp4=%v", *in.ConvertMP4))
				}
				if in.MailFrom != nil {
					c.MailFrom = *in.MailFrom
					changes = append(changes, "mail_from")
				}
				if in.MailTo != nil {
					c.MailTo = *in.MailTo
					changes = append(changes, "mail_to")
				}
				if in.MailSMTPHost != nil {
					c.MailSMTPHost = *in.MailSMTPHost
					changes = append(changes, "mail_smtp_host")
				}
				if in.MailSMTPPort != nil {
					c.MailSMTPPort = *in.MailSMTPPort
					changes = append(changes, fmt.Sprintf("mail_smtp_port=%d", *in.MailSMTPPort))
				}
				if in.MailAuthCode != nil {
					c.MailAuthCode = *in.MailAuthCode
					changes = append(changes, "mail_auth_code=***")
				}
				if in.WechatToken != nil {
					c.WechatToken = *in.WechatToken
					changes = append(changes, "wechat_token=***")
				}
				if in.TelegramToken != nil {
					c.TelegramToken = *in.TelegramToken
					changes = append(changes, "telegram_token=***")
				}
				if in.TelegramChatID != nil {
					c.TelegramChatID = *in.TelegramChatID
					changes = append(changes, fmt.Sprintf("telegram_chat_id=%d", *in.TelegramChatID))
				}
			}

			probe := e.store.Get()
			original := probe
			applyFn(&probe)
			touchesRemote := in.RemoteServer != nil || in.RemoteUser != nil || in.RemotePass != nil
			if touchesRemote {
				if err := remote.ValidateCredentialChange(original.RemoteServer, original.RemoteUser, original.RemotePass, probe.RemoteServer, probe.RemoteUser, probe.RemotePass); err != nil {
					return nil, errInvalidArgs(err.Error(), "")
				}
				changed := !remote.SameService(original.RemoteServer, probe.RemoteServer)
				if changed || call.ConfirmToken != "" {
					if !call.Caller.Scope.Allows(ScopeAdmin) {
						return nil, &ActionError{HTTPStatus: 403, Code: "FORBIDDEN_SCOPE", Message: "更换 OpenList 地址需要 admin 权限"}
					}
					if blocked, ok := call.CheckDestructiveConfirm("更换 OpenList 服务并更新配置", map[string]any{"changes": changes, "previous_server": original.RemoteServer}); !ok {
						return blocked, nil
					}
				}
			}
			if len(changes) == 0 {
				return nil, errInvalidArgs("未提供任何需要修改的配置字段", "请至少传入一个可修改字段，如 day_rate / workers / enable_upload")
			}
			if call.DryRun {
				return &ActionResult{
					OK:      true,
					DryRun:  true,
					Summary: "[预演] 将增量修改全局配置：" + strings.Join(changes, ", "),
					Data:    map[string]any{"changes": changes},
				}, nil
			}

			if err := call.SaveUndoConfig("全局配置修改：" + strings.Join(changes, ", ")); err != nil {
				return nil, err
			}
			prev := e.store.Get()
			changes = changes[:0]
			if err := e.store.UpdateAndSaveChecked(func(next *config.Config) error {
				if touchesRemote && (next.RemoteServer != original.RemoteServer || next.RemoteUser != original.RemoteUser || next.RemotePass != original.RemotePass) {
					return errConflict("远端配置已变化，请重新核对后提交", "")
				}
				applyFn(next)
				return nil
			}); err != nil {
				if ae, ok := err.(*ActionError); ok {
					return nil, ae
				}
				return nil, errInternal("保存全局配置失败: " + err.Error())
			}
			saved := e.store.Get()
			if app.RemoteCli != nil && (prev.RemoteServer != saved.RemoteServer || prev.RemoteUser != saved.RemoteUser || prev.RemotePass != saved.RemotePass) {
				app.RemoteCli.SetCredentials(saved.RemoteServer, saved.RemoteUser, saved.RemotePass)
			}
			app.TriggerScan("ai-config-patch")
			app.TriggerReportReset()

			return &ActionResult{
				OK:      true,
				Summary: "已增量更新全局配置：" + strings.Join(changes, ", "),
				Data:    map[string]any{"changes": changes},
			}, nil
		},
	})
}
