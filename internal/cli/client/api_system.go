package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"upload/internal/cryptox"
	"upload/internal/logx"
)

// —— 认证 ——

// Login 登录并返回令牌与过期时刻（Unix 毫秒）。只把令牌交给调用方，不在这里保存。
func (c *Client) Login(ctx context.Context, username, password string) (string, int64, error) {
	var out struct {
		Token  string `json:"token"`
		Expiry int64  `json:"expiry"`
	}
	err := c.Post(ctx, "/api/v1/auth/login",
		map[string]string{"username": username, "password": password}, &out)
	var ae *APIError
	if errors.As(err, &ae) {
		switch ae.Status {
		case http.StatusUnauthorized:
			// 服务端的英文文案对用户不友好，换成明确的中文。
			return "", 0, fmt.Errorf("%w（服务端: %s）", ErrInvalidCredentials, ae.Message)
		case http.StatusTooManyRequests:
			// 触发防爆破锁定：服务端文案自带解锁时刻，原样透出。
			return "", 0, err
		}
	}
	if err != nil {
		return "", 0, err
	}
	if out.Token == "" {
		return "", 0, errors.New("登录成功但服务端未返回令牌")
	}
	return out.Token, out.Expiry, nil
}

// Logout 吊销当前令牌。
func (c *Client) Logout(ctx context.Context) error {
	return c.Post(ctx, "/api/v1/auth/logout", nil, nil)
}

// —— 系统状态与控制 ——

// Status 系统运行状态。
func (c *Client) Status(ctx context.Context) (*SystemStatus, error) {
	var st SystemStatus
	if err := c.Get(ctx, "/api/v1/status", nil, &st); err != nil {
		return nil, err
	}
	return &st, nil
}

// Queue 上传队列计数。
func (c *Client) Queue(ctx context.Context) (*QueueStatus, error) {
	var q QueueStatus
	if err := c.Get(ctx, "/api/v1/tasks/queue", nil, &q); err != nil {
		return nil, err
	}
	return &q, nil
}

// Dirs 监控目录状态明细。
func (c *Client) Dirs(ctx context.Context) ([]DirStatus, error) {
	var dirs []DirStatus
	if err := c.Get(ctx, "/api/v1/dirs/status", nil, &dirs); err != nil {
		return nil, err
	}
	return dirs, nil
}

// StatsTrend 近 7 日上传趋势与主播 Top5。
//
// 优先走 REST；旧版服务端没有 /api/v1/stats/trend（回 404）时，短连 WS 取首帧 statsTrend 兜底。
func (c *Client) StatsTrend(ctx context.Context) (*StatsTrend, error) {
	var st StatsTrend
	err := c.Get(ctx, "/api/v1/stats/trend", nil, &st)
	if err == nil {
		return &st, nil
	}
	if !IsNotFound(err) {
		return nil, err
	}
	ev, err := c.AwaitEvent(ctx, 5*time.Second, "statsTrend")
	if err != nil {
		return nil, fmt.Errorf("服务端未提供 /api/v1/stats/trend，回退 WS 取首帧也失败: %w", err)
	}
	if err := json.Unmarshal(ev.Payload, &st); err != nil {
		return nil, fmt.Errorf("解析 statsTrend 推送失败: %w", err)
	}
	return &st, nil
}

// controlActions 允许的系统控制指令 → 接口路径。
var controlActions = map[string]string{
	"start":         "/api/v1/control/start",
	"pause":         "/api/v1/control/pause",
	"stop":          "/api/v1/control/stop",
	"relogin":       "/api/v1/control/relogin",
	"rescan":        "/api/v1/control/rescan",
	"retry-fail":    "/api/v1/control/retry-fail-queue",
	"clear-fail":    "/api/v1/control/clear-fail-queue",
	"clear-success": "/api/v1/control/clear-success-queue",
}

