package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"upload/internal/config"
	"upload/internal/uploader"
)

func resetQueueStateForTest(t *testing.T) {
	t.Helper()
	clearAll := func() {
		uploadQueueMu.Lock()
		defer uploadQueueMu.Unlock()
		LiveTasks.Clear()
		QueueUploading.Clear()
		QueueSuccess.Clear()
		QueueFail.Clear()
		QueueRetrying.Clear()
		atomic.StoreInt64(&QueueUploadingCount, 0)
		atomic.StoreInt64(&QueueSuccessCount, 0)
		atomic.StoreInt64(&QueueFailCount, 0)
		atomic.StoreInt64(&QueueRetryingCount, 0)
		atomic.StoreInt64(&QueueCount, 0)
	}
	clearAll()
	t.Cleanup(clearAll)
}

// 覆盖审查项 #11：并行清空队列、注册/结束任务与清理失败记录时，无竞态崩溃、计数非负且与 map 严格一致。
func TestUploadQueueConcurrentClearAndMutations(t *testing.T) {
	resetQueueStateForTest(t)

	const workers = 6
	const perWorker = 40
	var wg sync.WaitGroup

	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; i < perWorker; i++ {
				task := &Task{
					ID:     fmt.Sprintf("w%d-t%d", id, i),
					Path:   fmt.Sprintf("/tmp/video-%d.mp4", i%5),
					Status: "uploading",
				}
				registerUploadTask(task)
				switch i % 3 {
				case 0:
					finishUploadTask(task, "success", "")
				case 1:
					finishUploadTask(task, "failed", "mock error")
				default:
					finishUploadTask(task, "canceled", "")
				}
				if i%7 == 0 {
					CleanupFailedTasksByPath(task.Path)
				}
				counts := UploadQueueCounts()
				for k, v := range counts {
					if v.(int64) < 0 {
						t.Errorf("negative queue count %s=%d", k, v.(int64))
					}
				}
			}
		}(w)
	}

	for c := 0; c < 3; c++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 30; i++ {
				ClearUploadQueue("fail", nil)
				ClearUploadQueue("success", nil)
				_ = UploadQueueCounts()
			}
		}()
	}

	wg.Wait()

	// 验证最终 map 元素数与对外计数一致。
	countMap := func(m *sync.Map) int64 {
		var n int64
		m.Range(func(_, _ any) bool { n++; return true })
		return n
	}
	got := UploadQueueCounts()
	if got["uploading"].(int64) != countMap(&QueueUploading) ||
		got["success"].(int64) != countMap(&QueueSuccess) ||
		got["failed"].(int64) != countMap(&QueueFail) {
		t.Fatalf("queue counts mismatch map lengths: counts=%v maps=(up=%d ok=%d fail=%d)",
			got, countMap(&QueueUploading), countMap(&QueueSuccess), countMap(&QueueFail))
	}

	// 验证过期快照（版本变化）禁止清空队列（#05 + #11）。
	t1 := &Task{ID: "snap-1", Path: "/tmp/s1.mp4", Status: "uploading"}
	registerUploadTask(t1)
	finishUploadTask(t1, "failed", "err1")
	snap := SnapshotUploadQueue("fail")
	if snap.Count != countMap(&QueueFail) || snap.Count < 1 {
		t.Fatalf("unexpected fail snapshot: %+v", snap)
	}
	t2 := &Task{ID: "snap-2", Path: "/tmp/s2.mp4", Status: "uploading"}
	registerUploadTask(t2)
	finishUploadTask(t2, "failed", "err2")
	if ClearUploadQueue("fail", &snap) {
		t.Fatal("ClearUploadQueue succeeded with stale snapshot")
	}
	fresh := SnapshotUploadQueue("fail")
	if !ClearUploadQueue("fail", &fresh) {
		t.Fatal("ClearUploadQueue failed with fresh snapshot")
	}
	if UploadQueueCounts()["failed"].(int64) != 0 || countMap(&QueueFail) != 0 {
		t.Fatalf("fail queue not empty after clear: counts=%v", UploadQueueCounts())
	}
}

