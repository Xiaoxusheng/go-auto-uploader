// Package remote 抽象远端对象存储客户端。当前实现 OpenList/AList 的登录与 PUT 上传。
package remote

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"
	"sync"
	"time"
)

// PutResult 是远端 PUT 的标准化响应。
type PutResult struct {
	HTTPStatus int
	Code       int
	Message    string
}

// OK 表示 HTTP 层与业务码均成功。
func (r PutResult) OK() bool { return r.HTTPStatus == http.StatusOK && r.Code == http.StatusOK }

// Client 远端存储最小接口；后续可扩 S3/WebDAV 等实现。
type Client interface {
	Login(ctx context.Context) error
	Put(ctx context.Context, remotePath string, body io.Reader, size int64) (*PutResult, error)
	Token() string
}

// OpenListClient 对接 OpenList/AList API。
type OpenListClient struct {
	mu       sync.RWMutex
	baseURL  string
	user     string
	pass     string
	token    string
	httpCli  *http.Client
	endpoint string // 可注入测试用完整 URL 前缀
}

// NewOpenListClient 创建客户端。httpClient 可为 nil（使用默认连接池）。
func NewOpenListClient(baseURL, user, pass string, httpClient *http.Client) *OpenListClient {
	if httpClient == nil {
		httpClient = &http.Client{
			Timeout: 0, // 大文件上传不设总超时，依赖进度与限速
			Transport: &http.Transport{
				MaxIdleConns:        100,
				MaxIdleConnsPerHost: 20,
				IdleConnTimeout:     90 * time.Second,
			},
		}
	}
	// OpenList 的登录和存储请求带凭据，不让重定向将请求转发给别的服务。
	// 复制客户端避免修改调用方共享的 HTTP 配置。
	guarded := *httpClient
	prior := guarded.CheckRedirect
	guarded.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 || len(via) == 0 || req.URL.User != nil || req.URL.Scheme != via[0].URL.Scheme || !strings.EqualFold(req.URL.Host, via[0].URL.Host) {
			return http.ErrUseLastResponse
		}
		if prior != nil {
			return prior(req, via)
		}
		return nil
	}
	return &OpenListClient{
		baseURL: strings.TrimRight(baseURL, "/"),
		user:    user,
		pass:    pass,
		httpCli: &guarded,
	}
}

// SetCredentials 热更新地址与账号（配置变更后调用）。
func (c *OpenListClient) SetCredentials(baseURL, user, pass string) {
	c.mu.Lock()
	baseURL = strings.TrimRight(baseURL, "/")
	if c.baseURL != baseURL || c.user != user || c.pass != pass {
		c.token = ""
	}
	c.baseURL = baseURL
	c.user = user
	c.pass = pass
	c.mu.Unlock()
}

// Bound 将一次文件处理绑定到同一服务和账号，避免热更新后拿新目标写旧凭据。
func (c *OpenListClient) Bound() (client *OpenListClient, server, account string) {
	base, user, _, token := c.snapshot()
	return &OpenListClient{baseURL: base, user: user, token: token, httpCli: c.httpCli}, base, user
}

// Token 返回当前 Bearer Token。
func (c *OpenListClient) Token() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.token
}

func (c *OpenListClient) snapshot() (base, user, pass, token string) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.baseURL, c.user, c.pass, c.token
}

// Login 向 /api/auth/login 换取 Token。
func (c *OpenListClient) Login(ctx context.Context) error {
	base, user, pass, _ := c.snapshot()
	form := url.Values{}
	form.Set("Username", user)
	form.Set("Password", pass)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/api/auth/login",
		strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := c.httpCli.Do(req)
	if err != nil {
		return fmt.Errorf("login request: %w", err)
	}
	defer resp.Body.Close()

	var r struct {
		Code int `json:"code"`
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	if err := decodeResponse(resp.Body, &r); err != nil {
		return fmt.Errorf("login decode: %w", err)
	}
	if resp.StatusCode != http.StatusOK || r.Code != http.StatusOK || r.Data.Token == "" {
		return fmt.Errorf("login failed with http %d code %d", resp.StatusCode, r.Code)
	}
	c.mu.Lock()
	if base != c.baseURL || user != c.user || pass != c.pass {
		c.mu.Unlock()
		return fmt.Errorf("登录期间远端配置已更改")
	}
	c.token = r.Data.Token
	c.mu.Unlock()
	return nil
}

// Put 以 HTTP PUT 上传到 OpenList /api/fs/put。
// body 通常为已包装进度/限速的 Reader；size 写入 Content-Length。
func (c *OpenListClient) Put(ctx context.Context, remotePath string, body io.Reader, size int64) (*PutResult, error) {
	base, _, _, token := c.snapshot()

	req, err := http.NewRequestWithContext(ctx, http.MethodPut, base+"/api/fs/put", body)
	if err != nil {
		return nil, err
	}
	req.ContentLength = size
	req.Header.Set("File-Path", remotePath)
	req.Header.Set("Content-Type", "application/octet-stream")
	if token != "" {
		req.Header.Set("Authorization", token)
	}

	resp, err := c.httpCli.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var r struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	}
	if resp.Request != nil && resp.Request.Method != http.MethodPut {
		return nil, fmt.Errorf("远端上传被重定向，未确认写入")
	}
	if err := decodeResponse(resp.Body, &r); err != nil || r.Code == 0 {
		return nil, fmt.Errorf("远端上传未返回有效业务状态码 (HTTP %d)", resp.StatusCode)
	}
	return &PutResult{HTTPStatus: resp.StatusCode, Code: r.Code, Message: r.Message}, nil
}

