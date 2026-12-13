package client

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"upload/internal/cryptox"
	"upload/internal/ws"
)

// 握手流程与 web/index.html 的 initSecurity 完全一致：
//
//	GET  /api/v1/sec/pubkey    → {pubkey: PKIX Base64, enabled: 是否开启加密}
//	POST /api/v1/sec/exchange  → 用 RSA-OAEP(SHA-256) 包住本地随机生成的 32 字节 AES-256 密钥，
//	                            换回 session_id；之后的请求体/响应体与 WS 帧都走 AES-256-GCM 信封。
//
// 加解密直接复用 internal/cryptox，与前端、服务端共用同一份实现。

// pubkeyResp GET /api/v1/sec/pubkey 的响应。
type pubkeyResp struct {
	Code int `json:"code"`
	Data struct {
		PubKey  string `json:"pubkey"`
		Enabled bool   `json:"enabled"`
	} `json:"data"`
}

// fetchPubKey 拉取服务端公钥与加密开关。该接口公开，不带令牌也不加密。
func (c *Client) fetchPubKey(ctx context.Context) (pubkeyResp, error) {
	var pub pubkeyResp
	status, resp, err := c.roundTrip(ctx, http.MethodGet, "/api/v1/sec/pubkey", nil, nil, false)
	if err != nil {
		return pub, fmt.Errorf("获取服务端公钥失败: %w", err)
	}
	if status != http.StatusOK {
		return pub, fmt.Errorf("获取服务端公钥失败: %w", c.parseAPIError(status, resp))
	}
	if err := json.Unmarshal(resp, &pub); err != nil || pub.Code != http.StatusOK {
		return pub, fmt.Errorf("获取服务端公钥失败: %w", &errBadResponse{path: "/api/v1/sec/pubkey", err: err})
	}
	return pub, nil
}

// exchange 用 RSA-OAEP 换取会话：本地生成 AES-256 密钥，公钥包住后发给服务端，换回 session_id。
func (c *Client) exchange(ctx context.Context, pub string) (string, []byte, error) {
	der, err := base64.StdEncoding.DecodeString(pub)
	if err != nil {
		return "", nil, fmt.Errorf("解码公钥 Base64 失败: %w", err)
	}
	pubAny, err := x509.ParsePKIXPublicKey(der)
	if err != nil {
		return "", nil, fmt.Errorf("解析 PKIX 公钥失败: %w", err)
	}
	rsaPub, ok := pubAny.(*rsa.PublicKey)
	if !ok {
		return "", nil, errors.New("服务端公钥非 RSA 类型")
	}

	aesKey := make([]byte, 32)
	if _, err := rand.Read(aesKey); err != nil {
		return "", nil, fmt.Errorf("生成 AES-256 密钥失败: %w", err)
	}
	wrapped, err := rsa.EncryptOAEP(sha256.New(), rand.Reader, rsaPub, aesKey, nil)
	if err != nil {
		return "", nil, fmt.Errorf("RSA-OAEP 加密失败: %w", err)
	}

	var exResp struct {
		Code int `json:"code"`
		Data struct {
			SessionID string `json:"session_id"`
		} `json:"data"`
	}
	body, _ := json.Marshal(map[string]string{"enc_key": base64.StdEncoding.EncodeToString(wrapped)})
	status, resp, err := c.roundTrip(ctx, http.MethodPost, "/api/v1/sec/exchange", nil, body, false)
	if err != nil {
		return "", nil, fmt.Errorf("交换会话密钥失败: %w", err)
	}
	if status != http.StatusOK {
		return "", nil, fmt.Errorf("交换会话密钥失败: %w", c.parseAPIError(status, resp))
	}
	if err := json.Unmarshal(resp, &exResp); err != nil || exResp.Code != http.StatusOK || exResp.Data.SessionID == "" {
		return "", nil, fmt.Errorf("交换会话密钥失败: %w", &errBadResponse{path: "/api/v1/sec/exchange", err: err})
	}
	return exResp.Data.SessionID, aesKey, nil
}

// Handshake 探测服务端是否开启加密；开启则重新做一次 RSA-OAEP 换钥并缓存 sessionID + aesKey。
//
// 多个 goroutine 同时发现会话失效时，只有第一个真正握手：后来者等锁期间发现状态已被更新，
// 直接用新会话重试，不会再去挤占服务端的会话池。
func (c *Client) Handshake(ctx context.Context) error {
	_, _, _, _, _, gen := c.secSnapshot()

	c.hsMu.Lock()
	defer c.hsMu.Unlock()
	if _, _, _, _, _, cur := c.secSnapshot(); cur != gen {
		return nil
	}
	pub, err := c.fetchPubKey(ctx)
	if err != nil {
		return err
	}
	if !pub.Data.Enabled {
		c.publish(false, "", nil)
		return nil
	}
	sessionID, aesKey, err := c.exchange(ctx, pub.Data.PubKey)
	if err != nil {
		return err
	}
	c.publish(true, sessionID, aesKey)
	return nil
}

// RefreshSecurity 重新确认服务端的加密开关。开关没变就沿用现有会话，只有从明文切到加密、
// 或手里还没有会话时才真正换钥。
func (c *Client) RefreshSecurity(ctx context.Context) error {
	_, _, _, _, at, _ := c.secSnapshot()

	c.hsMu.Lock()
	defer c.hsMu.Unlock()
	if _, _, _, _, cur, _ := c.secSnapshot(); !cur.Equal(at) {
		return nil // 等锁期间已被其他协程刷新
	}
	pub, err := c.fetchPubKey(ctx)
	if err != nil {
		return err
	}
	_, encOn, sid, key, _, _ := c.secSnapshot()
	switch {
	case !pub.Data.Enabled:
		sid, key = "", nil
	case pub.Data.Enabled != encOn || sid == "" || len(key) == 0:
		if sid, key, err = c.exchange(ctx, pub.Data.PubKey); err != nil {
			return err
		}
	}
	c.publish(pub.Data.Enabled, sid, key)
	return nil
}

// —— WebSocket 帧的加解密 ——

// wsFrame 一条 WS 帧的线格式。Payload 保留原始 JSON，由订阅方按事件类型各自解析。
type wsFrame struct {
	Type    string          `json:"type"`
	Payload json.RawMessage `json:"payload"`
}

// encodeWS 把一条 WS 消息序列化；加密时包成信封。
func (c *Client) encodeWS(msg ws.Message) ([]byte, error) {
	raw, err := json.Marshal(msg)
	if err != nil {
		return nil, err
	}
	if !c.Encrypted() {
		return raw, nil
	}
	_, _, _, key, _, _ := c.secSnapshot()
	enc, err := cryptox.Encrypt(raw, key)
	if err != nil {
		return nil, err
	}
	return json.Marshal(cryptox.Envelope{Encrypted: enc})
}

// decodeWS 解析一条 WS 帧；解不开说明服务端中途切换了加密开关。
func (c *Client) decodeWS(data []byte) (wsFrame, error) {
	var msg wsFrame
	plain := data
	if c.Encrypted() {
		var env cryptox.Envelope
		if err := json.Unmarshal(data, &env); err != nil || env.Encrypted == "" {
			return msg, errStaleSecurity
		}
		_, _, _, key, _, _ := c.secSnapshot()
		dec, err := cryptox.Decrypt(env.Encrypted, key)
		if err != nil {
			return msg, errStaleSecurity
		}
		plain = dec
	}
	err := json.Unmarshal(plain, &msg)
	return msg, err
}
