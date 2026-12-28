package recorder

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"

	"upload/internal/config"
)

var builtinSettingsMu sync.Mutex

// 更新配置和 Cookie 共用一条提交流程，写盘失败时保留引擎原快照。
func saveBuiltinSettings(change func(*BuiltinConfig)) error {
	builtinSettingsMu.Lock()
	defer builtinSettingsMu.Unlock()
	if cfgStore == nil {
		// 独立运行且没有注入配置仓库时沿用纯内存模式。
		UpdateConfig(change)
		return nil
	}
	if err := cfgStore.UpdateAndSave(func(c *config.Config) { change(&c.Builtin) }); err != nil {
		return err
	}
	next := cfgStore.Get().Builtin
	SetConfig(&next)
	return nil
}

func apiRecorderConfig(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		var c BuiltinConfig
		if err := hookParseEncrypted(r, &c); err != nil {
			hookJSONErr(w, r, http.StatusBadRequest, "商业安全网关拦截: 非法配置实体或解密异常")
			return
		}

		if c.HighlightMergeGap < 0 {
			hookJSONErr(w, r, http.StatusBadRequest, "高光合并间隔不能为负数")
			return
		}
		// 海外代理地址校验：空表示清空（回退环境变量），非空必须为合法 http/https/socks5 URL
		proxyVal := strings.TrimSpace(c.OverseasProxy)
		if proxyVal != "" {
			pu, perr := url.Parse(proxyVal)
			if perr != nil || pu.Host == "" || (pu.Scheme != "http" && pu.Scheme != "https" && pu.Scheme != "socks5" && pu.Scheme != "socks5h") {
				hookJSONErr(w, r, http.StatusBadRequest, "海外代理地址格式非法，请使用 http:// 或 socks5://host:port")
				return
			}
		}
		// 视频水印决定 ffmpeg 是否重编码，只在进程启动时生效
		var wmEnableChanged bool

		// 复制-修改-原子发布：避免与监控协程的并发读产生数据竞争
		err := saveBuiltinSettings(func(b *BuiltinConfig) {
			wmEnableChanged = b.VideoWatermarkEnable != c.VideoWatermarkEnable
			if c.Quality != "" {
				b.Quality = c.Quality
			}
			b.SegmentTime = c.SegmentTime
			if c.SavePath != "" {
				b.SavePath = c.SavePath
			}
			if c.ScreenshotInterval > 0 {
				b.ScreenshotInterval = c.ScreenshotInterval
			}
			b.WatermarkEnable = c.WatermarkEnable
			b.VideoWatermarkEnable = c.VideoWatermarkEnable
			b.WatermarkText = c.WatermarkText
			b.WatermarkFormat = c.WatermarkFormat
			b.WatermarkPosition = c.WatermarkPosition
			if c.WatermarkFontSize > 0 {
				b.WatermarkFontSize = c.WatermarkFontSize
			}
			if c.WatermarkFontColor != "" {
				b.WatermarkFontColor = c.WatermarkFontColor
			}
			// 高光切片参数全部是离线后处理用的，不影响录制会话，直接赋值即可。
			// 权重用「两者同时为 0 视为未提交」判定，这样 0 仍可作为合法值提交
			//（只保留单因子）；其余数值项的 0 都不是合法取值，用 > 0 判定。
			b.HighlightEnable = c.HighlightEnable
			if c.HighlightMotionW > 0 || c.HighlightAudioW > 0 {
				b.HighlightMotionW = c.HighlightMotionW
				b.HighlightAudioW = c.HighlightAudioW
			}
			if c.HighlightThreshold > 0 {
				b.HighlightThreshold = c.HighlightThreshold
			}
			if c.HighlightMinDur > 0 {
				b.HighlightMinDur = c.HighlightMinDur
			}
			if c.HighlightMaxDur > 0 {
				b.HighlightMaxDur = c.HighlightMaxDur
			}
			if c.HighlightPerClip > 0 {
				b.HighlightPerClip = c.HighlightPerClip
			}
			if c.HighlightMergeGapSet {
				b.HighlightMergeGap = c.HighlightMergeGap
				b.HighlightMergeGapSet = true
			}
			if c.HighlightSmoothWindow > 0 {
				b.HighlightSmoothWindow = c.HighlightSmoothWindow
			}
			// ExitRatio 的 0 是合法值（关闭迟滞），不能用 >0 当「未提交」，
			// 否则 API 一旦打开就关不掉（审查 critical）。非法值夹到 0。
			b.HighlightExitRatio = c.HighlightExitRatio
			if b.HighlightExitRatio < 0 || b.HighlightExitRatio >= 1 {
				b.HighlightExitRatio = 0
			}
			b.HighlightMinAC1 = c.HighlightMinAC1
			if b.HighlightMinAC1 < 0 || b.HighlightMinAC1 >= 1 {
				b.HighlightMinAC1 = 0
			}
			// 分析并行路数：0 = 未提交保留现值；越界值由 ApplyDefaults 钳制（1-4）。
			if c.HighlightAnalyzeWorkers > 0 {
				b.HighlightAnalyzeWorkers = c.HighlightAnalyzeWorkers
			}
			// 认领保留时长（分钟）：指针字段，nil = 未提交保留现值；
			// 非法值（≤0 / 越界）由 ClaimTTLMinutes 读取时钳制，不在这里改写。
			if c.HighlightClaimTTLMin != nil && *c.HighlightClaimTTLMin > 0 {
				b.HighlightClaimTTLMin = c.HighlightClaimTTLMin
			}
			b.HighlightOnlyUpload = c.HighlightOnlyUpload
			// 存储溢出护栏：备选目录整体替换（nil=未提交保留现值，空数组=清空即关闭）；
			// 阈值直接赋值，缺省与归一化交给 ApplyDefaults。
			if c.SavePathFallbacks != nil {
				b.SavePathFallbacks = c.SavePathFallbacks
			}
			b.MinFreeGB = c.MinFreeGB
			b.OverseasProxy = proxyVal
			b.TitleBlockKeywords = strings.TrimSpace(c.TitleBlockKeywords)
			b.DanmakuEnable = c.DanmakuEnable
			b.DanmakuUpload = c.DanmakuUpload
			b.HighlightDanmakuW = c.HighlightDanmakuW
			if b.HighlightDanmakuW < 0 {
				b.HighlightDanmakuW = 0
			}
			// 花屏检测：开关直接赋值；动作只在提交了非空值时才覆盖
			//（空串 = 未提交保留现值，非法值由 ApplyDefaults 回落 log）；
			// 数值项 0 都不是合法取值，用 > 0 判定。
			// 这些项在检测 ticker 里每次触发都重读配置，属热生效，无需重开会话。
			b.FlawDetectEnable = c.FlawDetectEnable
			if c.FlawDetectAction != "" {
				b.FlawDetectAction = c.FlawDetectAction
			}
			if c.FlawDetectInterval > 0 {
				b.FlawDetectInterval = c.FlawDetectInterval
			}
			if c.FlawDetectRatio > 0 {
				b.FlawDetectRatio = c.FlawDetectRatio
			}
			if c.FlawMaxRestarts > 0 {
				b.FlawMaxRestarts = c.FlawMaxRestarts
			}
		})

		if err != nil {
			log.Printf("[BUILTIN] ⚠️ 内置配置落盘失败: %v", err)
			hookJSONErr(w, r, http.StatusInternalServerError, "保存内置引擎配置失败")
			return
		}

		// 开关变化时取消正在录的会话，监控循环按新配置重开（无需 systemctl restart）。
		if wmEnableChanged {
			log.Printf("[BUILTIN] 🎬 视频水印开关已切换为 %v，正在按新配置重开录制会话…", c.VideoWatermarkEnable)
			RestartActiveRecordings()
		}

		hookJSONOK(w, r, nil)
		return
	}
	// 设置面板不下发 Cookie，避免鉴权串外泄
	resp := *Config()
	resp.Cookies = BuiltinCookieConfig{}
	hookJSONOK(w, r, resp)
}

