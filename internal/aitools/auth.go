package aitools

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"strings"
	"sync"
	"time"

	"upload/internal/config"
)

const keyPrefixTag = "uai_"

// KeyManager 管理 AI 独立 API Key 的签发、验权、限流与生命周期。
type KeyManager struct {
	store *config.Store

	rateMu      sync.Mutex
	rateWindows map[string]*minuteWindow

	lastUsedMu sync.Mutex
	lastUsedAt map[string]time.Time
}

type minuteWindow struct {
	windowStart time.Time
	count       int
}

// NewKeyManager 创建基于 config.Store 的 AI 密钥管理器。
func NewKeyManager(store *config.Store) *KeyManager {
	return &KeyManager{
		store:       store,
		rateWindows: make(map[string]*minuteWindow),
		lastUsedAt:  make(map[string]time.Time),
	}
}

// CreateKeyInput 创建 AI API Key 的入参。
type CreateKeyInput struct {
	Name                         string `json:"name"`
	Scope                        Scope  `json:"scope"`
	RequireConfirmForDestructive *bool  `json:"require_confirm_for_destructive,omitempty"`
	RateLimitPerMin              int    `json:"rate_limit_per_min,omitempty"`
	ExpiresInDays                int    `json:"expires_in_days,omitempty"` // 0 = 永不过期
}

// CreateKeyOutput 签发成功回执：PlaintextKey 仅本次展示，服务端绝不落明文。
type CreateKeyOutput struct {
	Key          config.AIAPIKey `json:"key"`
	PlaintextKey string          `json:"plaintext_key"`
}

// UpdateKeyInput 更新既有 AI API Key 配置（局部 Patch）。
type UpdateKeyInput struct {
	Name                         *string `json:"name,omitempty"`
	Scope                        *Scope  `json:"scope,omitempty"`
	RequireConfirmForDestructive *bool   `json:"require_confirm_for_destructive,omitempty"`
	RateLimitPerMin              *int    `json:"rate_limit_per_min,omitempty"`
	Enabled                      *bool   `json:"enabled,omitempty"`
}

func hashAPIKey(plain string) string {
	sum := sha256.Sum256([]byte(plain))
	return "sha256:" + hex.EncodeToString(sum[:])
}

func randomHex(nBytes int) (string, error) {
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// CreateKey 生成新 AI API Key 并原子落盘。
func (m *KeyManager) CreateKey(in CreateKeyInput) (*CreateKeyOutput, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return nil, fmt.Errorf("Key 名称不能为空")
	}
	scope := in.Scope
	if scope == "" {
		scope = ScopeOperate
	}
	if ScopeLevel(scope) == 0 {
		return nil, fmt.Errorf("无效权限范围 %q（可用: read / operate / admin）", scope)
	}
	rate := in.RateLimitPerMin
	if rate <= 0 {
		rate = 120
	}
	reqConfirm := true
	if in.RequireConfirmForDestructive != nil {
		reqConfirm = *in.RequireConfirmForDestructive
	}

	rawSecret, err := randomHex(24)
	if err != nil {
		return nil, fmt.Errorf("生成随机密钥失败: %w", err)
	}
	idRand, err := randomHex(6)
	if err != nil {
		return nil, fmt.Errorf("生成密钥 ID 失败: %w", err)
	}
	plain := keyPrefixTag + rawSecret
	now := time.Now()
	expiresAt := ""
	if in.ExpiresInDays > 0 {
		expiresAt = now.AddDate(0, 0, in.ExpiresInDays).Format(time.RFC3339)
	}

	item := config.AIAPIKey{
		ID:                           "key_" + idRand,
		Name:                         name,
		KeyHash:                      hashAPIKey(plain),
		KeyPrefix:                    plain[:12] + "...",
		Scope:                        string(scope),
		RequireConfirmForDestructive: reqConfirm,
		RateLimitPerMin:              rate,
		Enabled:                      true,
		CreatedAt:                    now.Format(time.RFC3339),
		ExpiresAt:                    expiresAt,
	}

	if err := m.store.UpdateAndSave(func(c *config.Config) {
		c.AI.APIKeys = append(c.AI.APIKeys, item)
	}); err != nil {
		return nil, fmt.Errorf("保存 AI Key 失败: %w", err)
	}

	sanitized := item
	sanitized.KeyHash = ""
	return &CreateKeyOutput{Key: sanitized, PlaintextKey: plain}, nil
}

// ListKeys 列出所有已签发的 AI API Key（剥离 KeyHash，合入实时 LastUsedAt）。
func (m *KeyManager) ListKeys() []config.AIAPIKey {
	cfg := m.store.Get()
	out := make([]config.AIAPIKey, 0, len(cfg.AI.APIKeys))
	m.lastUsedMu.Lock()
	defer m.lastUsedMu.Unlock()
	for _, k := range cfg.AI.APIKeys {
		k.KeyHash = ""
		if t, ok := m.lastUsedAt[k.ID]; ok {
			k.LastUsedAt = t.Format(time.RFC3339)
		}
		out = append(out, k)
	}
	return out
}

