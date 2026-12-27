package aitools

import (
	"fmt"
	"strings"

	"upload/internal/recorder"
)

// AnchorCandidate 模糊寻址命中多个候选时返回给 AI 用于消歧。
type AnchorCandidate struct {
	Platform   string `json:"platform"`
	RoomID     string `json:"room_id"`
	AnchorName string `json:"anchor_name"`
	Status     string `json:"status"`
	IsPaused   bool   `json:"is_paused"`
}

// NormalizePlatformName 把中文或大小写平台名归一为内置引擎标准名。
func NormalizePlatformName(p string) string {
	switch strings.ToLower(strings.TrimSpace(p)) {
	case "douyin", "抖音":
		return "Douyin"
	case "kuaishou", "快手":
		return "Kuaishou"
	case "bilibili", "b站", "bili":
		return "Bilibili"
	case "twitch":
		return "Twitch"
	case "soop", "sooplive", "afreeca":
		return "Soop"
	default:
		return strings.TrimSpace(p)
	}
}

// ResolveAnchor 智能定位单个内置录制主播：
// 1) 若同时给出 platform 与 room_id → 精确命中；
// 2) 若给出 target（支持 "Platform_RoomID"、房间号、主播名、URL 子串）→ 先精确匹配，再子串匹配；
// 3) 命中 0 条返回 NOT_FOUND（附近似建议）；命中 ≥2 条返回 AMBIGUOUS_TARGET 候选列表，绝不盲改。
func ResolveAnchor(target, platform, roomID string) (*recorder.BuiltinTaskStatus, *ActionError) {
	tasks := recorder.GetBuiltinRecorderTasks()
	normPlat := NormalizePlatformName(platform)
	roomID = strings.TrimSpace(roomID)
	target = strings.TrimSpace(target)

	if normPlat != "" && roomID != "" {
		for i := range tasks {
			if strings.EqualFold(tasks[i].Platform, normPlat) && tasks[i].RoomID == roomID {
				cp := tasks[i]
				return &cp, nil
			}
		}
		return nil, errNotFound(
			fmt.Sprintf("未找到主播 %s/%s", normPlat, roomID),
			"请先调用 recorder_list_anchors 确认当前监控列表中的 platform 与 room_id",
		)
	}

	if target == "" && roomID != "" {
		target = roomID
	}
	if target == "" {
		return nil, errInvalidArgs(
			"缺少目标主播标识：请提供 target（主播名/房间号）或同时提供 platform + room_id",
			"示例：{\"target\":\"小圆\"} 或 {\"platform\":\"Douyin\",\"room_id\":\"123456\"}",
		)
	}

	// 支持 "Douyin_123456" 或 "Douyin/123456" 简写
	for _, sep := range []string{"_", "/"} {
		if parts := strings.SplitN(target, sep, 2); len(parts) == 2 {
			p := NormalizePlatformName(parts[0])
			if p == "Douyin" || p == "Kuaishou" || p == "Bilibili" || p == "Twitch" || p == "Soop" {
				for i := range tasks {
					if tasks[i].Platform == p && tasks[i].RoomID == strings.TrimSpace(parts[1]) {
						cp := tasks[i]
						return &cp, nil
					}
				}
			}
		}
	}

	// 过滤平台（如果调用方额外限定了 platform）
	pool := tasks
	if normPlat != "" {
		filtered := make([]recorder.BuiltinTaskStatus, 0, len(tasks))
		for _, t := range tasks {
			if strings.EqualFold(t.Platform, normPlat) {
				filtered = append(filtered, t)
			}
		}
		pool = filtered
	}

	lowerTarget := strings.ToLower(target)
	// 第一轮：精确匹配房间号或完整主播名（忽略大小写）
	var exact []recorder.BuiltinTaskStatus
	for _, t := range pool {
		if strings.EqualFold(t.RoomID, target) || strings.EqualFold(strings.TrimSpace(t.AnchorName), target) {
			exact = append(exact, t)
		}
	}
	if len(exact) == 1 {
		cp := exact[0]
		return &cp, nil
	}
	if len(exact) > 1 {
		return nil, ambiguousErr(target, exact)
	}

	// 第二轮：子串包含匹配（兼容 URL 中包含 room_id 或主播名片段）
	var partial []recorder.BuiltinTaskStatus
	for _, t := range pool {
		nameL := strings.ToLower(t.AnchorName)
		ridL := strings.ToLower(t.RoomID)
		if (nameL != "" && strings.Contains(nameL, lowerTarget)) ||
			(ridL != "" && (strings.Contains(ridL, lowerTarget) || strings.Contains(lowerTarget, ridL))) {
			partial = append(partial, t)
		}
	}
	if len(partial) == 1 {
		cp := partial[0]
		return &cp, nil
	}
	if len(partial) > 1 {
		return nil, ambiguousErr(target, partial)
	}

	return nil, errNotFound(
		fmt.Sprintf("未在监控列表中找到与 %q 匹配的主播", target),
		"请调用 recorder_list_anchors 查看全部主播，或检查是否拼写有误",
	)
}

func ambiguousErr(target string, list []recorder.BuiltinTaskStatus) *ActionError {
	cands := make([]AnchorCandidate, 0, len(list))
	for _, t := range list {
		cands = append(cands, AnchorCandidate{
			Platform:   t.Platform,
			RoomID:     t.RoomID,
			AnchorName: t.AnchorName,
			Status:     t.Status,
			IsPaused:   t.IsPaused,
		})
	}
	return &ActionError{
		HTTPStatus: 409,
		Code:       "AMBIGUOUS_TARGET",
		Message:    fmt.Sprintf("找到 %d 个与 %q 匹配的主播，无法确定唯一目标", len(cands), target),
		Hint:       "请向用户确认具体选哪一个，再传入精确的 platform 与 room_id 重新调用",
		Candidates: cands,
	}
}