// apiRecorderCookies 处理内置引擎应对各大平台反制而提供的 Cookie 更新，已强制兼容加密格式接收
func apiRecorderCookies(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		var c BuiltinCookieConfig
		if err := hookParseEncrypted(r, &c); err != nil {
			hookJSONErr(w, r, http.StatusBadRequest, "商业安全网关拦截: 非法 Cookie 实体或解密异常")
			return
		}

		builtinCookieMutex.Lock()
		var prevCk BuiltinCookieConfig
		if builtinCookies != nil {
			prevCk = *builtinCookies
		}
		if err := saveBuiltinSettings(func(b *BuiltinConfig) { b.Cookies = c }); err != nil {
			builtinCookieMutex.Unlock()
			log.Printf("[BUILTIN] ⚠️ Cookie 落盘失败: %v", err)
			hookJSONErr(w, r, http.StatusInternalServerError, "保存内置引擎 Cookie 失败")
			return
		}
		builtinCookies = &c
		builtinCookieMutex.Unlock()
		onCookiesUpdated(prevCk, c)
		hookJSONOK(w, r, nil)
		return
	}
	builtinCookieMutex.RLock()
	ck := BuiltinCookieConfig{}
	if builtinCookies != nil {
		ck = *builtinCookies
	}
	builtinCookieMutex.RUnlock()
	hookJSONOK(w, r, ck)
}

