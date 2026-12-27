package aitools

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sync"
	"time"
)

type pendingConfirmation struct {
	Token     string
	KeyID     string
	Action    string
	ArgsHash  string
	ExpiresAt time.Time
}

// ConfirmStore 管理高危动作的两阶段口头确认码（短效、绑定调用者与参数摘要、一次性消费）。
type ConfirmStore struct {
	mu    sync.Mutex
	items map[string]pendingConfirmation
}

// NewConfirmStore 创建确认码存储。
func NewConfirmStore() *ConfirmStore {
	return &ConfirmStore{items: make(map[string]pendingConfirmation)}
}

// Issue 签发一个新的短效确认码。
func (s *ConfirmStore) Issue(keyID, action, argsHash string, ttl time.Duration) (string, error) {
	if ttl <= 0 {
		ttl = 180 * time.Second
	}
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	token := "cfm_" + hex.EncodeToString(b)

	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneLocked()
	s.items[token] = pendingConfirmation{
		Token:     token,
		KeyID:     keyID,
		Action:    action,
		ArgsHash:  argsHash,
		ExpiresAt: time.Now().Add(ttl),
	}
	return token, nil
}

// Consume 校验并一次性消费确认码（必须匹配同一个 Key、同一个 Action 和同一份参数摘要）。
func (s *ConfirmStore) Consume(token, keyID, action, argsHash string) error {
	if token == "" {
		return fmt.Errorf("缺少 confirm_token")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneLocked()
	item, ok := s.items[token]
	if !ok {
		return fmt.Errorf("确认码无效或已过期，请重新发起操作获取新确认码")
	}
	if item.KeyID != keyID || item.Action != action || item.ArgsHash != argsHash {
		return fmt.Errorf("确认码与当前操作或参数不匹配，已拒绝执行")
	}
	delete(s.items, token)
	return nil
}

func (s *ConfirmStore) pruneLocked() {
	now := time.Now()
	for k, v := range s.items {
		if now.After(v.ExpiresAt) {
			delete(s.items, k)
		}
	}
}

func hashNormalizedArgs(action string, canonical []byte) string {
	sum := sha256.Sum256(append([]byte(action+"\x00"), canonical...))
	return hex.EncodeToString(sum[:16])
}
