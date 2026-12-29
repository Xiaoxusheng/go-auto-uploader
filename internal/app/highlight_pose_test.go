package app

import (
	"testing"
	"testing/synctest"

	"upload/internal/config"
	"upload/internal/pose"
)

func TestHighlightLowCPU(t *testing.T) {
	g := &config.HighlightPoseGateConfig{Enable: true, FPS: 5, HeadFilterEnable: true}
	b := config.BuiltinSettings{HighlightPoseGate: g, HighlightAnalyzeWorkers: 3}
	t.Setenv("UPLOADER_POSE_SECONDARY", "1")
	t.Setenv("UPLOADER_POSE_LOW_CPU", "1")
	workers, fps := 3, 5
	if pose.SecondaryEnabled() {
		workers, fps = 1, 1
	}
	if highlightWorkerLimit(b) != workers || highlightOptions(b).PoseGate.FPS != fps || g.FPS != 5 || b.HighlightAnalyzeWorkers != 3 {
		t.Fatal("运行上限未生效或写回了原始设置")
	}
	t.Setenv("UPLOADER_POSE_SECONDARY", "0")
	if highlightWorkerLimit(b) != 3 || highlightOptions(b).PoseGate.FPS != 5 {
		t.Fatal("未启用复判时应该保留原配置")
	}
}

func TestHighlightPoseGateOptions(t *testing.T) {
	for _, fps := range []int{1, 3, 5, 30} {
		opts := highlightOptions(config.BuiltinSettings{HighlightPoseGate: &config.HighlightPoseGateConfig{
			Enable: true, FPS: fps, DetMin: 0.25, VisMin: 0.6, FaceMax: 0.12, KeepRatio: 0.3,
			HeadFilterEnable: true, HeadModel: "test.json", HeadFrac: 0.7,
		}})
		opts.Threads = 1
		opts.MinDuration = 17
		got := poseGateOptions(opts)
		if got.FPS != fps || got.MinDuration != 17 || got.Threads != opts.Threads || got.DetMin != 0.25 ||
			got.VisMin != 0.6 || got.FaceMax != 0.12 || got.KeepRatio != 0.3 ||
			!got.HeadEnable || got.HeadModelPath != "test.json" || got.HeadFrac != 0.7 {
			t.Fatalf("fps=%d, got %+v", fps, got)
		}
	}
}

func TestHighlightWorkersResize(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		jobs := make(chan highlightTask, 6)
		limits := make(chan int)
		release := make(chan struct{})
		started := make(chan string, cap(jobs))
		go dispatchHighlightTasks(jobs, limits, func(task highlightTask) {
			started <- task.src
			<-release
		})
		defer close(limits)
		defer close(release)
		for _, name := range []string{"a", "b", "c", "d", "e", "f"} {
			jobs <- highlightTask{src: name}
		}
		check := func(want int) {
			t.Helper()
			synctest.Wait()
			if len(started) != want {
				t.Fatalf("started=%d, want %d", len(started), want)
			}
		}
		limits <- 3
		check(3)
		limits <- 1
		release <- struct{}{}
		release <- struct{}{}
		check(3)
		release <- struct{}{}
		check(4)
		limits <- 2
		check(5)
		release <- struct{}{}
		check(6)
		seen := map[string]bool{}
		for len(started) > 0 {
			seen[<-started] = true
		}
		if len(seen) != cap(jobs) {
			t.Fatal("同一个任务被重复执行")
		}
	})
}
