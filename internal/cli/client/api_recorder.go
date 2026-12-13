package client

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// BuiltinControl 单主播状态机动作。Action 取值：
//
//	set_flags   设置单主播参数（只提交非 nil 的字段）
//	pause / resume / probe_now / cut_now / delete
type BuiltinControl struct {
	Action   string `json:"action"`
	Platform string `json:"platform"`
	RoomID   string `json:"room_id"`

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

// Bool / Int / Str 是给上面指针字段取地址用的小工具。
func Bool(v bool) *bool    { return &v }
func Int(v int) *int       { return &v }
func Str(v string) *string { return &v }

// BuiltinTasks 内置录制任务列表。
//
// 优先走 REST；旧版服务端没有 /api/v1/builtin_recorder/tasks（回 404）时，
// 短连 WS 取首帧 builtinTasks 兜底，功能不缺失。
func (c *Client) BuiltinTasks(ctx context.Context) ([]BuiltinTask, error) {
	var tasks []BuiltinTask
	err := c.Get(ctx, "/api/v1/builtin_recorder/tasks", nil, &tasks)
	if err == nil {
		return tasks, nil
	}
	if !IsNotFound(err) {
		return nil, err
	}
	ev, err := c.AwaitEvent(ctx, 5*time.Second, "builtinTasks")
	if err != nil {
		return nil, fmt.Errorf("服务端未提供 /api/v1/builtin_recorder/tasks，回退 WS 取首帧也失败: %w", err)
	}
	if err := json.Unmarshal(ev.Payload, &tasks); err != nil {
		return nil, fmt.Errorf("解析 builtinTasks 推送失败: %w", err)
	}
	return tasks, nil
}

// BuiltinAdd 添加直播间。lines 的每一行是一个直播间地址，可带「,主播:名称」后缀；
// 服务端自己识别平台并解析抖音 / B 站短链。platform 为空时由服务端按地址判断。
func (c *Client) BuiltinAdd(ctx context.Context, platform string, lines []string) error {
	return c.Post(ctx, "/api/v1/builtin_recorder/add",
		map[string]string{"platform": platform, "url": strings.Join(lines, "\n")}, nil)
}

// BuiltinControl 对单个主播下发动作。该接口用 JSON Body（加密时自动封信封）。
func (c *Client) BuiltinControl(ctx context.Context, req BuiltinControl) error {
	return c.Post(ctx, "/api/v1/builtin_recorder/control", req, nil)
}

// BuiltinControlAll 对全部主播下发动作：pause_all / resume_all。
func (c *Client) BuiltinControlAll(ctx context.Context, action string) error {
	switch action {
	case "pause_all", "resume_all":
	default:
		return fmt.Errorf("未知的全局动作 %q（可用: pause_all / resume_all）", action)
	}
	return c.Post(ctx, "/api/v1/builtin_recorder/control_all", map[string]string{"action": action}, nil)
}

// BuiltinConfig 内置引擎全局设置的原始 JSON（服务端不下发其中的 Cookie 段）。
func (c *Client) BuiltinConfig(ctx context.Context) (map[string]any, error) {
	var raw map[string]any
	if err := c.Get(ctx, "/api/v1/builtin_recorder/config", nil, &raw); err != nil {
		return nil, err
	}
	return raw, nil
}

// PutBuiltinConfig 写回内置引擎全局设置。
//
// 服务端对其中不少字段是直接赋值（如 segment_time、watermark_text），漏传等于清空；
// 调用方必须先 GET → 合并 → 再 POST。
func (c *Client) PutBuiltinConfig(ctx context.Context, raw map[string]any) error {
	return c.Post(ctx, "/api/v1/builtin_recorder/config", raw, nil)
}

// BuiltinStats 录制体积与近 14 天统计。
func (c *Client) BuiltinStats(ctx context.Context) (*RecorderStats, error) {
	var st RecorderStats
	if err := c.Get(ctx, "/api/v1/builtin_recorder/stats", nil, &st); err != nil {
		return nil, err
	}
	return &st, nil
}

// —— 高光判定 ——

// HighlightLive 高光分析实时队列与今日统计。
func (c *Client) HighlightLive(ctx context.Context) (*HighlightSnapshot, error) {
	var snap HighlightSnapshot
	if err := c.Get(ctx, "/api/v1/highlight/live", nil, &snap); err != nil {
		return nil, err
	}
	return &snap, nil
}

// HighlightThumb 高光源片缩略图（JPEG）。
func (c *Client) HighlightThumb(ctx context.Context, clip string) ([]byte, error) {
	return c.GetRaw(ctx, "/api/v1/highlight/thumb", url.Values{"clip": {clip}})
}

// —— 上传 ——

// LiveTasks 最近 30 分钟内的上传任务。
func (c *Client) LiveTasks(ctx context.Context) ([]UploadTask, error) {
	var tasks []UploadTask
	if err := c.Get(ctx, "/api/v1/tasks/live", nil, &tasks); err != nil {
		return nil, err
	}
	return tasks, nil
}

// History 分页检索上传历史。status / filename 为空表示不过滤。
func (c *Client) History(ctx context.Context, page, limit int, status, filename string) (*Page[UploadTask], error) {
	if page < 1 {
		page = 1
	}
	q := url.Values{}
	q.Set("page", strconv.Itoa(page))
	q.Set("limit", strconv.Itoa(max(limit, 1)))
	if status != "" {
		q.Set("status", status)
	}
	if filename != "" {
		q.Set("filename", filename)
	}
	var p Page[UploadTask]
	if err := c.Get(ctx, "/api/v1/tasks/history", q, &p); err != nil {
		return nil, err
	}
	return &p, nil
}
