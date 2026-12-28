package recorder

import (
	"context"
	"fmt"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// AddAnchorLineResult 单行添加直播间的结构化结果。
type AddAnchorLineResult struct {
	Input      string `json:"input"`
	Platform   string `json:"platform,omitempty"`
	RoomID     string `json:"room_id,omitempty"`
	AnchorName string `json:"anchor_name,omitempty"`
	Status     string `json:"status"` // "added" | "duplicate" | "skipped" | "error"
	Message    string `json:"message,omitempty"`
}

// AddAnchorsSummary 批量添加结果汇总。
type AddAnchorsSummary struct {
	Added      int                   `json:"added"`
	Duplicates int                   `json:"duplicates"`
	Skipped    int                   `json:"skipped"`
	Errors     int                   `json:"errors"`
	Items      []AddAnchorLineResult `json:"items"`
}

// AnchorControlInput 单主播状态机及策略更新入参（指针字段 nil 表示保持原值）。
type AnchorControlInput struct {
	Action        string  `json:"action"` // pause | resume | probe_now | cut_now | delete | set_flags
	Platform      string  `json:"platform"`
	RoomID        string  `json:"room_id"`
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

// AnchorControlOutput 单主播操作回执。
type AnchorControlOutput struct {
	Platform         string `json:"platform"`
	RoomID           string `json:"room_id"`
	Action           string `json:"action"`
	RestartedSession bool   `json:"restarted_session,omitempty"`
	Message          string `json:"message"`
}

// AddLines 解析并批量添加直播间，返回逐条明细（供 AI 接口和外部编排复用）。
func AddLines(defaultPlatform string, lines []string) AddAnchorsSummary {
	summary := AddAnchorsSummary{Items: make([]AddAnchorLineResult, 0, len(lines))}
	nameRe := regexp.MustCompile(`【([^】]+)】`)
	shortURLRe := regexp.MustCompile(`https?://v\.douyin\.com/[a-zA-Z0-9\-_]+/?`)
	b23URLRe := regexp.MustCompile(`https?://b23\.tv/[a-zA-Z0-9\-_/]+`)

	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "//") {
			continue
		}
		res := AddAnchorLineResult{Input: line}

		var customNameFromSuffix string
		if idx := strings.LastIndex(line, ",主播:"); idx != -1 {
			customNameFromSuffix = strings.TrimSpace(line[idx+len(",主播:"):])
			line = line[:idx]
		} else if idx := strings.LastIndex(line, ", 主播:"); idx != -1 {
			customNameFromSuffix = strings.TrimSpace(line[idx+len(", 主播:"):])
			line = line[:idx]
		}

		if strings.ContainsAny(customNameFromSuffix, "\r\n") {
			res.Status = "error"
			res.Message = "备注名不能包含换行符"
			summary.Errors++
			summary.Items = append(summary.Items, res)
			continue
		}
		if customNameFromSuffix == "" {
			if m := nameRe.FindStringSubmatch(line); len(m) > 1 {
				customNameFromSuffix = m[1]
			}
		}

		isPausedPrefix := strings.HasPrefix(strings.TrimSpace(line), "#")
		line, err := recorderAddURL(line)
		if err != nil {
			res.Status = "error"
			res.Message = err.Error()
			summary.Errors++
			summary.Items = append(summary.Items, res)
			continue
		}

		if shortURLRe.MatchString(line) {
			if realURL, err := ExtractBuiltinDouyinLiveURL(line); err == nil && realURL != "" {
				line = realURL
			}
		}

		if b23URLRe.MatchString(line) {
			realURL, err := ExtractBuiltinBilibiliShortURL(line)
			if err != nil || realURL == "" {
				res.Status = "error"
				res.Message = fmt.Sprintf("B站短链接解析失败: %v", err)
				summary.Errors++
				summary.Items = append(summary.Items, res)
				continue
			}
			line = realURL
		}

		if idx := strings.Index(line, "?"); idx != -1 {
			line = line[:idx]
		}
		line = strings.TrimSuffix(line, "/")

		if strings.Contains(line, "douyin") {
			if webRid := resolveDouyinWebRid(line); webRid != line && isAllDigits(webRid) {
				line = "https://live.douyin.com/" + webRid
			}
		}

		fullLineToSave := line
		if isPausedPrefix && !strings.HasPrefix(fullLineToSave, "#") {
			fullLineToSave = "#" + fullLineToSave
		}
		if customNameFromSuffix != "" {
			fullLineToSave = fullLineToSave + ",主播:" + customNameFromSuffix
		}

		isP, platformName, roomID, customName, _, addFlags := parseBuiltinLine(fullLineToSave)
		if roomID == "" {
			res.Status = "skipped"
			res.Message = "无法解析出平台或房间号"
			summary.Skipped++
			summary.Items = append(summary.Items, res)
			continue
		}
		if platformName == "" {
			platformName = defaultPlatform
		}
		p := NewBuiltinPlatform(platformName)
		if p == nil {
			res.Status = "error"
			res.Message = fmt.Sprintf("不支持的平台: %q", platformName)
			summary.Errors++
			summary.Items = append(summary.Items, res)
			continue
		}

		key := platformName + "_" + roomID
		res.Platform = platformName
		res.RoomID = roomID
		res.AnchorName = customName

		if err := syncBuiltinAnchorToTxt("insert", platformName, roomID, fullLineToSave); err != nil {
			if err == errAnchorExists {
				res.Status = "duplicate"
				res.Message = "该直播间已存在，保留原状态和策略；如需恢复请显式执行 resume"
				summary.Duplicates++
			} else {
				res.Status = "error"
				res.Message = fmt.Sprintf("保存监控名单失败: %v", err)
				summary.Errors++
			}
			summary.Items = append(summary.Items, res)
			continue
		}

		setBuiltinTaskFlags(platformName, roomID, addFlags)
		if customName != "" {
			builtinCustomNames.Store(key, customName)
		}

		displayName := customName
		if displayName == "" {
			displayName = roomID
		}
		res.AnchorName = displayName

		if isP {
			builtinTaskStates.Store(key, "paused")
			updateBuiltinStatus(platformName, roomID, displayName, "", Config().Quality, "已暂停")
		} else {
			updateBuiltinStatus(platformName, roomID, displayName, "", Config().Quality, "初始化中")
			wrapperStartMonitorIfNotRunning(p, roomID)
		}

		res.Status = "added"
		res.Message = "已加入监控列表"
		summary.Added++
		summary.Items = append(summary.Items, res)
	}

	if summary.Added > 0 {
		triggerBuiltinBroadcast()
	}
	return summary
}

