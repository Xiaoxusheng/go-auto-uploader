package ratelimit

import (
	"sync"
	"testing"
	"time"
)

func TestSelectDayNight(t *testing.T) {
	t.Parallel()
	day := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	night := time.Date(2026, 1, 1, 3, 0, 0, 0, time.UTC)
	if Select(20, 80, day) != 20 {
		t.Fatal("daytime should use dayRate")
	}
	if Select(20, 80, night) != 80 {
		t.Fatal("night should use nightRate")
	}
	edge := time.Date(2026, 1, 1, 23, 0, 0, 0, time.UTC)
	if Select(20, 80, edge) != 80 {
		t.Fatal("23:00 is night")
	}
}

func TestLimiterNoRateIsNoop(t *testing.T) {
	var l Limiter
	start := time.Now()
	l.Wait(8<<20, 0)
	if d := time.Since(start); d > 20*time.Millisecond {
		t.Fatalf("rate=0 应立即返回，实际耗时 %v", d)
	}
}

func TestLimiterThrottlesSingleReader(t *testing.T) {
	var l Limiter
	const rate = 4 << 20 // 4 MB/s
	start := time.Now()
	l.Wait(1<<20, rate) // 1 MB
	elapsed := time.Since(start)

	want := 250 * time.Millisecond
	if elapsed < want*3/4 {
		t.Fatalf("限速未生效：1MB@4MB/s 耗时 %v，期望约 %v", elapsed, want)
	}
	if elapsed > want*3 {
		t.Fatalf("限速过慢：耗时 %v，期望约 %v", elapsed, want)
	}
}

// 并发上传必须共用同一份配额：4 路各 256KB 合计 1MB@4MB/s 应约 250ms，
// 若退化成逐连接限速（每连接 4MB/s），并发只需约 62ms。
func TestLimiterSharedAcrossConcurrentReaders(t *testing.T) {
	var l Limiter
	const rate = 4 << 20
	const chunk = 256 << 10
	const workers = 4

	start := time.Now()
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			l.Wait(chunk, rate)
		}()
	}
	wg.Wait()
	elapsed := time.Since(start)

	total := time.Duration(workers*chunk) * time.Second / rate
	if elapsed < total/2 {
		t.Fatalf("并发未共享配额：耗时 %v，期望约 %v", elapsed, total)
	}
	if elapsed > total*3 {
		t.Fatalf("限速过慢：耗时 %v，期望约 %v", elapsed, total)
	}
}

// 速率下调时，之前积累的令牌不能被一次性放行（burst 上限按新速率收敛）。
func TestLimiterRateDropClampsBurst(t *testing.T) {
	var l Limiter
	l.Wait(1, 100<<20) // 100MB/s 记一次账
	time.Sleep(50 * time.Millisecond)

	start := time.Now()
	l.Wait(3<<20, 2<<20) // 降到 2MB/s 后要 3MB
	elapsed := time.Since(start)

	if elapsed < 200*time.Millisecond {
		t.Fatalf("降速后突发未被抑制：耗时 %v，期望约 500ms", elapsed)
	}
}