// apiRecorderAdd 提供将前端通过面板添加的单条或批量直播间转录成录制指令池内的待处理任务功能
func apiRecorderAdd(w http.ResponseWriter, r *http.Request) {
	var d struct {
		Platform string `json:"platform"`
		URL      string `json:"url"`
	}

	if err := hookParseEncrypted(r, &d); err != nil {
		hookJSONErr(w, r, http.StatusBadRequest, "商业安全网关拦截: 非法添加实体或解密异常")
		return
	}

	lines := strings.Split(d.URL, "\n")
	addedCount := 0
	duplicateCount := 0
	knownPlatform := d.Platform != ""

	for _, line := range lines {
		line = strings.TrimSpace(line)

		if line == "" || strings.HasPrefix(line, "//") {
			continue
		}

		var customNameFromSuffix string
		if idx := strings.LastIndex(line, ",主播:"); idx != -1 {
			customNameFromSuffix = strings.TrimSpace(line[idx+len(",主播:"):])
			line = line[:idx]
		} else if idx := strings.LastIndex(line, ", 主播:"); idx != -1 {
			customNameFromSuffix = strings.TrimSpace(line[idx+len(", 主播:"):])
			line = line[:idx]
		}

		if customNameFromSuffix == "" {
			nameRe := regexp.MustCompile(`【([^】]+)】`)
			if m := nameRe.FindStringSubmatch(line); len(m) > 1 {
				customNameFromSuffix = m[1]
			}
		}

		line, err := recorderAddURL(line)
		if err != nil {
			hookJSONErr(w, r, http.StatusBadRequest, err.Error())
			return
		}

		shortURLRe := regexp.MustCompile(`https?://v\.douyin\.com/[a-zA-Z0-9\-_]+/?`)
		if shortURLRe.MatchString(line) {
			log.Printf("[BUILTIN] 检测到抖音短链接，正在解析: %s", line)
			realURL, err := ExtractBuiltinDouyinLiveURL(line)
			if err == nil && realURL != "" {
				log.Printf("[BUILTIN] ✅ 最终解析成功: %s", realURL)
				line = realURL
			} else {
				log.Printf("[BUILTIN] ❌ 短链接解析失败: %v", err)
			}
		}

		b23URLRe := regexp.MustCompile(`https?://b23\.tv/[a-zA-Z0-9\-_/]+`)
		if b23URLRe.MatchString(line) {
			log.Printf("[BUILTIN] 检测到B站短链接，正在解析: %s", line)
			realURL, err := ExtractBuiltinBilibiliShortURL(line)
			if err == nil && realURL != "" {
				log.Printf("[BUILTIN] ✅ 最终解析成功: %s", realURL)
				line = realURL
			} else {
				// B站短链解不出房间号即无法监控（视频/主页链接不存在“开播后再换算”），
				// 明确拒绝入库，避免存下永远探测不到的垃圾任务
				log.Printf("[BUILTIN] ❌ B站短链接解析失败: %v", err)
				hookJSONErr(w, r, http.StatusBadRequest, fmt.Sprintf("B站短链接解析失败: %v", err))
				return
			}
		}

		if idx := strings.Index(line, "?"); idx != -1 {
			line = line[:idx]
		}
		line = strings.TrimSuffix(line, "/")

		// 抖音房间号归一：解析引擎产出的 room_id / 各链接形态统一换算成标准 web_rid 再入库，
		// 名单里落干净的 live.douyin.com/<web_rid> 行，探测层不再需要反复兜底换算
		if strings.Contains(line, "douyin") {
			if webRid := resolveDouyinWebRid(line); webRid != line && isAllDigits(webRid) {
				log.Printf("[BUILTIN] 📥 添加归一: %s → https://live.douyin.com/%s", line, webRid)
				line = "https://live.douyin.com/" + webRid
			}
		}

		fullLineToSave := line
		if customNameFromSuffix != "" {
			fullLineToSave = line + ",主播:" + customNameFromSuffix
		}

		isP, platformName, roomID, customName, _, addFlags := parseBuiltinLine(fullLineToSave)
		knownPlatform = knownPlatform || platformName != ""
		if roomID == "" {
			continue
		}
		if platformName == "" {
			platformName = d.Platform
		}
		key := platformName + "_" + roomID

		if _, exists := builtinActiveTasks.Load(key); exists {
			duplicateCount++
			continue
		}

		p := NewBuiltinPlatform(platformName)
		if p == nil {
			continue
		}

		if err := syncBuiltinAnchorToTxt("add", platformName, roomID, fullLineToSave); err != nil {
			hookJSONErr(w, r, http.StatusInternalServerError, "保存监控名单失败")
			return
		}
		setBuiltinTaskFlags(platformName, roomID, addFlags)
		if customName != "" {
			builtinCustomNames.Store(key, customName)
		}

		displayName := customName
		if displayName == "" {
			displayName = roomID
		}
		if isP {
			builtinTaskStates.Store(key, "paused")
			updateBuiltinStatus(platformName, roomID, displayName, "", Config().Quality, "已暂停")
		} else {
			updateBuiltinStatus(platformName, roomID, displayName, "", Config().Quality, "初始化中")
			wrapperStartMonitorIfNotRunning(p, roomID)
		}
		addedCount++
	}

	triggerBuiltinBroadcast()

	// 明确指定或识别到平台时，不能将无效直播间报成成功。
	// 未指定且无法识别平台的输入沿用 CLI 的零新增回执。
	if addedCount == 0 && (knownPlatform || duplicateCount > 0) {
		message := "未识别到可添加的直播间，请检查地址或房间号"
		if duplicateCount > 0 {
			message = "该主播/直播间已存在于列表中，请勿重复添加！"
		}
		hookJSONErr(w, r, http.StatusBadRequest, message)
		return
	}

	hookJSONOK(w, r, map[string]int{"added": addedCount})
}

