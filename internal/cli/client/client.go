// Package client 是 ucli 访问 uploader 控制台的通信层：REST 请求、可选的
// RSA+AES 加密隧道、Bearer 鉴权与 /ws/live 实时订阅。
//
// 一个 Client 可被多个 goroutine 同时使用。加密握手的过程串行化，但请求本身并发发出。
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"upload/internal/cryptox"
)

// maxRespBody 单次响应体读取上限，防止异常服务端把内存打满。
const maxRespBody = 64 << 20

// ErrUnauthenticated 未登录或登录令牌已失效。
var ErrUnauthenticated = errors.New("登录已失效或未登录，请先执行 ucli login")

// ErrInvalidCredentials 账号或密码错误。
var ErrInvalidCredentials = errors.New("账号或密码错误")

// APIError 服务端返回的业务错误（HTTP 非 200）。
type APIError struct {
	Status  int
	Code    int
	Message string
}

func (e *APIError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	return fmt.Sprintf("服务端返回 HTTP %d", e.Status)
}

// NotFound 是否为 404。用于「优先 REST，404 自动回退 WS 首帧」。
func (e *APIError) NotFound() bool { return e.Status == http.StatusNotFound }

// Is 让所有 401 都被识别为「需要重新登录」，调用方用 errors.Is(err, ErrUnauthenticated) 判断。
func (e *APIError) Is(target error) bool {
	return target == ErrUnauthenticated && e.Status == http.StatusUnauthorized
}

// NetworkError 连接层失败：拨号、DNS、TLS、超时。
type NetworkError struct {
	Op  string
	URL string
	Err error
}

func (e *NetworkError) Error() string {
	return fmt.Sprintf("无法连接服务端（%s %s）: %v", e.Op, e.URL, e.Err)
}

func (e *NetworkError) Unwrap() error { return e.Err }

// IsNotFound 判断错误是否为服务端 404。
func IsNotFound(err error) bool {
	var ae *APIError
	return errors.As(err, &ae) && ae.NotFound()
}

// IsUnauthenticated 判断错误是否为「需要重新登录」。
func IsUnauthenticated(err error) bool { return errors.Is(err, ErrUnauthenticated) }

// IsNetwork 判断错误是否为连接层失败。
func IsNetwork(err error) bool {
	var ne *NetworkError
	return errors.As(err, &ne)
}

// Client 一台 uploader 的客户端。
type Client struct {
	// BaseURL 服务端地址，如 http://127.0.0.1:8080。
	BaseURL string
	// Token 登录令牌（Bearer），空表示未登录。
	Token string
	// UserAgent 随请求发送的 UA 标识。
	UserAgent string
	// HTTP 底层客户端；nil 时用带 30 秒超时的默认客户端。
	HTTP *http.Client

	// hsMu 串行化握手过程；secMu 保护其下五个字段。
	hsMu  sync.Mutex
	secMu sync.RWMutex

	ready     bool
	encOn     bool
	sessionID string
	aesKey    []byte
	secAt     time.Time
	gen       uint64
}

// New 创建客户端。
func New(baseURL string) *Client {
	return &Client{
		BaseURL:   strings.TrimRight(baseURL, "/"),
		UserAgent: "ucli",
	}
}

// SetToken 设置登录令牌。expiry 为过期的 Unix 毫秒，仅用于展示。
func (c *Client) SetToken(token string) { c.Token = token }

// httpClient 取底层 HTTP 客户端。
func (c *Client) httpClient() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 30 * time.Second}
}

// secSnapshot 读取当前安全状态的快照。
func (c *Client) secSnapshot() (ready, encOn bool, sessionID string, key []byte, at time.Time, gen uint64) {
	c.secMu.RLock()
	defer c.secMu.RUnlock()
	return c.ready, c.encOn, c.sessionID, c.aesKey, c.secAt, c.gen
}

