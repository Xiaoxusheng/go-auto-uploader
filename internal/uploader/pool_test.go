package uploader

import (
	"context"
	"strconv"
	"sync/atomic"
	"testing"
	"time"
)

func TestWorkerPoolShrinkPreservesWork(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	q := NewQueue(10)
	entered := make(chan string, 10)
	gate := make(chan struct{})
	p := NewWorkerPool(q, func(ctx context.Context, path string) {
		entered <- path
		select {
		case <-gate:
		case <-ctx.Done():
		}
	}, nil)
	defer func() { cancel(); p.wg.Wait() }()
	waitForTask := func() string {
		t.Helper()
		select {
		case path := <-entered:
			return path
		case <-time.After(3 * time.Second):
			t.Fatal("worker 未收到任务")
			return ""
		}
	}
	waitForSize := func(size int32) {
		t.Helper()
		deadline := time.Now().Add(time.Second)
		for p.Workers() != size && time.Now().Before(deadline) {
			time.Sleep(time.Millisecond)
		}
		if got := p.Workers(); got != size {
			t.Fatalf("workers = %d, want %d", got, size)
		}
	}
	p.ensure(ctx, 4)
	p.ensure(ctx, 1)
	waitForSize(1)
	p.ensure(ctx, 3)
	for i := 0; i < 6; i++ {
		q.Enqueue(strconv.Itoa(i))
	}
	seen := make(map[string]bool)
	for range 3 {
		seen[waitForTask()] = true
	}
	p.ensure(ctx, 1)
	// 缩容不取消正在执行的 3 个任务，但未回落到新上限前不能开始第 4 个。
	gate <- struct{}{}
	gate <- struct{}{}
	waitForSize(1)
	if got := q.Pending(); got != 3 {
		t.Fatalf("缩容期间提前领取了排队任务，pending = %d", got)
	}
	close(gate)
	for range 3 {
		seen[waitForTask()] = true
	}
	if len(seen) != 6 {
		t.Fatalf("任务重复或丢失: %v", seen)
	}
}

func TestQueueEnqueueDedup(t *testing.T) {
	q := NewQueue(10)
	if !q.Enqueue("/a") {
		t.Fatal("first enqueue should succeed")
	}
	if q.Enqueue("/a") {
		t.Fatal("dup should fail")
	}
	if !q.Contains("/a") {
		t.Fatal("should contain")
	}
	p, ok := q.Dequeue(context.Background())
	if !ok || p != "/a" {
		t.Fatalf("dequeue %v %v", p, ok)
	}
	q.Done("/a")
	if q.Contains("/a") {
		t.Fatal("after Done should not contain")
	}
}

func TestQueueFull(t *testing.T) {
	q := NewQueue(1)
	if !q.Enqueue("/x") {
		t.Fatal("first ok")
	}
	if q.Enqueue("/y") {
		t.Fatal("full should reject")
	}
	if q.Contains("/y") {
		t.Fatal("rejected path must not stay marked")
	}
}

// 暂停时 Worker 取到任务会 Drop：pending 已在 Dequeue 减过，
// Drop 不能再减，否则计数变负并污染控制台「等待任务」。
func TestQueueDropDoesNotDoubleDecrement(t *testing.T) {
	q := NewQueue(10)
	if !q.Enqueue("/a") {
		t.Fatal("enqueue failed")
	}
	if got := q.Pending(); got != 1 {
		t.Fatalf("pending after enqueue = %d, want 1", got)
	}
	p, ok := q.Dequeue(context.Background())
	if !ok || p != "/a" {
		t.Fatalf("dequeue = %q,%v", p, ok)
	}
	q.Drop(p)
	if got := q.Pending(); got != 0 {
		t.Fatalf("pending after drop = %d, want 0（Drop 重复扣减）", got)
	}
	if q.Contains(p) {
		t.Fatal("dropped path should be unmarked")
	}
}

func TestWorkerPoolProcesses(t *testing.T) {
	q := NewQueue(100)
	var n int64
	pool := NewWorkerPool(q, func(ctx context.Context, path string) {
		atomic.AddInt64(&n, 1)
	}, nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	pool.Start(ctx, func() int { return 2 })

	for i := 0; i < 20; i++ {
		if !q.Enqueue(string(rune('a'+i%26)) + string(rune('0'+i/26))) {
			// unlikely collision
		}
	}
	// more unique paths
	for i := 0; i < 20; i++ {
		q.Enqueue("/f" + string(rune('0'+i)))
	}

	deadline := time.After(3 * time.Second)
	for atomic.LoadInt64(&n) < 20 {
		select {
		case <-deadline:
			t.Fatalf("processed %d want >=20", n)
		default:
			time.Sleep(10 * time.Millisecond)
		}
	}
	cancel()
}

func TestWorkerPoolDropWhenPaused(t *testing.T) {
	q := NewQueue(10)
	var ran int64
	paused := int32(1)
	pool := NewWorkerPool(q, func(ctx context.Context, path string) {
		atomic.AddInt64(&ran, 1)
	}, func() bool { return atomic.LoadInt32(&paused) == 1 })
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	pool.Start(ctx, func() int { return 1 })
	q.Enqueue("/p")
	time.Sleep(200 * time.Millisecond)
	if atomic.LoadInt64(&ran) != 0 {
		t.Fatal("paused pool should not handle")
	}
	if q.Contains("/p") {
		t.Fatal("dropped task should clear enqueued mark")
	}
}