// apiRecorderControl 为列表里的单条项目指派状态机动作（恢复监控、挂起监控、完全剔除、设置录屏/截屏开关等）
func apiRecorderControl(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Action        string  `json:"action"`
		Platform      string  `json:"platform"`
		RoomID        string  `json:"room_id"`
		Record        *bool   `json:"record"`
		Screenshot    *bool   `json:"screenshot"`
		ShotInterval  *int    `json:"shot_interval"`
		Watermark     *int    `json:"watermark"`      // 0=跟随全局 1=强制开 2=强制关
		Quality       *string `json:"quality"`        // ""=跟随全局 uhd/hd/sd
		MaxDuration   *int    `json:"max_duration"`   // 单场最长录制时长（分钟），0=不限制
		SegmentTime   *int    `json:"segment_time"`   // 单主播切片时长（分钟），0=跟随全局
		Window        *string `json:"window"`         // 录制时段 "HH:MM-HH:MM"，""=全天
		Highlight     *int    `json:"highlight"`      // 0=跟随全局 1=强制开 2=强制关（离线后处理）
		HighlightOnly *int    `json:"highlight_only"` // 0=跟随全局 1=只传高光 2=原片与高光都传
		TitleBlock    *string `json:"title_block"`    // 单主播标题过滤词（逗号/竖线/换行分隔），""=清空
		Danmaku       *int    `json:"danmaku"`        // 0=跟随全局 1=强制开 2=强制关
	}

	if err := hookParseEncrypted(r, &req); err != nil {
		hookJSONErr(w, r, http.StatusBadRequest, "商业安全网关拦截: 非法操作实体或解密异常")
		return
	}

	key := req.Platform + "_" + req.RoomID
	switch req.Action {
	case "set_flags":
		prev := getBuiltinTaskFlags(req.Platform, req.RoomID)
		cur := prev
		if req.Record != nil {
			cur.Record = *req.Record
		}
		if req.Screenshot != nil {
			cur.Screenshot = *req.Screenshot
		}
		if req.ShotInterval != nil && *req.ShotInterval >= 0 {
			cur.ShotInterval = *req.ShotInterval
		}
		if req.Watermark != nil && *req.Watermark >= 0 && *req.Watermark <= 2 {
			cur.Watermark = *req.Watermark
		}
		if req.Quality != nil {
			v := strings.TrimSpace(*req.Quality)
			if v == "" || builtinQualityCodes[v] {
				cur.Quality = v
			}
		}
		if req.MaxDuration != nil && *req.MaxDuration >= 0 {
			cur.MaxDuration = *req.MaxDuration
		}
		if req.SegmentTime != nil && *req.SegmentTime >= 0 {
			cur.SegmentTime = *req.SegmentTime
		}
		if req.Window != nil {
			v := strings.TrimSpace(*req.Window)
			if v == "" {
				cur.Window = ""
			} else if _, _, ok := parseRecordWindow(v); ok {
				cur.Window = v
			}
		}
		if req.Highlight != nil && *req.Highlight >= 0 && *req.Highlight <= 2 {
			cur.Highlight = *req.Highlight
		}
		if req.HighlightOnly != nil && *req.HighlightOnly >= 0 && *req.HighlightOnly <= 2 {
			cur.HighlightOnly = *req.HighlightOnly
		}
		if req.TitleBlock != nil {
			cur.TitleBlock = normalizeTitleBlock(*req.TitleBlock)
		}
		if req.Danmaku != nil && *req.Danmaku >= 0 && *req.Danmaku <= 2 {
			cur.Danmaku = *req.Danmaku
		}
		// 录屏/截屏开关变化需要重开会话；截图间隔、截图水印、最长录制时长、标题过滤词与高光
		// 由抽帧循环/录制巡检/离线后处理热读取，无需断流；画质、切片时长、视频水印与弹幕开关
		// 在会话启动时生效，变更时按需无退避重开会话。
		modeChanged := cur.Record != prev.Record || cur.Screenshot != prev.Screenshot
		wmChanged := cur.Watermark != prev.Watermark
		qualityChanged := cur.Quality != prev.Quality
		segmentChanged := cur.SegmentTime != prev.SegmentTime
		danmakuChanged := cur.Danmaku != prev.Danmaku
		if err := persistBuiltinFlagsToTxt(req.Platform, req.RoomID, cur); err != nil {
			hookJSONErr(w, r, http.StatusInternalServerError, "保存监控名单失败")
			return
		}
		setBuiltinTaskFlags(req.Platform, req.RoomID, cur)
		if existing, ok := builtinStatusMap.Load(key); ok {
			task := *(existing.(*BuiltinTaskStatus))
			task.Record = cur.Record
			task.Screenshot = cur.Screenshot
			task.ShotInterval = cur.ShotInterval
			task.Watermark = cur.Watermark
			task.QualityOverride = cur.Quality
			task.MaxDuration = cur.MaxDuration
			task.SegmentTime = cur.SegmentTime
			task.Window = cur.Window
			task.Highlight = cur.Highlight
			task.HighlightOnly = cur.HighlightOnly
			task.TitleBlock = cur.TitleBlock
			task.Danmaku = cur.Danmaku
			builtinStatusMap.Store(key, &task)
		}
		if wmChanged {
			log.Printf("[BUILTIN] 🎬 主播 %s（%s）水印覆盖已切换为 %d，按需重开会话…", req.Platform, req.RoomID, cur.Watermark)
		}
		if qualityChanged {
			log.Printf("[BUILTIN] 🎚️ 主播 %s（%s）画质覆盖已切换为 %q，按需重开会话…", req.Platform, req.RoomID, cur.Quality)
		}
		if segmentChanged {
			if cur.SegmentTime > 0 {
				log.Printf("[BUILTIN] ✂️ 主播 %s（%s）切片时长已覆盖为 %d 分钟，按需重开会话…", req.Platform, req.RoomID, cur.SegmentTime)
			} else {
				log.Printf("[BUILTIN] ✂️ 主播 %s（%s）切片时长已恢复跟随全局，按需重开会话…", req.Platform, req.RoomID)
			}
		}
		if cur.MaxDuration != prev.MaxDuration {
			log.Printf("[BUILTIN] ⏱️ 主播 %s（%s）最长录制时长已切换为 %d 分钟（热生效，无需重开）", req.Platform, req.RoomID, cur.MaxDuration)
		}
		if cur.Window != prev.Window {
			log.Printf("[BUILTIN] ⏰ 主播 %s（%s）录制时段已切换为 %q（热生效，无需重开）", req.Platform, req.RoomID, cur.Window)
		}
		if cur.Highlight != prev.Highlight {
			log.Printf("[BUILTIN] ✨ 主播 %s（%s）高光切片已切换为 %d（离线后处理，热生效）", req.Platform, req.RoomID, cur.Highlight)
		}
		if cur.HighlightOnly != prev.HighlightOnly {
			log.Printf("[BUILTIN] 📤 主播 %s（%s）只传高光已切换为 %d（上传策略，热生效）", req.Platform, req.RoomID, cur.HighlightOnly)
		}
		// 录屏/截屏/画质/水印/切片实际变化 → 直接取消；纯水印或画质变化 → 先打配置重载标记
		//（让监控循环知道这是配置重开、不是断流，避免误报下播）
		if modeChanged || wmChanged || qualityChanged || segmentChanged || danmakuChanged {
			if !modeChanged {
				markConfigRestart(key)
			}
			if cancel, ok := builtinCancels.Load(key); ok {
				if state, _ := builtinTaskStates.Load(key); state == "running" {
					cancel.(context.CancelFunc)()
				}
			}
		}
	case "pause":
		if err := syncBuiltinAnchorToTxt("pause", req.Platform, req.RoomID, ""); err != nil {
			hookJSONErr(w, r, http.StatusInternalServerError, "保存监控名单失败")
			return
		}
		builtinTaskStates.Store(key, "paused")
		if cancel, ok := builtinCancels.Load(key); ok {
			cancel.(context.CancelFunc)()
		}
		if existing, ok := builtinStatusMap.Load(key); ok {
			// ✨ 优化：值拷贝避免读写竞争引发脏数据导致前台乱跳
			task := *(existing.(*BuiltinTaskStatus))
			task.IsPaused = true
			task.Status = "已暂停"
			builtinStatusMap.Store(key, &task)
		}
	case "resume":
		if err := syncBuiltinAnchorToTxt("resume", req.Platform, req.RoomID, ""); err != nil {
			hookJSONErr(w, r, http.StatusInternalServerError, "保存监控名单失败")
			return
		}
		builtinTaskStates.Store(key, "running")
		if existing, ok := builtinStatusMap.Load(key); ok {
			// ✨ 优化：值拷贝避免并发竞争
			task := *(existing.(*BuiltinTaskStatus))
			task.IsPaused = false
			task.Status = resumeStatusAfterUnpause(task.Status)
			builtinStatusMap.Store(key, &task)
		}
		if p := NewBuiltinPlatform(req.Platform); p != nil {
			wrapperStartMonitorIfNotRunning(p, req.RoomID)
		}
	case "probe_now":
		// 立即探测：打断休眠等待立即触发下一轮 GetStreamURL；录制中不打断，避免误停流。
		if state, _ := builtinTaskStates.Load(key); state == "paused" {
			hookJSONErr(w, r, http.StatusBadRequest, "任务已暂停，请先恢复监控后再探测")
			return
		}
		if existing, ok := builtinStatusMap.Load(key); ok {
			if isBuiltinLiveStatus(existing.(*BuiltinTaskStatus).Status) {
				hookJSONOK(w, r, nil)
				return
			}
		}
		if cancel, ok := builtinCancels.Load(key); ok {
			log.Printf("[BUILTIN] 🔍 手动触发立即探测: %s %s", req.Platform, req.RoomID)
			cancel.(context.CancelFunc)()
		}
	case "cut_now":
		// 手动切段：录制中打配置重载标记并优雅收尾当前分片，立即无缝续录下一段（不报下播、无 30s 退避）。
		if state, _ := builtinTaskStates.Load(key); state != "running" {
			hookJSONErr(w, r, http.StatusBadRequest, "任务未在运行，无法切段")
			return
		}
		isLive := false
		if existing, ok := builtinStatusMap.Load(key); ok {
			isLive = isBuiltinLiveStatus(existing.(*BuiltinTaskStatus).Status)
		}
		if !isLive {
			hookJSONErr(w, r, http.StatusBadRequest, "当前未在录制，无法切段")
			return
		}
		markConfigRestart(key)
		if cancel, ok := builtinCancels.Load(key); ok {
			log.Printf("[BUILTIN] ✂️ 手动切段并无缝续录: %s %s", req.Platform, req.RoomID)
			cancel.(context.CancelFunc)()
		}
	case "delete":
		if err := syncBuiltinAnchorToTxt("delete", req.Platform, req.RoomID, ""); err != nil {
			hookJSONErr(w, r, http.StatusInternalServerError, "保存监控名单失败")
			return
		}
		builtinTaskStates.Store(key, "deleted")
		if cancel, ok := builtinCancels.Load(key); ok {
			cancel.(context.CancelFunc)()
		}
		builtinStatusMap.Delete(key)
		builtinActiveTasks.Delete(key)
		clearBuiltinDebounce(key)
		resetSessionRuntimeMetrics(key)
		clearLastError(key)
	}
	triggerBuiltinBroadcast()
	hookJSONOK(w, r, nil)
}