// 只接受单个完整 JSON，拒绝截断、超长以及成功对象后拼接错误页面的响应。
func decodeResponse(body io.Reader, target any) error {
	const maxBytes = 1 << 20
	b, err := io.ReadAll(io.LimitReader(body, maxBytes+1))
	if err != nil {
		return err
	}
	if len(b) > maxBytes {
		return fmt.Errorf("远端响应过大")
	}
	return json.Unmarshal(b, target)
}

// PathCheckResult 表示对 OpenList 远端目录的一次探测结果。
type PathCheckResult struct {
	Code            int
	Message         string
	Exists          bool
	StorageNotFound bool
	ObjectNotFound  bool
	Size            int64
	SHA256          string
	IsDir           bool
}

// IsStorageNotFoundMessage 判断 OpenList 报错是否表示挂载存储不存在（典型如 /home 未挂载）。
func IsStorageNotFoundMessage(msg string) bool {
	if msg == "" {
		return false
	}
	lower := strings.ToLower(msg)
	return strings.Contains(lower, "storage not found") ||
		strings.Contains(lower, "failed get storage") ||
		strings.Contains(msg, "找不到存储") ||
		strings.Contains(msg, "未找到存储") ||
		strings.Contains(msg, "获取存储失败")
}

// IsObjectNotFoundMessage 判断 OpenList 报错是否为挂载点下子目录/对象尚不存在。
func IsObjectNotFoundMessage(msg string) bool {
	if msg == "" {
		return false
	}
	lower := strings.ToLower(msg)
	return strings.Contains(lower, "object not found") ||
		strings.Contains(lower, "file not found") ||
		strings.Contains(msg, "找不到对象")
}

// CheckPath 调用 OpenList /api/fs/get 探测远端路径是否存在。
func (c *OpenListClient) CheckPath(ctx context.Context, remotePath string) (*PathCheckResult, error) {
	base, _, _, token := c.snapshot()
	payload, err := json.Marshal(map[string]string{"path": remotePath})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/api/fs/get", bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", token)
	}

	resp, err := c.httpCli.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var r struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Data    struct {
			Size           int64             `json:"size"`
			IsDir          bool              `json:"is_dir"`
			HashInfo       map[string]string `json:"hash_info"`
			LegacyHashInfo string            `json:"hashinfo"`
		} `json:"data"`
	}
	if err := decodeResponse(resp.Body, &r); err != nil || r.Code == 0 {
		return nil, fmt.Errorf("远端路径未返回有效业务状态码 (HTTP %d)", resp.StatusCode)
	}
	if len(r.Data.HashInfo) == 0 && r.Data.LegacyHashInfo != "" {
		var hashes map[string]string
		if json.Unmarshal([]byte(r.Data.LegacyHashInfo), &hashes) == nil {
			r.Data.HashInfo = hashes
		}
	}
	var digest string
	for algorithm, value := range r.Data.HashInfo {
		if strings.EqualFold(strings.ReplaceAll(algorithm, "-", ""), "sha256") {
			digest = value
			break
		}
	}
	res := &PathCheckResult{
		Code:    r.Code,
		Message: r.Message,
		Exists:  resp.StatusCode == http.StatusOK && r.Code == http.StatusOK,
		Size:    r.Data.Size, IsDir: r.Data.IsDir, SHA256: digest,
		StorageNotFound: IsStorageNotFoundMessage(r.Message),
		ObjectNotFound:  IsObjectNotFoundMessage(r.Message),
	}
	return res, nil
}

// VerifyBasePath 校验 OpenList 远端挂载根目录是否可用。
// 若配置为多级子路径（如 /百度网盘/直播归档）且子目录尚未创建，会继续探测首段挂载点 /百度网盘：
// 只要挂载点存在，OpenList 在首次 PUT 上传时会自动创建子目录，因此返回 mountOK=true。
func (c *OpenListClient) VerifyBasePath(ctx context.Context, basePath string) (exists bool, mountOK bool, detail string, err error) {
	cleaned := path.Clean("/" + strings.TrimPrefix(strings.ReplaceAll(strings.TrimSpace(basePath), `\`, "/"), "/"))
	res, err := c.CheckPath(ctx, cleaned)
	if err != nil {
		return false, false, "", err
	}
	if res.Exists {
		return true, true, fmt.Sprintf("远端路径 %s 存在且可访问", cleaned), nil
	}
	if res.StorageNotFound {
		return false, false, fmt.Sprintf("OpenList 未找到存储挂载路径 %s（%s）", cleaned, res.Message), nil
	}
	if res.ObjectNotFound && cleaned != "/" {
		parts := strings.Split(strings.TrimPrefix(cleaned, "/"), "/")
		if len(parts) > 1 {
			mountRoot := "/" + parts[0]
			mres, merr := c.CheckPath(ctx, mountRoot)
			if merr == nil {
				if mres.Exists {
					return false, true, fmt.Sprintf("存储挂载点 %s 存在，子目录 %s 将在首次上传时自动创建", mountRoot, cleaned), nil
				}
				if mres.StorageNotFound {
					return false, false, fmt.Sprintf("OpenList 未找到存储挂载路径 %s（%s）", mountRoot, mres.Message), nil
				}
			}
		}
	}
	return false, false, fmt.Sprintf("校验远端路径 %s 失败（Code: %d, %s）", cleaned, res.Code, res.Message), nil
}
