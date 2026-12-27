package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// AIActionSpec 对应 /api/v1/ai/actions 返回的单个动作描述。
type AIActionSpec struct {
	Name        string         `json:"name"`
	Domain      string         `json:"domain"`
	Title       string         `json:"title"`
	Description string         `json:"description"`
	Scope       string         `json:"scope"`
	Risk        string         `json:"risk"`
	InputSchema map[string]any `json:"input_schema"`
}

// AIActionListResponse /api/v1/ai/actions 响应。
type AIActionListResponse struct {
	OK      bool           `json:"ok"`
	Scope   string         `json:"scope"`
	Count   int            `json:"count"`
	Actions []AIActionSpec `json:"actions"`
}

// AIActionResult /api/v1/ai/actions/{name} 统一响应。
type AIActionResult struct {
	OK           bool   `json:"ok"`
	Action       string `json:"action"`
	DryRun       bool   `json:"dry_run,omitempty"`
	Summary      string `json:"summary,omitempty"`
	Data         any    `json:"data,omitempty"`
	AuditID      string `json:"audit_id,omitempty"`
	ErrorCode    string `json:"error_code,omitempty"`
	Message      string `json:"message,omitempty"`
	Hint         string `json:"hint,omitempty"`
	Candidates   any    `json:"candidates,omitempty"`
	ConfirmToken string `json:"confirm_token,omitempty"`
	ConfirmTTL   int    `json:"confirm_ttl_seconds,omitempty"`
	Impact       any    `json:"impact,omitempty"`
}

// AIKeyItem AI API Key 元数据（不含明文）。
type AIKeyItem struct {
	ID                           string `json:"id"`
	Name                         string `json:"name"`
	KeyPrefix                    string `json:"key_prefix"`
	Scope                        string `json:"scope"`
	RequireConfirmForDestructive bool   `json:"require_confirm_for_destructive"`
	RateLimitPerMin              int    `json:"rate_limit_per_min"`
	Enabled                      bool   `json:"enabled"`
	CreatedAt                    string `json:"created_at"`
	ExpiresAt                    string `json:"expires_at,omitempty"`
	LastUsedAt                   string `json:"last_used_at,omitempty"`
}

// AIKeyCreateResult 签发新 Key 回执。
type AIKeyCreateResult struct {
	Key          AIKeyItem `json:"key"`
	PlaintextKey string    `json:"plaintext_key"`
}

// AIAuditEntry 单条审计流水。
type AIAuditEntry struct {
	ID         string `json:"id"`
	Time       string `json:"time"`
	Source     string `json:"source"`
	KeyID      string `json:"key_id"`
	KeyName    string `json:"key_name"`
	Scope      string `json:"scope"`
	Action     string `json:"action"`
	DryRun     bool   `json:"dry_run,omitempty"`
	OK         bool   `json:"ok"`
	ErrorCode  string `json:"error_code,omitempty"`
	Summary    string `json:"summary,omitempty"`
	ArgsBrief  string `json:"args_brief,omitempty"`
	DurationMs int64  `json:"duration_ms"`
}

// AIAuditResponse /api/v1/ai/audit 返回。
type AIAuditResponse struct {
	Entries       []AIAuditEntry   `json:"entries"`
	UndoSnapshots []map[string]any `json:"undo_snapshots"`
}

// doPlainAI 直接发送标准 JSON 请求到 /mcp 或 /api/v1/ai/*（绕过前端 RSA+AES 加密信封）。
func (c *Client) doPlainAI(ctx context.Context, method, path string, query url.Values, body []byte, extraHeaders map[string]string) ([]byte, int, error) {
	fullURL := c.BaseURL + path
	if len(query) > 0 {
		fullURL += "?" + query.Encode()
	}
	var reader io.Reader
	if len(body) > 0 {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, fullURL, reader)
	if err != nil {
		return nil, 0, err
	}
	if len(body) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.UserAgent != "" {
		req.Header.Set("User-Agent", c.UserAgent)
	}
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	for k, v := range extraHeaders {
		if v != "" {
			req.Header.Set(k, v)
		}
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, 0, &NetworkError{Op: method, URL: fullURL, Err: err}
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxRespBody))
	if err != nil {
		return nil, resp.StatusCode, err
	}
	return raw, resp.StatusCode, nil
}

// MCPForward 将单条 JSON-RPC 2.0 报文透传至服务端 POST /mcp。
func (c *Client) MCPForward(ctx context.Context, payload []byte) ([]byte, int, error) {
	return c.doPlainAI(ctx, http.MethodPost, "/mcp", nil, payload, map[string]string{
		"Accept": "application/json",
	})
}