// ControlAnchor 对单个内置录制任务执行状态机或策略变更。
func ControlAnchor(req AnchorControlInput) (AnchorControlOutput, error) {
	out := AnchorControlOutput{
		Platform: req.Platform,
		RoomID:   req.RoomID,
		Action:   req.Action,
	}
	if req.Platform == "" || req.RoomID == "" {
		return out, fmt.Errorf("platform 与 room_id 均不能为空")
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
		if req.ShotInterval != nil {
			if *req.ShotInterval < 0 {
				return out, fmt.Errorf("shot_interval 不能为负数")
			}
			cur.ShotInterval = *req.ShotInterval
		}
		if req.Watermark != nil {
			if *req.Watermark < 0 || *req.Watermark > 2 {
				return out, fmt.Errorf("watermark 仅支持 0(跟随)/1(开)/2(关)")
			}
			cur.Watermark = *req.Watermark
		}
		if req.Quality != nil {
			v := strings.TrimSpace(*req.Quality)
			if v != "" && !builtinQualityCodes[v] {
				return out, fmt.Errorf("无效画质 %q（可用: uhd / hd / sd / 空串跟随全局）", v)
			}
			cur.Quality = v
		}
		if req.MaxDuration != nil {
			if *req.MaxDuration < 0 {
				return out, fmt.Errorf("max_duration 不能为负数")
			}
			cur.MaxDuration = *req.MaxDuration
		}
		if req.SegmentTime != nil {
			if *req.SegmentTime < 0 {
				return out, fmt.Errorf("segment_time 不能为负数")
			}
			cur.SegmentTime = *req.SegmentTime
		}
		if req.Window != nil {
			v := strings.TrimSpace(*req.Window)
			if v == "" {
				cur.Window = ""
			} else if _, _, ok := parseRecordWindow(v); !ok {
				return out, fmt.Errorf("录制时段格式非法 %q，应为 HH:MM-HH:MM 或空串", v)
			} else {
				cur.Window = v
			}
		}
		if req.Highlight != nil {
			if *req.Highlight < 0 || *req.Highlight > 2 {
				return out, fmt.Errorf("highlight 仅支持 0(跟随)/1(开)/2(关)")
			}
			cur.Highlight = *req.Highlight
		}
		if req.HighlightOnly != nil {
			if *req.HighlightOnly < 0 || *req.HighlightOnly > 2 {
				return out, fmt.Errorf("highlight_only 仅支持 0(跟随)/1(只传高光)/2(都传)")
			}
			cur.HighlightOnly = *req.HighlightOnly
		}
		if req.TitleBlock != nil {
			cur.TitleBlock = normalizeTitleBlock(*req.TitleBlock)
		}
		if req.Danmaku != nil {
			if *req.Danmaku < 0 || *req.Danmaku > 2 {
				return out, fmt.Errorf("danmaku 仅支持 0(跟随)/1(开)/2(关)")
			}
			cur.Danmaku = *req.Danmaku
		}

		modeChanged := cur.Record != prev.Record || cur.Screenshot != prev.Screenshot
		wmChanged := cur.Watermark != prev.Watermark
		qualityChanged := cur.Quality != prev.Quality
		segmentChanged := cur.SegmentTime != prev.SegmentTime
		danmakuChanged := cur.Danmaku != prev.Danmaku

		if err := persistBuiltinFlagsToTxt(req.Platform, req.RoomID, cur); err != nil {
			return out, fmt.Errorf("%w: %w", ErrAnchorPersistence, err)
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
		if modeChanged || wmChanged || qualityChanged || segmentChanged || danmakuChanged {
			if !modeChanged {
				markConfigRestart(key)
			}
			if cancel, ok := builtinCancels.Load(key); ok {
				if state, _ := builtinTaskStates.Load(key); state == "running" {
					cancel.(context.CancelFunc)()
					out.RestartedSession = true
				}
			}
		}
		out.Message = "单主播策略已更新"
		if out.RestartedSession {
			out.Message += "（已无缝重开活跃录制会话以生效）"
		}

	case "pause":
		if err := syncBuiltinAnchorToTxt("pause", req.Platform, req.RoomID, ""); err != nil {
			return out, fmt.Errorf("%w: %w", ErrAnchorPersistence, err)
		}
		builtinTaskStates.Store(key, "paused")
		if cancel, ok := builtinCancels.Load(key); ok {
			cancel.(context.CancelFunc)()
		}
		if existing, ok := builtinStatusMap.Load(key); ok {
			task := *(existing.(*BuiltinTaskStatus))
			task.IsPaused = true
			task.Status = "已暂停"
			builtinStatusMap.Store(key, &task)
		}
		out.Message = "已暂停监控与录制"

	case "resume":
		if err := syncBuiltinAnchorToTxt("resume", req.Platform, req.RoomID, ""); err != nil {
			return out, fmt.Errorf("%w: %w", ErrAnchorPersistence, err)
		}
		builtinTaskStates.Store(key, "running")
		if existing, ok := builtinStatusMap.Load(key); ok {
			task := *(existing.(*BuiltinTaskStatus))
			task.IsPaused = false
			task.Status = resumeStatusAfterUnpause(task.Status)
			builtinStatusMap.Store(key, &task)
		}
		if p := NewBuiltinPlatform(req.Platform); p != nil {
			wrapperStartMonitorIfNotRunning(p, req.RoomID)
		}
		out.Message = "已恢复监控"

	case "probe_now":
		if state, _ := builtinTaskStates.Load(key); state == "paused" {
			return out, fmt.Errorf("任务已暂停，请先恢复监控后再探测")
		}
		if existing, ok := builtinStatusMap.Load(key); ok {
			if isBuiltinLiveStatus(existing.(*BuiltinTaskStatus).Status) {
				out.Message = "主播正在录制中，无需重复探测"
				return out, nil
			}
		}
		if cancel, ok := builtinCancels.Load(key); ok {
			cancel.(context.CancelFunc)()
		}
		out.Message = "已触发立即开播探测"

	case "cut_now":
		if state, _ := builtinTaskStates.Load(key); state != "running" {
			return out, fmt.Errorf("任务未在运行，无法切段")
		}
		isLive := false
		if existing, ok := builtinStatusMap.Load(key); ok {
			isLive = isBuiltinLiveStatus(existing.(*BuiltinTaskStatus).Status)
		}
		if !isLive {
			return out, fmt.Errorf("当前未在录制，无法切段")
		}
		markConfigRestart(key)
		if cancel, ok := builtinCancels.Load(key); ok {
			cancel.(context.CancelFunc)()
		}
		out.RestartedSession = true
		out.Message = "已触发手动无缝切段续录"

	case "delete":
		if err := syncBuiltinAnchorToTxt("delete", req.Platform, req.RoomID, ""); err != nil {
			return out, fmt.Errorf("%w: %w", ErrAnchorPersistence, err)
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
		out.Message = "已从监控名单彻底删除（历史录像保留在磁盘）"

	default:
		return out, fmt.Errorf("不支持的操作: %q", req.Action)
	}

	triggerBuiltinBroadcast()
	return out, nil
}

// ControlAll 对全部内置任务执行 pause_all / resume_all，返回受影响任务数。
func ControlAll(action string) (int, error) {
	return ControlAllTargets(action, GetBuiltinRecorderTasks())
}

// ControlAllTargets 只处理已确认的房间。名单热重载或手工编辑发生在预览和
// 写入之间时，必须退回重新确认，不能把刚加入的房间一并恢复。
func ControlAllTargets(action string, targets []BuiltinTaskStatus) (int, error) {
	if action != "pause_all" && action != "resume_all" {
		return 0, fmt.Errorf("无效全局操作 %q，仅支持 pause_all 或 resume_all", action)
	}
	expected := make(map[string]bool, len(targets))
	for _, task := range targets {
		key := task.Platform + "_" + task.RoomID
		if _, ok := builtinStatusMap.Load(key); !ok {
			return 0, ErrAnchorSetChanged
		}
		expected[key] = true
	}
	if err := savePausedForTargets(action == "pause_all", expected); err != nil {
		return 0, err
	}

	affected := 0
	for _, target := range targets {
		key := target.Platform + "_" + target.RoomID
		value, ok := builtinStatusMap.Load(key)
		if !ok {
			continue
		}
		task := *value.(*BuiltinTaskStatus)
		affected++
		if action == "pause_all" {
			builtinTaskStates.Store(key, "paused")
			if cancel, ok := builtinCancels.Load(key); ok {
				cancel.(context.CancelFunc)()
			}
			task.IsPaused = true
			task.Status = "已暂停"
			builtinStatusMap.Store(key, &task)
		} else {
			builtinTaskStates.Store(key, "running")
			task.IsPaused = false
			task.Status = resumeStatusAfterUnpause(task.Status)
			builtinStatusMap.Store(key, &task)
			if p := NewBuiltinPlatform(target.Platform); p != nil {
				wrapperStartMonitorIfNotRunning(p, target.RoomID)
			}
		}
	}
	triggerBuiltinBroadcast()
	return affected, nil
}

// RenameAnchor 修改指定主播在 builtin_urls.txt 与内存里的自定义备注名。
func RenameAnchor(platform, roomID, newName string) error {
	newName = strings.TrimSpace(strings.NewReplacer("\r", "", "\n", "", ",", " ").Replace(newName))
	if newName == "" {
		return fmt.Errorf("新备注名不能为空")
	}
	key := platform + "_" + roomID

	builtinAnchorLinesMutex.Lock()
	content, err := os.ReadFile("builtin_urls.txt")
	if err != nil {
		builtinAnchorLinesMutex.Unlock()
		return fmt.Errorf("读取 builtin_urls.txt 失败: %w", err)
	}
	lines := strings.Split(strings.ReplaceAll(string(content), "\r\n", "\n"), "\n")
	found := false
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		isP, p, rid, _, rawURL, flags := parseBuiltinLine(trimmed)
		if p == platform && rid == roomID {
			found = true
			prefix := ""
			if isP {
				prefix = "#"
			}
			base := prefix + rawURL + ",主播:" + newName
			lines[i] = rebuildBuiltinLineWithFlags(base, flags)
			break
		}
	}
	if !found {
		builtinAnchorLinesMutex.Unlock()
		return fmt.Errorf("在 builtin_urls.txt 中未找到 %s/%s", platform, roomID)
	}
	if err := writeBuiltinURLsFile([]byte(strings.Join(lines, "\n"))); err != nil {
		builtinAnchorLinesMutex.Unlock()
		return err
	}
	builtinAnchorLinesMutex.Unlock()

	builtinCustomNames.Store(key, newName)
	if existing, ok := builtinStatusMap.Load(key); ok {
		task := *(existing.(*BuiltinTaskStatus))
		task.AnchorName = newName
		builtinStatusMap.Store(key, &task)
	}
	triggerBuiltinBroadcast()
	return nil
}

// ExportAnchorLines 原子读取当前 builtin_urls.txt 原文。
func ExportAnchorLines() (string, error) {
	builtinAnchorLinesMutex.Lock()
	defer builtinAnchorLinesMutex.Unlock()
	b, err := os.ReadFile("builtin_urls.txt")
	if err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", err
	}
	return string(b), nil
}