// ControlActions 全部可用的系统控制指令名称（字典序）。
func ControlActions() []string {
	out := make([]string, 0, len(controlActions))
	for name := range controlActions {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// Control 下发系统控制指令：start / pause / stop / relogin / rescan。
func (c *Client) Control(ctx context.Context, action string) error {
	return c.control(ctx, action)
}

// QueueControl 操作失败/成功队列：retry-fail / clear-fail / clear-success。
func (c *Client) QueueControl(ctx context.Context, action string) error {
	return c.control(ctx, action)
}

func (c *Client) control(ctx context.Context, action string) error {
	path, ok := controlActions[action]
	if !ok {
		return fmt.Errorf("未知的控制指令 %q（可用: %s）", action, strings.Join(ControlActions(), ", "))
	}
	return c.Post(ctx, path, nil, nil)
}

// Config 读取系统配置的原始 JSON。
//
// 返回原始 map 而不是结构体：写回时要把客户端版本不认识的字段原样带上，
// 否则遇到更新的服务端会被旧客户端悄悄抹掉字段。
func (c *Client) Config(ctx context.Context) (map[string]any, error) {
	var raw map[string]any
	if err := c.Get(ctx, "/api/v1/config", nil, &raw); err != nil {
		return nil, err
	}
	return raw, nil
}

// PutConfig 整包写回系统配置。
//
// 服务端是整包替换，只回填 dashboardUser / dashboardPass / bilibili / 姿态门四项；
// 调用方必须先把 GET 到的完整配置合并好再传进来，漏字段等于清空。
func (c *Client) PutConfig(ctx context.Context, raw map[string]any) error {
	return c.Put(ctx, "/api/v1/config", raw, nil)
}

// CheckRemotePath 预检 OpenList 登录状态与远端挂载根目录。
// 入参各项留空时，服务端回落到当前配置里对应的值。
func (c *Client) CheckRemotePath(ctx context.Context, body map[string]string) (*RemotePathCheck, error) {
	var out RemotePathCheck
	if err := c.Post(ctx, "/api/v1/config/check-remote-path", body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// logLevels 服务端实际写入的日志级别（见 internal/logx.Interceptor.Write）。
var logLevels = map[string]string{
	"":        "",
	"info":    "info",
	"warn":    "warn",
	"warning": "warn",
	"error":   "error",
	"err":     "error",
}

// NormalizeLevel 把用户输入的级别归一成服务端认的值。
func NormalizeLevel(level string) (string, error) {
	v, ok := logLevels[strings.ToLower(strings.TrimSpace(level))]
	if !ok {
		return "", fmt.Errorf("未知的日志级别 %q（可用: info / warn / error）", level)
	}
	return v, nil
}

// maxLogPageLimit 服务端分页上限（api/http/handlers.go 的 maxPageLimit）。
const maxLogPageLimit = 500

// Logs 分页查询历史日志。服务端按「最新在前」返回。
func (c *Client) Logs(ctx context.Context, page, limit int, level, keyword string) (*Page[logx.Entry], error) {
	level, err := NormalizeLevel(level)
	if err != nil {
		return nil, err
	}
	if page < 1 {
		page = 1
	}
	limit = min(max(limit, 1), maxLogPageLimit)
	q := url.Values{}
	q.Set("page", strconv.Itoa(page))
	q.Set("limit", strconv.Itoa(limit))
	if level != "" {
		q.Set("level", level)
	}
	if keyword != "" {
		q.Set("keyword", keyword)
	}
	var p Page[logx.Entry]
	if err := c.Get(ctx, "/api/v1/logs", q, &p); err != nil {
		return nil, err
	}
	return &p, nil
}

// LogTail 取最近 n 条日志，按时间正序（旧 → 新）返回，方便像 tail 一样直接打印。
func (c *Client) LogTail(ctx context.Context, n int, level, keyword string) ([]logx.Entry, error) {
	p, err := c.Logs(ctx, 1, n, level, keyword)
	if err != nil {
		return nil, err
	}
	out := make([]logx.Entry, 0, len(p.Items))
	for i := len(p.Items) - 1; i >= 0; i-- {
		out = append(out, p.Items[i])
	}
	return out, nil
}

// LogsExport 导出日志文本（最多 limit 条，0 表示全部）。
//
// 加密模式下服务端直接回「裸 Base64 密文」而不是 {"encrypted":...} 信封
// （见 api/http/handlers.go 的 handleLogsDownload），所以这里单独解。
func (c *Client) LogsExport(ctx context.Context, limit int, level, keyword string) ([]byte, error) {
	level, err := NormalizeLevel(level)
	if err != nil {
		return nil, err
	}
	q := url.Values{}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	if level != "" {
		q.Set("level", level)
	}
	if keyword != "" {
		q.Set("keyword", keyword)
	}
	for attempt := 0; ; attempt++ {
		body, err := c.GetRaw(ctx, "/api/v1/logs/download", q)
		if err != nil {
			return nil, err
		}
		if !c.Encrypted() {
			return body, nil
		}
		_, _, _, key, _, _ := c.secSnapshot()
		plain, err := cryptox.Decrypt(strings.TrimSpace(string(body)), key)
		if err == nil {
			return plain, nil
		}
		// 解不开：多半是服务端在握手之后关掉了加密，回的是明文日志。确认一次开关再试。
		if attempt == 0 {
			if err := c.RefreshSecurity(ctx); err != nil {
				return nil, err
			}
			continue
		}
		return nil, fmt.Errorf("解密导出的日志失败: %w", err)
	}
}

// —— 外置 Docker 引擎与外置名单 ——

// ExtStatus 外置录制容器状态（如 running / exited / 未配置）。
func (c *Client) ExtStatus(ctx context.Context) (string, error) {
	var s string
	if err := c.Get(ctx, "/api/v1/recorder/status", nil, &s); err != nil {
		return "", err
	}
	return s, nil
}

// ExtControl 启停外置录制容器：start / stop / restart。
// 注意这个接口的动作走 Query 参数，且不能带请求体，与内置引擎的 JSON Body 接口不同。
func (c *Client) ExtControl(ctx context.Context, action string) error {
	switch action {
	case "start", "stop", "restart":
	default:
		return fmt.Errorf("未知的容器指令 %q（可用: start / stop / restart）", action)
	}
	_, err := c.request(ctx, http.MethodPost, "/api/v1/recorder/control", url.Values{"action": {action}}, nil, false)
	return err
}

// ExtLogs 外置容器尾部日志。
func (c *Client) ExtLogs(ctx context.Context) (string, error) {
	var s string
	if err := c.Get(ctx, "/api/v1/recorder/logs", nil, &s); err != nil {
		return "", err
	}
	return s, nil
}

// Streamers 外置名单（URL_config.ini）。
func (c *Client) Streamers(ctx context.Context) ([]Streamer, error) {
	var list []Streamer
	if err := c.Get(ctx, "/api/v1/streamers", nil, &list); err != nil {
		return nil, err
	}
	return list, nil
}

// PutStreamers 整包写回外置名单。
func (c *Client) PutStreamers(ctx context.Context, list []Streamer) error {
	if list == nil {
		list = []Streamer{}
	}
	return c.Put(ctx, "/api/v1/streamers", list, nil)
}

// ActiveStreamers 外置引擎里近期有数据写入的主播。
func (c *Client) ActiveStreamers(ctx context.Context) ([]string, error) {
	var list []string
	if err := c.Get(ctx, "/api/v1/streamers/active", nil, &list); err != nil {
		return nil, err
	}
	return list, nil
}