// publish 整体发布新的安全状态，并让等锁期间进来的重复握手作废。
func (c *Client) publish(encOn bool, sessionID string, key []byte) {
	c.secMu.Lock()
	c.ready, c.encOn, c.sessionID, c.aesKey = true, encOn, sessionID, key
	c.secAt = time.Now()
	c.gen++
	c.secMu.Unlock()
}

// Encrypted 服务端是否开启了通信加密。
func (c *Client) Encrypted() bool {
	_, encOn, _, _, _, _ := c.secSnapshot()
	return encOn
}

// —— 请求管线 ——

// apiResponse 服务端统一响应体。
type apiResponse struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
}

// ensureSec 确保安全状态可用。
//
// 读请求握手一次即可，状态对不上时有重试兜底。写请求没有这个余地，每次发出前都要
// 重新确认服务端的加密开关，哪怕刚握手完也不例外：
//
//	服务端可以在网页上随时开关 enableEncryption。客户端拿着过期的开关状态发写请求，
//	轻则被 400 拒绝，重则出事——客户端以为还在加密、服务端已转明文时，发出去的
//	{"encrypted":"..."} 会被服务端当普通 JSON 解进目标结构，PUT /api/v1/config 就会以
//	全零值整包覆盖配置，dirs、远端密码当场被清空。
//
// 代价只是每个写请求多一个几毫秒的 GET（开关没变时沿用现有会话，不重新换钥）。
func (c *Client) ensureSec(ctx context.Context, write bool) error {
	ready, _, _, _, _, _ := c.secSnapshot()
	if !ready {
		return c.Handshake(ctx)
	}
	if !write {
		return nil
	}
	return c.RefreshSecurity(ctx)
}

// encodeBody 按当前安全状态把请求对象序列化：加密时包成信封，否则发普通 JSON。
func (c *Client) encodeBody(payload any) ([]byte, error) {
	if payload == nil {
		return nil, nil
	}
	plain, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("序列化请求体失败: %w", err)
	}
	_, encOn, _, key, _, _ := c.secSnapshot()
	if !encOn {
		return plain, nil
	}
	enc, err := cryptox.Encrypt(plain, key)
	if err != nil {
		return nil, fmt.Errorf("加密请求体失败: %w", err)
	}
	return json.Marshal(cryptox.Envelope{Encrypted: enc})
}

// roundTrip 发出请求并读回响应体。
func (c *Client) roundTrip(ctx context.Context, method, path string, query url.Values, body []byte, withAuth bool) (int, []byte, error) {
	u := c.BaseURL + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return 0, nil, &NetworkError{Op: "构造请求", URL: u, Err: err}
	}
	req.Header.Set("Accept", "application/json")
	if c.UserAgent != "" {
		req.Header.Set("User-Agent", c.UserAgent)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if withAuth {
		if _, _, sid, _, _, _ := c.secSnapshot(); sid != "" {
			req.Header.Set("X-Session-Id", sid)
		}
		if c.Token != "" {
			req.Header.Set("Authorization", "Bearer "+c.Token)
		}
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return 0, nil, &NetworkError{Op: method, URL: u, Err: unwrapURLError(err)}
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxRespBody))
	if err != nil {
		return 0, nil, &NetworkError{Op: "读取响应", URL: u, Err: err}
	}
	return resp.StatusCode, data, nil
}

// unwrapURLError 去掉 net/http 包了一层的 *url.Error，让报错更短。
func unwrapURLError(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) && ue.Err != nil {
		return ue.Err
	}
	return err
}