// RestoreAnchorLines 回滚写回 builtin_urls.txt 并即时同步内存状态（供撤销机制使用）。
func RestoreAnchorLines(raw string) error {
	builtinAnchorLinesMutex.Lock()
	if err := writeBuiltinURLsFile([]byte(raw)); err != nil {
		builtinAnchorLinesMutex.Unlock()
		return err
	}
	builtinAnchorLinesMutex.Unlock()

	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	currentKeys := make(map[string]bool)
	for _, line := range lines {
		isPaused, platformName, roomID, customName, _, flags := parseBuiltinLine(line)
		if roomID == "" || platformName == "" {
			continue
		}
		key := platformName + "_" + roomID
		currentKeys[key] = true
		setBuiltinTaskFlags(platformName, roomID, flags)
		if customName != "" {
			builtinCustomNames.Store(key, customName)
		}
		displayName := customName
		if displayName == "" {
			displayName = roomID
		}
		state, exists := builtinTaskStates.Load(key)
		if !exists || state == "deleted" {
			if isPaused {
				builtinTaskStates.Store(key, "paused")
				updateBuiltinStatus(platformName, roomID, displayName, "", Config().Quality, "已暂停")
			} else {
				builtinTaskStates.Store(key, "running")
				updateBuiltinStatus(platformName, roomID, displayName, "", Config().Quality, "初始化中")
				if p := NewBuiltinPlatform(platformName); p != nil {
					wrapperStartMonitorIfNotRunning(p, roomID)
				}
			}
		} else if isPaused && state == "running" {
			builtinTaskStates.Store(key, "paused")
			if cancel, ok := builtinCancels.Load(key); ok {
				cancel.(context.CancelFunc)()
			}
			if existing, ok := builtinStatusMap.Load(key); ok {
				task := *(existing.(*BuiltinTaskStatus))
				task.IsPaused = true
				task.Status = "已暂停"
				builtinStatusMap.Store(key, &task)
			}
		} else if !isPaused && state == "paused" {
			builtinTaskStates.Store(key, "running")
			if existing, ok := builtinStatusMap.Load(key); ok {
				task := *(existing.(*BuiltinTaskStatus))
				task.IsPaused = false
				task.Status = resumeStatusAfterUnpause(task.Status)
				builtinStatusMap.Store(key, &task)
			}
			if p := NewBuiltinPlatform(platformName); p != nil {
				wrapperStartMonitorIfNotRunning(p, roomID)
			}
		}
	}
	builtinTaskStates.Range(func(k, v interface{}) bool {
		key := k.(string)
		if !currentKeys[key] && v.(string) != "deleted" {
			builtinTaskStates.Store(key, "deleted")
			if cancel, ok := builtinCancels.Load(key); ok {
				cancel.(context.CancelFunc)()
			}
			builtinStatusMap.Delete(key)
			builtinActiveTasks.Delete(key)
		}
		return true
	})
	triggerBuiltinBroadcast()
	return nil
}

