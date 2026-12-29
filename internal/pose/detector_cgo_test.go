//go:build cgo

package pose

import (
	"context"
	"errors"
	"image"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"
)

func TestPoseThreadBudget(t *testing.T) {
	old := runtime.GOMAXPROCS(4)
	defer runtime.GOMAXPROCS(old)
	for value, want := range map[string]int{"": 2, "invalid": 2, "1": 1, "4": 4, "0": 2, "32": 2} {
		t.Setenv("UPLOADER_POSE_THREADS", value)
		if got := poseThreads(); got != want {
			t.Errorf("threads %q = %d, want %d", value, got, want)
		}
	}
}

func TestDetectorConcurrentReuse(t *testing.T) {
	d := newTestDetector(t)
	img := image.NewRGBA(image.Rect(0, 0, 64, 48))
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := d.detectImage(ctx, img); !errors.Is(err, context.Canceled) {
		t.Fatalf("取消后仍执行推理 %v", err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 3; i++ {
		wg.Go(func() {
			if _, err := d.DetectImage(img); err != nil {
				t.Errorf("并发检测失败 %v", err)
			}
		})
	}
	wg.Wait()
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := d.DetectImage(img); err == nil {
		t.Fatal("会话释放后不应继续推理")
	}
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
}

// 在有运行库的设备上校验从 FFmpeg 到真实模型的整条路径。
// 纯黑画面应被检出率门槛过滤。管道失败时整段放行，测试也会据此发现异常。
func TestGateModelPipeline(t *testing.T) {
	lib, model := os.Getenv("POSE_TEST_LIB"), os.Getenv("POSE_TEST_MODEL")
	bin, err := exec.LookPath("ffmpeg")
	if err != nil || lib == "" || model == "" {
		t.Skip("需安装 FFmpeg 并设置 POSE_TEST_LIB 与 POSE_TEST_MODEL")
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	src := filepath.Join(t.TempDir(), "sample.mp4")
	cmd := exec.CommandContext(ctx, bin, "-v", "error", "-nostdin", "-f", "lavfi", "-i",
		"color=black:size=160x90:rate=10:duration=2", "-c:v", "mpeg4", "-threads", "1", src)
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("生成测试片失败 %v %s", err, b)
	}
	opt := GateOptions{FPS: 1, Threads: 1, DetMin: 0.3}
	kept, dropped, err := FilterSegments(ctx, bin, src, [][2]int{{0, 2}}, opt, lib, model)
	if err != nil || len(kept) != 0 || dropped != 1 {
		t.Fatalf("kept=%v, dropped=%d, err=%v", kept, dropped, err)
	}
}