// AIActions 列出当前凭证有权调用的全部 AI Action。
func (c *Client) AIActions(ctx context.Context) (*AIActionListResponse, error) {
	raw, code, err := c.doPlainAI(ctx, http.MethodGet, "/api/v1/ai/actions", nil, nil, nil)
	if err != nil {
		return nil, err
	}
	if code == http.StatusUnauthorized {
		return nil, &APIError{Status: code, Message: extractAIMessage(raw)}
	}
	if code >= 400 {
		return nil, &APIError{Status: code, Message: extractAIMessage(raw)}
	}
	var out AIActionListResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("解析 AI Action 列表失败: %w", err)
	}
	return &out, nil
}

// AIInvoke 调用指定 AI Action；允许返回 409（如 CONFIRMATION_REQUIRED / AMBIGUOUS_TARGET）作为正常结构化结果交由调用方处理。
func (c *Client) AIInvoke(ctx context.Context, action string, body []byte, dryRun bool, confirmToken string, skipConfirm bool) (*AIActionResult, int, error) {
	q := url.Values{}
	if dryRun {
		q.Set("dry_run", "true")
	}
	headers := map[string]string{}
	if confirmToken != "" {
		headers["X-Confirm-Token"] = confirmToken
	}
	if skipConfirm {
		headers["X-Skip-Confirm"] = "true"
	}
	if len(bytes.TrimSpace(body)) == 0 {
		body = []byte("{}")
	}
	raw, code, err := c.doPlainAI(ctx, http.MethodPost, "/api/v1/ai/actions/"+url.PathEscape(action), q, body, headers)
	if err != nil {
		return nil, 0, err
	}
	if code == http.StatusUnauthorized {
		return nil, code, &APIError{Status: code, Message: extractAIMessage(raw)}
	}
	var res AIActionResult
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, code, &APIError{Status: code, Message: string(raw)}
	}
	return &res, code, nil
}

// AIKeysList 列出所有 AI API Key（需管理员会话）。
func (c *Client) AIKeysList(ctx context.Context) ([]AIKeyItem, error) {
	raw, code, err := c.doPlainAI(ctx, http.MethodGet, "/api/v1/ai/keys", nil, nil, nil)
	if err != nil {
		return nil, err
	}
	var env struct {
		Code    int         `json:"code"`
		Message string      `json:"message"`
		Data    []AIKeyItem `json:"data"`
	}
	if err := json.Unmarshal(raw, &env); err != nil || code >= 400 {
		return nil, &APIError{Status: code, Message: extractAIMessage(raw)}
	}
	return env.Data, nil
}

// AIKeyCreate 签发新 AI API Key（需管理员会话）。
func (c *Client) AIKeyCreate(ctx context.Context, name, scope string, requireConfirm bool, rateLimit, expiresDays int) (*AIKeyCreateResult, error) {
	payload, _ := json.Marshal(map[string]any{
		"name":                            name,
		"scope":                           scope,
		"require_confirm_for_destructive": requireConfirm,
		"rate_limit_per_min":              rateLimit,
		"expires_in_days":                 expiresDays,
	})
	raw, code, err := c.doPlainAI(ctx, http.MethodPost, "/api/v1/ai/keys", nil, payload, nil)
	if err != nil {
		return nil, err
	}
	var env struct {
		Code    int               `json:"code"`
		Message string            `json:"message"`
		Data    AIKeyCreateResult `json:"data"`
	}
	if err := json.Unmarshal(raw, &env); err != nil || code >= 400 {
		return nil, &APIError{Status: code, Message: extractAIMessage(raw)}
	}
	return &env.Data, nil
}

// AIKeyDelete 吊销并删除指定 Key。
func (c *Client) AIKeyDelete(ctx context.Context, id string) error {
	raw, code, err := c.doPlainAI(ctx, http.MethodDelete, "/api/v1/ai/keys/"+url.PathEscape(id), nil, nil, nil)
	if err != nil {
		return err
	}
	if code >= 400 {
		return &APIError{Status: code, Message: extractAIMessage(raw)}
	}
	return nil
}

// AIAudit 查询 AI 调用审计流水与可撤销快照。
func (c *Client) AIAudit(ctx context.Context, limit int, actionFilter string, onlyErrors bool) (*AIAuditResponse, error) {
	q := url.Values{}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	if actionFilter != "" {
		q.Set("action", actionFilter)
	}
	if onlyErrors {
		q.Set("only_errors", "true")
	}
	raw, code, err := c.doPlainAI(ctx, http.MethodGet, "/api/v1/ai/audit", q, nil, nil)
	if err != nil {
		return nil, err
	}
	var env struct {
		Code    int             `json:"code"`
		Message string          `json:"message"`
		Data    AIAuditResponse `json:"data"`
	}
	if err := json.Unmarshal(raw, &env); err != nil || code >= 400 {
		return nil, &APIError{Status: code, Message: extractAIMessage(raw)}
	}
	return &env.Data, nil
}

func extractAIMessage(raw []byte) string {
	var m struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(raw, &m) == nil && strings.TrimSpace(m.Message) != "" {
		return m.Message
	}
	s := strings.TrimSpace(string(raw))
	if len(s) > 200 {
		return s[:200] + "..."
	}
	return s
}