// PatchBuiltinSettings 增量修改内置引擎配置，校验关键边界并在必要时重开录制会话。
// 先在副本上执行 mutate 校验，失败时绝不落盘也不污染内存快照。
func PatchBuiltinSettings(mutate func(*BuiltinConfig) error) (restarted bool, err error) {
	probe := *Config()
	if err := mutate(&probe); err != nil {
		return false, err
	}
	var wmChanged bool
	err = saveBuiltinSettings(func(b *BuiltinConfig) {
		prevWM := b.VideoWatermarkEnable
		_ = mutate(b)
		wmChanged = prevWM != b.VideoWatermarkEnable
	})
	if err != nil {
		return false, err
	}
	if wmChanged {
		log.Printf("[BUILTIN] 🎬 AI 接口切换视频水印开关，正在按新配置重开录制会话…")
		RestartActiveRecordings()
		return true, nil
	}
	return false, nil
}

// ValidateOverseasProxy 校验海外代理地址格式。
func ValidateOverseasProxy(proxyVal string) error {
	proxyVal = strings.TrimSpace(proxyVal)
	if proxyVal == "" {
		return nil
	}
	pu, err := url.Parse(proxyVal)
	if err != nil || pu.Host == "" || (pu.Scheme != "http" && pu.Scheme != "https" && pu.Scheme != "socks5" && pu.Scheme != "socks5h") {
		return fmt.Errorf("海外代理地址格式非法，请使用 http:// 或 socks5://host:port")
	}
	return nil
}