// 覆盖审查项 #14：PauseScanning 只暂停新任务调度、不取消在途上传；SetRunning(false) 才取消在途上传。
func TestPauseScanningPreservesInFlightWhileStopCancels(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "inflight.mp4")
	if err := os.WriteFile(path, []byte("video"), 0o600); err != nil {
		t.Fatal(err)
	}

	prevCfg, prevPipeline, prevRunning := CfgStore, Pipeline, IsRunning()
	prevCtx, prevCancel := uploadCtx, cancelUploads
	uploadCtx, cancelUploads = context.WithCancel(t.Context())
	defer func() {
		CfgStore, Pipeline = prevCfg, prevPipeline
		SetRunning(false)
		cancelUploads()
		Running, uploadCtx, cancelUploads = prevRunning, prevCtx, prevCancel
	}()

	CfgStore = config.NewStore(filepath.Join(root, "config.json"))
	CfgStore.Replace(config.Config{Dirs: []string{root}, EnableUpload: true})

	started := make(chan context.Context, 2)
	release := make(chan struct{})
	Pipeline = &uploader.Pipeline{
		OnUpload: func(ctx context.Context, _, _ string, _ int64) bool {
			started <- ctx
			select {
			case <-release:
				return true
			case <-ctx.Done():
				return false
			}
		},
	}

	SetRunning(true)
	done := make(chan struct{})
	go func() {
		HandleFile(path)
		close(done)
	}()

	var inFlightCtx context.Context
	select {
	case inFlightCtx = <-started:
	case <-time.After(time.Second):
		t.Fatal("upload did not start")
	}

	// 调用暂停：Running=false，新任务阻塞在 waitForUpload，但在途上传上下文不应被取消。
	PauseScanning()
	if IsRunning() {
		t.Fatal("IsRunning should be false after PauseScanning")
	}
	if inFlightCtx.Err() != nil {
		t.Fatalf("PauseScanning canceled in-flight upload: %v", inFlightCtx.Err())
	}

	waitDone := make(chan bool, 1)
	go func() {
		waitDone <- waitForUpload(t.Context())
	}()
	select {
	case v := <-waitDone:
		t.Fatalf("waitForUpload should block while paused, returned %v", v)
	case <-time.After(60 * time.Millisecond):
	}

	// 放行在途传输：应顺利完成而非被取消。
	close(release)
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("in-flight upload did not finish after release")
	}
	if inFlightCtx.Err() != nil {
		t.Fatalf("in-flight upload ctx unexpectedly canceled: %v", inFlightCtx.Err())
	}

	// 恢复后等待中的 worker 返回 true。
	SetRunning(true)
	select {
	case ok := <-waitDone:
		if !ok {
			t.Fatal("waitForUpload returned false after resume")
		}
	case <-time.After(time.Second):
		t.Fatal("waitForUpload did not wake on resume")
	}

	// 再启一笔在途上传，调用完全停止 SetRunning(false) 必须取消在途上下文。
	if err := os.WriteFile(path, []byte("video2"), 0o600); err != nil {
		t.Fatal(err)
	}
	release2 := make(chan struct{})
	defer close(release2)
	Pipeline = &uploader.Pipeline{
		OnUpload: func(ctx context.Context, _, _ string, _ int64) bool {
			started <- ctx
			select {
			case <-release2:
				return true
			case <-ctx.Done():
				return false
			}
		},
	}
	done2 := make(chan struct{})
	go func() {
		HandleFile(path)
		close(done2)
	}()
	var stopCtx context.Context
	select {
	case stopCtx = <-started:
	case <-time.After(time.Second):
		t.Fatal("second upload did not start")
	}
	SetRunning(false)
	select {
	case <-done2:
	case <-time.After(time.Second):
		t.Fatal("stop did not abort in-flight upload")
	}
	if stopCtx.Err() != context.Canceled {
		t.Fatalf("SetRunning(false) should cancel in-flight ctx, got %v", stopCtx.Err())
	}
}

// 覆盖审查项 #18：统一触发原因 "start" 与 "rescan" 都会清零连续失败计数，保证控制台与 AI 入口一致。
func TestRunOnceResetsFailCountOnUnifiedReasons(t *testing.T) {
	root := t.TempDir()
	prevCfg, prevRunning := CfgStore, IsRunning()
	prevFail := atomic.LoadInt32(&ConsecFail)
	defer func() {
		CfgStore = prevCfg
		SetRunning(prevRunning)
		atomic.StoreInt32(&ConsecFail, prevFail)
	}()

	CfgStore = config.NewStore(filepath.Join(root, "config.json"))
	CfgStore.Replace(config.Config{Dirs: []string{root}, EnableUpload: false})
	SetRunning(false)

	for _, reason := range []string{"start", "rescan"} {
		atomic.StoreInt32(&ConsecFail, 4)
		RunOnce(reason, 5)
		if got := atomic.LoadInt32(&ConsecFail); got != 0 {
			t.Fatalf("RunOnce(%q) did not reset ConsecFail: got %d", reason, got)
		}
	}

	// 普通周期扫描不应清零连续失败计数。
	atomic.StoreInt32(&ConsecFail, 4)
	RunOnce("auto", 5)
	if got := atomic.LoadInt32(&ConsecFail); got != 4 {
		t.Fatalf("RunOnce(auto) unexpectedly altered ConsecFail: got %d", got)
	}
}
