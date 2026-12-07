// Package ratelimit 提供按日/夜时段切换的上传限速（单位 MB/s），
// 以及全服务共享的令牌桶（多连接合计不超过设定速率）。
package ratelimit

import (
	"sync"
	"time"
)

// DayWindow 是白班限速时段 [Start, End) 小时。
const (
	DayStartHour = 8
	DayEndHour   = 23
)

// Select 根据当前小时选择限速值（MB/s）。
func Select(dayRate, nightRate int, now time.Time) int {
	h := now.Hour()
	if h >= DayStartHour && h < DayEndHour {
		return dayRate
	}
	return nightRate
}

// Limiter 是全服务共享的令牌桶：所有上传连接按字节排队，
// 合计速率不超过当前设定值。速率是「整个进程的总配额」，
// 不像逐连接限速那样随并发数成倍放大。
//
// 等待采用预支式：调用方在锁内扣减令牌并立刻算出自己该等多久，
// 各自 sleep，不会出现多个 goroutine 同时醒来抢配额。
type Limiter struct {
	mu     sync.Mutex
	rate   int64   // 当前速率，bytes/s；0 表示不限速
	tokens float64 // 可用令牌，负值表示已被排队任务预支
	last   time.Time
}

// Wait 阻塞 n 字节对应的配额。rate 为当前速率（bytes/s），<=0 时立即返回。
func (l *Limiter) Wait(n int, rate int64) {
	if n <= 0 || rate <= 0 {
		return
	}

	now := time.Now()
	l.mu.Lock()
	if l.last.IsZero() {
		l.last = now
	}
	// 先按旧速率结算空闲期间累积的令牌，再切换到新速率。
	if l.rate > 0 {
		l.tokens += now.Sub(l.last).Seconds() * float64(l.rate)
	}
	l.rate = rate
	l.last = now
	// 上限为 1 秒的量：避免长时间空闲或速率下调后一次性突发。
	if burst := float64(rate); l.tokens > burst {
		l.tokens = burst
	}

	l.tokens -= float64(n)
	var wait time.Duration
	if l.tokens < 0 {
		wait = time.Duration(-l.tokens / float64(rate) * float64(time.Second))
	}
	l.mu.Unlock()

	if wait > 0 {
		time.Sleep(wait)
	}
}

// shared 是全服务共用的上传配额桶。
var shared Limiter

// WaitShared 用全局共享桶等待 n 字节配额，rate 为当前速率（bytes/s）。
// 并发上传时各连接共享同一份配额，合计不超过 rate。
func WaitShared(n int, rate int64) {
	shared.Wait(n, rate)
}