// apiRecorderControlAll 执行对当前用户记录中的全部任务群发起全局同步的批量管控状态更新
func apiRecorderControlAll(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		hookJSONErr(w, r, http.StatusMethodNotAllowed, "仅支持 POST")
		return
	}
	var req struct {
		Action string `json:"action"`
	}

	if err := hookParseEncrypted(r, &req); err != nil {
		hookJSONErr(w, r, http.StatusBadRequest, "商业安全网关拦截: 非法全局操作实体或解密异常")
		return
	}

	if req.Action != "pause_all" && req.Action != "resume_all" {
		hookJSONErr(w, r, http.StatusBadRequest, "无效全局操作，仅支持 pause_all 或 resume_all")
		return
	}
	// 先落盘再改变内存状态，读写失败时不能中断正在录制的任务。
	if err := saveAllPaused(req.Action == "pause_all"); err != nil {
		log.Printf("[BUILTIN] 更新监控名单失败: %v", err)
		hookJSONErr(w, r, http.StatusInternalServerError, "更新监控名单失败")
		return
	}

	builtinStatusMap.Range(func(key, value interface{}) bool {
		task := value.(*BuiltinTaskStatus)
		parts := strings.SplitN(key.(string), "_", 2)
		if len(parts) != 2 {
			return true
		}
		platform, roomID := parts[0], parts[1]

		if req.Action == "pause_all" {
			builtinTaskStates.Store(key, "paused")
			if cancel, ok := builtinCancels.Load(key); ok {
				cancel.(context.CancelFunc)()
			}
			// ✨ 优化：进行安全拷贝，防止遍历过程中的指针脏写
			taskVal := *(task)
			taskVal.IsPaused = true
			taskVal.Status = "已暂停"
			builtinStatusMap.Store(key, &taskVal)
		} else if req.Action == "resume_all" {
			builtinTaskStates.Store(key, "running")
			// ✨ 优化：安全值拷贝
			taskVal := *(task)
			taskVal.IsPaused = false
			taskVal.Status = resumeStatusAfterUnpause(taskVal.Status)
			builtinStatusMap.Store(key, &taskVal)
			if p := NewBuiltinPlatform(platform); p != nil {
				wrapperStartMonitorIfNotRunning(p, roomID)
			}
		}
		return true
	})

	triggerBuiltinBroadcast()
	hookJSONOK(w, r, nil)
}