// request 发一次业务请求，返回解包后的 data 原始 JSON。
//
// raw 为 true 时跳过解包、返回响应体本身（图片、日志导出）。
// 加密会话失效（服务端重启、超过 24 小时）时自动重新握手并重试一次，调用方无感知。
func (c *Client) request(ctx context.Context, method, path string, query url.Values, payload any, raw bool) ([]byte, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	write := payload != nil
	// secFresh 表示安全状态刚刚确认过，不必再探测（重试路径里刚重新握过手）。
	secFresh := false
	for attempt := 0; ; attempt++ {
		if !secFresh {
			if err := c.ensureSec(ctx, write); err != nil {
				return nil, err
			}
		}
		secFresh = false
		body, err := c.encodeBody(payload)
		if err != nil {
			return nil, err
		}
		status, resp, err := c.roundTrip(ctx, method, path, query, body, true)
		if err != nil {
			return nil, err
		}
		if status == http.StatusOK {
			data, err := c.unwrap(resp, raw)
			if err == nil {
				return data, nil
			}
			if attempt == 0 && errors.Is(err, errStaleSecurity) {
				// 服务端中途切换了加密开关：重新握手再来一次。
				if err := c.Handshake(ctx); err != nil {
					return nil, err
				}
				secFresh = true
				continue
			}
			if errors.Is(err, errStaleSecurity) {
				return nil, fmt.Errorf("%w，请重试", errStaleSecurity)
			}
			return nil, err
		}
		if attempt == 0 {
			retry, rerr := c.retryOnStaleSession(ctx, status, resp, write)
			if rerr != nil {
				return nil, rerr
			}
			if retry {
				secFresh = true
				continue
			}
		}
		// 所有 401 统一以 APIError 返回，同时可被 errors.Is 识别为 ErrUnauthenticated。
		return nil, c.parseAPIError(status, resp)
	}
}

// errStaleSecurity 表示响应与客户端掌握的加密状态对不上，需要重新握手。
var errStaleSecurity = errors.New("服务端加密状态已变化")

// errBadResponse 表示响应体不是服务端统一格式，多半是客户端与服务端版本不匹配。
type errBadResponse struct {
	path string
	err  error
}

func (e *errBadResponse) Error() string {
	return fmt.Sprintf("解析 %s 的响应失败（客户端与服务端版本可能不匹配）: %v", e.path, e.err)
}

// unwrap 把 200 响应解成 data：加密时先解开信封；raw 直接返回响应体。
func (c *Client) unwrap(resp []byte, raw bool) ([]byte, error) {
	if raw {
		return resp, nil
	}
	_, encOn, _, key, _, _ := c.secSnapshot()
	plain := resp
	if encOn {
		var env cryptox.Envelope
		if err := json.Unmarshal(resp, &env); err != nil || env.Encrypted == "" {
			// 客户端在加密、服务端却回了明文 JSON：说明服务端刚关闭了加密。
			// 这是个零成本的探测信号，立刻同步状态，后续请求不要再按加密发。
			data, err := parseEnvelope(resp)
			if err == nil {
				c.publish(false, "", nil)
			}
			return data, err
		}
		dec, err := cryptox.Decrypt(env.Encrypted, key)
		if err != nil {
			return nil, errStaleSecurity
		}
		plain = dec
	}
	return parseEnvelope(plain)
}

// parseEnvelope 解析统一响应体，校验业务码。
func parseEnvelope(plain []byte) ([]byte, error) {
	var api apiResponse
	if err := json.Unmarshal(plain, &api); err != nil {
		return nil, &errBadResponse{err: err}
	}
	if api.Code != http.StatusOK {
		return nil, &APIError{Code: api.Code, Message: api.Message, Status: api.Code}
	}
	return api.Data, nil
}

