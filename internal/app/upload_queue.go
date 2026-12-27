package app

import (
	"sync"
	"sync/atomic"
	"time"
)

// 上传状态迁移、队列清空与计数恢复必须使用同一把锁，避免 map 和计数各自正确但彼此脱节。
var uploadQueueMu sync.Mutex

type taskQueueIndex struct {
	items *sync.Map
	count *int64
	revision uint64
}

var (
	uploadingIndex = taskQueueIndex{items: &QueueUploading, count: &QueueUploadingCount}
	successIndex = taskQueueIndex{items: &QueueSuccess, count: &QueueSuccessCount}
	failedIndex = taskQueueIndex{items: &QueueFail, count: &QueueFailCount}
	retryingIndex = taskQueueIndex{items: &QueueRetrying, count: &QueueRetryingCount}
)

func pendingUploads() int64 {
	return max(TaskQueue.Pending(), 0) + heldUploads.Load()
}

// UploadQueueCounts 为 HTTP、WebSocket 和 AI 提供同一份任务计数快照。
func UploadQueueCounts() map[string]any {
	uploadQueueMu.Lock()
	defer uploadQueueMu.Unlock()
	return map[string]any{
		"waiting": pendingUploads(),
		"uploading": atomic.LoadInt64(&QueueUploadingCount),
		"success": atomic.LoadInt64(&QueueSuccessCount),
		"failed": atomic.LoadInt64(&QueueFailCount),
		"retrying": atomic.LoadInt64(&QueueRetryingCount),
	}
}

// RestoreQueueCounts 在服务启动时按实际队列重新校准计数。
func RestoreQueueCounts() {
	uploadQueueMu.Lock()
	defer uploadQueueMu.Unlock()
	atomic.StoreInt64(&QueueCount, pendingUploads())
	for _, q := range []*taskQueueIndex{&uploadingIndex, &successIndex, &failedIndex, &retryingIndex} {
		var n int64
		q.items.Range(func(_, _ any) bool { n++; return true })
		atomic.StoreInt64(q.count, n)
	}
}

func (q *taskQueueIndex) addLocked(key any) {
	if _, loaded := q.items.LoadOrStore(key, struct{}{}); !loaded {
		atomic.AddInt64(q.count, 1)
		q.revision++
	}
}

func (q *taskQueueIndex) removeLocked(key any) {
	if _, loaded := q.items.LoadAndDelete(key); loaded {
		atomic.AddInt64(q.count, -1)
		q.revision++
	}
}

func registerUploadTask(task *Task) {
	uploadQueueMu.Lock()
	defer uploadQueueMu.Unlock()
	LiveTasks.Store(task.ID, task)
	uploadingIndex.addLocked(task.ID)
}

func finishUploadTask(task *Task, status, message string) {
	uploadQueueMu.Lock()
	defer uploadQueueMu.Unlock()
	uploadingIndex.removeLocked(task.ID)
	if status == "canceled" {
		LiveTasks.Delete(task.ID)
		return
	}
	task.Mu.Lock()
	defer task.Mu.Unlock()
	task.Status, task.Error, task.EndTime = status, message, time.Now()
	if status == "success" {
		task.Progress = 100
		successIndex.addLocked(task.ID)
	} else {
		failedIndex.addLocked(task.ID)
	}
}

// UploadQueueSnapshot 还包含版本号，防止确认前后条数相同但已换过任务。
type UploadQueueSnapshot struct {
	Count int64
	Revision uint64
}

func displayQueue(target string) *taskQueueIndex {
	switch target {
	case "success":
		return &successIndex
	case "fail":
		return &failedIndex
	default:
		return nil
	}
}

func (q *taskQueueIndex) snapshotLocked() UploadQueueSnapshot {
	return UploadQueueSnapshot{Count: atomic.LoadInt64(q.count), Revision: q.revision}
}

// SnapshotUploadQueue 获取可清空队列的确认依据。
func SnapshotUploadQueue(target string) UploadQueueSnapshot {
	uploadQueueMu.Lock()
	defer uploadQueueMu.Unlock()
	if q := displayQueue(target); q != nil {
		return q.snapshotLocked()
	}
	return UploadQueueSnapshot{}
}

// ClearUploadQueue 仅移除已结束任务的展示记录，保留本地文件和上传历史。
// 控制台直接清空，AI 传入预览的版本；返回 false 表示目标无效或发生变化。
func ClearUploadQueue(target string, expected *UploadQueueSnapshot) bool {
	uploadQueueMu.Lock()
	defer uploadQueueMu.Unlock()
	q := displayQueue(target)
	if q == nil || (expected != nil && q.snapshotLocked() != *expected) {
		return false
	}
	q.items.Range(func(key, _ any) bool {
		LiveTasks.Delete(key)
		return true
	})
	q.items.Clear()
	atomic.StoreInt64(q.count, 0)
	q.revision++
	return true
}