// RestoreBuiltinSettings 在撤销已成功落盘后同步运行时配置、独立 Cookie 和探活状态。
// 锁序与 SetPlatformCookie 一致。水印变化复用正常保存时的录制重开流程。
func RestoreBuiltinSettings(next *BuiltinConfig) {
	if next == nil {
		return
	}
	builtinCookieMutex.Lock()
	builtinSettingsMu.Lock()
	previousWM := Config().VideoWatermarkEnable
	var prev BuiltinCookieConfig
	if builtinCookies != nil {
		prev = *builtinCookies
	}
	cookies := next.Cookies
	SetConfig(next)
	builtinCookies = &cookies
	builtinSettingsMu.Unlock()
	builtinCookieMutex.Unlock()
	onCookiesUpdated(prev, cookies)
	if previousWM != next.VideoWatermarkEnable {
		RestartActiveRecordings()
	}
}

// CookieSetFlags 返回各平台是否已配置 Cookie（仅布尔值，绝不暴露明文）。
func CookieSetFlags() map[string]bool {
	builtinCookieMutex.RLock()
	defer builtinCookieMutex.RUnlock()
	if builtinCookies == nil {
		return map[string]bool{
			"Douyin": false, "Kuaishou": false, "Soop": false, "Bilibili": false, "Twitch": false,
		}
	}
	return map[string]bool{
		"Douyin":   strings.TrimSpace(builtinCookies.Douyin) != "",
		"Kuaishou": strings.TrimSpace(builtinCookies.Kuaishou) != "",
		"Soop":     strings.TrimSpace(builtinCookies.Soop) != "",
		"Bilibili": strings.TrimSpace(builtinCookies.Bilibili) != "",
		"Twitch":   strings.TrimSpace(builtinCookies.Twitch) != "",
	}
}

