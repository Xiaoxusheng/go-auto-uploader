package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"upload/internal/config"
	"upload/internal/uploader"
)

func TestUploadControlSwitches(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "queued.mp4")
	if err := os.WriteFile(path, []byte("queued recording"), 0600); err != nil {
		t.Fatal(err)
	}
	prevCfg, prevPipeline, prevRunning := CfgStore, Pipeline, IsRunning()
	prevCtx, prevCancel := uploadCtx, cancelUploads
	uploadCtx, cancelUploads = context.WithCancel(t.Context())
	defer func() {
		CfgStore, Pipeline = prevCfg, prevPipeline
		cancelUploads()
		Running, uploadCtx, cancelUploads = prevRunning, prevCtx, prevCancel
	}()
	CfgStore = config.NewStore(filepath.Join(root, "config.json"))
	CfgStore.Replace(config.Config{Dirs: []string{root}})
	calls := make(chan context.Context, 3)
	release := make(chan struct{})
	Pipeline = &uploader.Pipeline{
		OnUpload: func(ctx context.Context, _, _ string, _ int64) bool {
			calls <- ctx
			select {
			case <-release:
				return false
			case <-ctx.Done():
				// 模拟服务端在收到停止信号后仍返回成功。不能据此删除本地文件。
				return true
			}
		},
	}
	SetRunning(true)
	done := make(chan struct{})
	go func() { HandleFile(path); close(done) }()
	select {
	case <-done:
	case <-calls:
		close(release)
		<-done
		t.Fatal("关闭自动上传后仍开始处理已入队文件")
	case <-time.After(time.Second):
		close(release)
		<-done
		t.Fatal("任务没有返回")
	}
	CfgStore.Update(func(c *config.Config) { c.EnableUpload = true })
	done = make(chan struct{})
	go func() { HandleFile(path); close(done) }()
	var before context.Context
	select {
	case before = <-calls:
	case <-time.After(time.Second):
		close(release)
		<-done
		t.Fatal("未启动上传")
	}
	SetRunning(false)
	SetRunning(true)
	select {
	case <-done:
		if before.Err() != context.Canceled {
			t.Fatal("恢复运行后旧任务不应复活")
		}
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("停止后收到成功响应仍应保留本地文件: %v", err)
		}
	case <-time.After(time.Second):
		close(release)
		<-done
		t.Fatal("停止没有取消在途任务")
	}
	close(release)
	HandleFile(path)
	select {
	case after := <-calls:
		if after.Err() != nil {
			t.Fatal("恢复后新任务仍使用已取消的上下文")
		}
	default:
		t.Fatal("恢复后未执行新任务")
	}
	SetRunning(false)
	HandleFile(path)
	if len(calls) != 0 {
		t.Fatal("停止期间开始了新上传")
	}
}
