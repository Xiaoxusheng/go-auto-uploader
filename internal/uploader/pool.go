package uploader

import (
	"context"
	"log"
	"path/filepath"
	"sync"
	"time"
)

// Handler 处理单个路径（上传主流程）。
type Handler func(ctx context.Context, path string)

// WorkerPool 动态调整并发的 Worker 池，生命周期挂在 ctx 上。
type WorkerPool struct {
	q      *Queue
	handle Handler
	paused func() bool
	wg     sync.WaitGroup

	mu         sync.Mutex
	slot       *sync.Cond
	workers    int
	nextID     int
	desired    int
	active     int
	poll       context.Context
	cancelPoll context.CancelFunc
	watchOnce  bool
}

// NewWorkerPool 创建池。paused 返回 true 时 Worker 丢弃任务不执行。
func NewWorkerPool(q *Queue, handle Handler, paused func() bool) *WorkerPool {
	if paused == nil {
		paused = func() bool { return false }
	}
	p := &WorkerPool{q: q, handle: handle, paused: paused}
	p.slot = sync.NewCond(&p.mu)
	return p
}

// Start 启动管理循环：按 desired 动态增减 Worker，直至 ctx 取消。
// desiredFn 每次巡检读取期望 Worker 数。
func (p *WorkerPool) Start(ctx context.Context, desiredFn func() int) {
	go func() {
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		p.ensure(ctx, desiredFn())
		for {
			select {
			case <-ctx.Done():
				p.wg.Wait()
				return
			case <-ticker.C:
				p.ensure(ctx, desiredFn())
			}
		}
	}()
}

func (p *WorkerPool) ensure(ctx context.Context, desired int) {
	if desired < 1 {
		desired = 1
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if ctx.Err() != nil || desired == p.desired {
		return
	}
	// 只唤醒阻塞在出队的 worker，已经开始的传输继续使用原始 ctx。
	if desired < p.desired {
		p.cancelPoll()
	}
	if p.poll == nil || desired < p.desired {
		p.poll, p.cancelPoll = context.WithCancel(ctx)
	}
	if !p.watchOnce {
		p.watchOnce = true
		context.AfterFunc(ctx, func() {
			p.mu.Lock()
			p.slot.Broadcast()
			p.mu.Unlock()
		})
	}
	p.desired = desired
	p.slot.Broadcast()
	for p.workers < desired {
		p.workers++
		p.nextID++
		p.wg.Add(1)
		go p.loop(ctx, p.nextID)
	}
}

func (p *WorkerPool) loop(ctx context.Context, id int) {
	defer p.wg.Done()
	for {
		p.mu.Lock()
		if ctx.Err() != nil || p.workers > p.desired {
			p.workers--
			p.mu.Unlock()
			return
		}
		poll := p.poll
		p.mu.Unlock()
		path, ok := p.q.Dequeue(poll)
		if !ok {
			continue
		}
		// 缩容唤醒与通道可读可能同时发生，取到任务后再确认名额，避免丢任务或超限。
		p.mu.Lock()
		for p.active >= p.desired && ctx.Err() == nil {
			p.slot.Wait()
		}
		p.active++
		p.mu.Unlock()
		if ctx.Err() != nil || p.paused() {
			p.q.Drop(path)
		} else {
			start := time.Now()
			p.handle(ctx, path)
			log.Printf("[UPLOAD][DONE][W%d] 文件:%s 耗时:%s", id, filepath.Base(path), time.Since(start).Truncate(time.Millisecond))
			p.q.Done(path)
		}
		p.mu.Lock()
		p.active--
		p.slot.Signal()
		p.mu.Unlock()
	}
}

// Active 当前执行中的 Worker 数。
func (p *WorkerPool) Active() int64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	return int64(p.active)
}

// Workers 当前存活 Worker 数。
func (p *WorkerPool) Workers() int32 {
	p.mu.Lock()
	defer p.mu.Unlock()
	return int32(p.workers)
}
