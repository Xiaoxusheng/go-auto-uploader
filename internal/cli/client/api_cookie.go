package client

import (
	"context"
	"fmt"

	"upload/internal/config"
)

// CookiePlatforms 内置引擎支持 Cookie 的平台，顺序即展示顺序。
var CookiePlatforms = []string{"douyin", "kuaishou", "soop", "bilibili", "twitch"}

// PlatformLabel 平台的展示名。
func PlatformLabel(platform string) string {
	switch platform {
	case "douyin":
		return "抖音"
	case "kuaishou":
		return "快手"
	case "soop":
		return "SOOP"
	case "bilibili":
		return "B站"
	case "twitch":
		return "Twitch"
	}
	return platform
}

// ValidCookiePlatform 平台名是否合法。
func ValidCookiePlatform(platform string) bool {
	for _, p := range CookiePlatforms {
		if p == platform {
			return true
		}
	}
	return false
}

// BuiltinCookies 内置五平台 Cookie（明文，展示时必须脱敏）。
func (c *Client) BuiltinCookies(ctx context.Context) (config.BuiltinCookies, error) {
	var ck config.BuiltinCookies
	if err := c.Get(ctx, "/api/v1/builtin_recorder/cookies", nil, &ck); err != nil {
		return ck, err
	}
	return ck, nil
}

// PutBuiltinCookies 写回内置五平台 Cookie。
//
// 服务端是五个平台整体替换：没提交的平台会被清空，调用方必须先 GET 合并其余平台再 POST。
func (c *Client) PutBuiltinCookies(ctx context.Context, ck config.BuiltinCookies) error {
	return c.Post(ctx, "/api/v1/builtin_recorder/cookies", ck, nil)
}

// CookieHealth 各平台 Cookie 健康状态，键为平台名（Douyin / Kuaishou / Soop / Bilibili / Twitch）。
// 未配置 Cookie 的平台不出现在结果里。
func (c *Client) CookieHealth(ctx context.Context) (map[string]CookieHealth, error) {
	var health map[string]CookieHealth
	if err := c.Get(ctx, "/api/v1/builtin_recorder/cookies/health", nil, &health); err != nil {
		return nil, err
	}
	return health, nil
}

// ExtCookieKeys 外置 config.ini 里可读写的 Cookie 与路径键。
var ExtCookieKeys = []string{"douyin", "kuaishou", "sooplive", "liveSavePath"}

// ExtCookies 外置引擎 config.ini 里的 Cookie 与落盘路径。
func (c *Client) ExtCookies(ctx context.Context) (map[string]string, error) {
	var m map[string]string
	if err := c.Get(ctx, "/api/v1/cookies", nil, &m); err != nil {
		return nil, err
	}
	return m, nil
}

// PutExtCookies 写回外置 config.ini 的 Cookie 与落盘路径。
//
// 服务端用请求里的值整体覆盖这四个键，缺的键会被写成空；调用方必须先 GET 合并再 PUT。
func (c *Client) PutExtCookies(ctx context.Context, m map[string]string) error {
	for _, k := range ExtCookieKeys {
		if _, ok := m[k]; !ok {
			return fmt.Errorf("写回外置 Cookie 缺少键 %q（必须先 GET 合并，否则会把该项清空）", k)
		}
	}
	return c.Put(ctx, "/api/v1/cookies", m, nil)
}