// ErrAnchorSetChanged 表示名单和确认时的房间集合不一致，需刷新后重试。
var ErrAnchorSetChanged = errors.New("监控名单已变化，请重新确认")

func saveAllPaused(paused bool) error {
	return savePausedForTargets(paused, nil)
}

// expected 非空时只允许操作指定房间，写入前在同一把锁下核对磁盘名单。
// 老控制台不传 expected，保留手工编写名单的整表启停语义。
func savePausedForTargets(paused bool, expected map[string]bool) error {
	builtinAnchorLinesMutex.Lock()
	defer builtinAnchorLinesMutex.Unlock()
	content, err := os.ReadFile("builtin_urls.txt")
	if err != nil {
		return err
	}
	raw := strings.TrimPrefix(string(content), "\ufeff")
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	lines := strings.Split(raw, "\n")
	seen := 0
	for i, line := range lines {
		trimmed := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "\ufeff"))
		if trimmed == "" {
			continue
		}
		if expected != nil {
			_, platform, roomID, _, _, _ := parseBuiltinLine(trimmed)
			if platform == "" || roomID == "" {
				continue
			}
			key := platform + "_" + roomID
			first, ok := expected[key]
			if !ok {
				return ErrAnchorSetChanged
			}
			if first {
				expected[key] = false
				seen++
			}
		}
		if paused && !strings.HasPrefix(trimmed, "#") {
			lines[i] = "#" + trimmed
		} else if !paused && strings.HasPrefix(trimmed, "#") {
			lines[i] = strings.TrimSpace(strings.TrimPrefix(trimmed, "#"))
		} else {
			lines[i] = trimmed
		}
	}
	if expected != nil && seen != len(expected) {
		return ErrAnchorSetChanged
	}
	return writeBuiltinURLsFile([]byte(strings.Join(lines, "\n")))
}