// UpdateKey 修改指定 Key 属性（启停、Scope、确认闸、限流、名称）。
func (m *KeyManager) UpdateKey(id string, in UpdateKeyInput) (*config.AIAPIKey, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, fmt.Errorf("Key ID 不能为空")
	}
	var updated *config.AIAPIKey
	var notFound bool
	var invalidErr error
	err := m.store.UpdateAndSave(func(c *config.Config) {
		for i := range c.AI.APIKeys {
			if c.AI.APIKeys[i].ID != id {
				continue
			}
			if in.Name != nil && strings.TrimSpace(*in.Name) != "" {
				c.AI.APIKeys[i].Name = strings.TrimSpace(*in.Name)
			}
			if in.Scope != nil {
				if ScopeLevel(*in.Scope) == 0 {
					invalidErr = fmt.Errorf("无效权限范围 %q", *in.Scope)
					return
				}
				c.AI.APIKeys[i].Scope = string(*in.Scope)
			}
			if in.RequireConfirmForDestructive != nil {
				c.AI.APIKeys[i].RequireConfirmForDestructive = *in.RequireConfirmForDestructive
			}
			if in.RateLimitPerMin != nil && *in.RateLimitPerMin > 0 {
				c.AI.APIKeys[i].RateLimitPerMin = *in.RateLimitPerMin
			}
			if in.Enabled != nil {
				c.AI.APIKeys[i].Enabled = *in.Enabled
			}
			cp := c.AI.APIKeys[i]
			cp.KeyHash = ""
			updated = &cp
			return
		}
		notFound = true
	})
	if invalidErr != nil {
		return nil, invalidErr
	}
	if notFound {
		return nil, fmt.Errorf("未找到 Key: %s", id)
	}
	if err != nil {
		return nil, err
	}
	return updated, nil
}

// DeleteKey 彻底吊销并删除指定 Key。
func (m *KeyManager) DeleteKey(id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return fmt.Errorf("Key ID 不能为空")
	}
	found := false
	err := m.store.UpdateAndSave(func(c *config.Config) {
		next := make([]config.AIAPIKey, 0, len(c.AI.APIKeys))
		for _, k := range c.AI.APIKeys {
			if k.ID == id {
				found = true
				continue
			}
			next = append(next, k)
		}
		c.AI.APIKeys = next
	})
	if !found {
		return fmt.Errorf("未找到 Key: %s", id)
	}
	return err
}

// Authenticate 校验 Bearer AI Key，通过后返回调用者身份与每分钟限流上限。
func (m *KeyManager) Authenticate(rawToken, source string) (Caller, int, error) {
	rawToken = strings.TrimSpace(rawToken)
	if !strings.HasPrefix(rawToken, keyPrefixTag) {
		return Caller{}, 0, fmt.Errorf("非 AI API Key 格式")
	}
	targetHash := hashAPIKey(rawToken)
	keys := m.store.Get().AI.APIKeys
	for _, k := range keys {
		if subtle.ConstantTimeCompare([]byte(k.KeyHash), []byte(targetHash)) != 1 {
			continue
		}
		if !k.Enabled {
			return Caller{}, 0, fmt.Errorf("该 AI API Key 已被禁用")
		}
		if k.ExpiresAt != "" {
			if exp, err := time.Parse(time.RFC3339, k.ExpiresAt); err == nil && time.Now().After(exp) {
				return Caller{}, 0, fmt.Errorf("该 AI API Key 已过期")
			}
		}
		m.lastUsedMu.Lock()
		m.lastUsedAt[k.ID] = time.Now()
		m.lastUsedMu.Unlock()
		return Caller{
			KeyID:                        k.ID,
			KeyName:                      k.Name,
			Scope:                        Scope(k.Scope),
			Source:                       source,
			RequireConfirmForDestructive: k.RequireConfirmForDestructive,
		}, k.RateLimitPerMin, nil
	}
	return Caller{}, 0, fmt.Errorf("无效的 AI API Key")
}

// AllowRate 按每把 Key 执行固定 1 分钟滑动窗口限流。
func (m *KeyManager) AllowRate(keyID string, limitPerMin int) bool {
	if limitPerMin <= 0 {
		return true
	}
	now := time.Now()
	m.rateMu.Lock()
	defer m.rateMu.Unlock()
	w, ok := m.rateWindows[keyID]
	if !ok || now.Sub(w.windowStart) >= time.Minute {
		m.rateWindows[keyID] = &minuteWindow{windowStart: now, count: 1}
		return true
	}
	if w.count >= limitPerMin {
		return false
	}
	w.count++
	return true
}