// SetPlatformCookie 单平台增量更新或清空 Cookie，不影响其余 4 个平台。
func SetPlatformCookie(platform, value string) error {
	norm := strings.ToLower(strings.TrimSpace(platform))
	builtinCookieMutex.Lock()
	var prev BuiltinCookieConfig
	if builtinCookies != nil {
		prev = *builtinCookies
	}
	next := prev
	switch norm {
	case "douyin", "抖音":
		next.Douyin = value
	case "kuaishou", "快手":
		next.Kuaishou = value
	case "soop", "sooplive":
		next.Soop = value
	case "bilibili", "b站":
		next.Bilibili = value
	case "twitch":
		next.Twitch = value
	default:
		builtinCookieMutex.Unlock()
		return fmt.Errorf("不支持的平台 %q（可用: douyin / kuaishou / soop / bilibili / twitch）", platform)
	}
	if err := saveBuiltinSettings(func(b *BuiltinConfig) { b.Cookies = next }); err != nil {
		builtinCookieMutex.Unlock()
		return err
	}
	builtinCookies = &next
	builtinCookieMutex.Unlock()
	onCookiesUpdated(prev, next)
	return nil
}

// StatsSnapshot 返回内置录制磁盘统计快照（复用 60 秒缓存）。
func StatsSnapshot() *RecorderStats {
	return getBuiltinRecorderStats()
}

// CoverImagePath 返回指定主播最新实时封面截图文件路径及是否存在。
func CoverImagePath(platform, roomID string) (string, bool) {
	p := filepath.Join(".", "covers", fmt.Sprintf("%s_%s.png", platform, roomID))
	fi, err := os.Stat(p)
	if err != nil || fi.Size() == 0 {
		return p, false
	}
	return p, true
}