// retryOnStaleSession 判断一次非 200 响应是否由「客户端与服务端的加密状态对不上」导致，
// 是则重新握手并返回 true。服务端随时可以开关加密，所以两个方向都要认：
//
//   - 会话失效（服务端重启、超过 24 小时，或客户端还在明文而服务端已开启加密）：
//     读请求回 401 + "Session Invalid"；日志导出与 WS 握手是纯文本的 "Unauthorized Session"，
//     同样带 session 字样。而真正需要重新登录时，服务端说的是「未认证：请先登录」。
//   - 写请求：handler 里的 parseEncryptedRequest 解不开密文（或明文模式下要求密文），
//     被包成 400 + 各自的文案，只能靠一次轻量探活来区分。
func (c *Client) retryOnStaleSession(ctx context.Context, status int, resp []byte, write bool) (bool, error) {
	msg := strings.ToLower(c.parseAPIError(status, resp).Message)
	if status == http.StatusUnauthorized && strings.Contains(msg, "session") {
		return true, c.Handshake(ctx)
	}
	if !(status == http.StatusBadRequest && write) {
		return false, nil
	}
	// 登录接口没有令牌，探活接口过不了鉴权，直接重新握手。
	if c.Token == "" {
		return true, c.Handshake(ctx)
	}
	alive, err := c.sessionAlive(ctx)
	if err != nil || alive {
		return false, err
	}
	return true, c.Handshake(ctx)
}

// sessionAlive 用一个最轻的只读接口确认当前加密会话是否还有效。
func (c *Client) sessionAlive(ctx context.Context) (bool, error) {
	status, resp, err := c.roundTrip(ctx, http.MethodGet, "/api/v1/tasks/queue", nil, nil, true)
	if err != nil {
		return false, err
	}
	msg := strings.ToLower(c.parseAPIError(status, resp).Message)
	return !(status == http.StatusUnauthorized && strings.Contains(msg, "session")), nil
}

// parseAPIError 把非 200 响应转成 APIError。
func (c *Client) parseAPIError(status int, resp []byte) *APIError {
	e := &APIError{Status: status}
	_, encOn, _, key, _, _ := c.secSnapshot()
	if encOn {
		var env cryptox.Envelope
		if err := json.Unmarshal(resp, &env); err == nil && env.Encrypted != "" {
			if dec, err := cryptox.Decrypt(env.Encrypted, key); err == nil {
				resp = dec
			}
		}
	}
	var api apiResponse
	if err := json.Unmarshal(resp, &api); err == nil && (api.Code != 0 || api.Message != "") {
		e.Code, e.Message = api.Code, api.Message
		return e
	}
	// 非 JSON 响应：Go ServeMux 的 404 是纯文本 "404 page not found"，WS 握手失败同理。
	if text := strings.TrimSpace(string(resp)); text != "" {
		const maxMsg = 200
		if len(text) > maxMsg {
			text = text[:maxMsg] + "…"
		}
		e.Message = text
		return e
	}
	e.Message = http.StatusText(status)
	return e
}

// decode 把 data 解进 out；服务端未下发 data（成功但无内容）时保持 out 不动。
func decode(data []byte, out any) error {
	if out == nil || len(data) == 0 || string(data) == "null" {
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("解析服务端响应失败（客户端与服务端版本可能不匹配）: %w", err)
	}
	return nil
}

// Get 发 GET 请求，把 data 解进 out。
func (c *Client) Get(ctx context.Context, path string, query url.Values, out any) error {
	data, err := c.request(ctx, http.MethodGet, path, query, nil, false)
	if err != nil {
		return err
	}
	return decode(data, out)
}

// GetRaw 发 GET 请求并返回响应体本身（图片等非 JSON 内容）。
func (c *Client) GetRaw(ctx context.Context, path string, query url.Values) ([]byte, error) {
	return c.request(ctx, http.MethodGet, path, query, nil, true)
}

// Post 发 POST 请求；payload 为 nil 时不带请求体。
func (c *Client) Post(ctx context.Context, path string, payload any, out any) error {
	return c.send(ctx, http.MethodPost, path, payload, out)
}

// Put 发 PUT 请求。
func (c *Client) Put(ctx context.Context, path string, payload any, out any) error {
	return c.send(ctx, http.MethodPut, path, payload, out)
}

func (c *Client) send(ctx context.Context, method, path string, payload any, out any) error {
	data, err := c.request(ctx, method, path, nil, payload, false)
	if err != nil {
		return err
	}
	return decode(data, out)
}
