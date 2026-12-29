package httpapi

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"upload/internal/procutil"
)

func TestPoseCleanupLearningProtection(t *testing.T) {
	work := t.TempDir()
	t.Setenv("POSE_LEARN_ROOT", work)
	f := newCleanupFixture(t, "new", "reviewed", "queued", "auto", "unrelated")
	for name, data := range map[string]string{
		"inbox.json":   `["new"]`,
		"reviews.json": `{"reviewed":{"8":"gesture"}}`,
		"queue.json":   `[{"clip":"queued","sec":8,"label":"none","prob":0.3}]`,
		"auto.json":    `[{"clip":"auto","sec":0,"label":"dance","prob":0.99}]`,
	} {
		writeCleanupFile(t, filepath.Join(work, name), []byte(data))
	}
	for _, remove := range []bool{false, true} {
		got, err := scanPoseCleanupWithProbe(t.Context(), f.root, f.dl, 90, remove, cleanupProbeOK)
		if err != nil || got.ProtectedClips != 4 || got.EligibleFrames != 1 || (remove && got.DeletedFrames != 1) || (!remove && got.DeletedFrames != 0) {
			t.Fatalf("remove=%t %+v %v", remove, got, err)
		}
	}
	for _, clip := range []string{"new", "reviewed", "queued", "auto"} {
		if _, err := os.Stat(f.frame(clip)); err != nil {
			t.Fatalf("参与学习的片丢失图片 %v", err)
		}
	}
}

func TestPoseCleanupLearningFailsClosed(t *testing.T) {
	for _, tc := range []struct{ name, file, data string }{
		{"empty", "", ""},
		{"invalid", "queue.json", "null"},
		{"blank", "auto.json", `[{}]`},
		{"corrupt", "reviews.json", "{"},
		{"bad-inbox", "inbox.json", `[""]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			work := t.TempDir()
			t.Setenv("POSE_LEARN_ROOT", work)
			f := newCleanupFixture(t, "a")
			if tc.file != "" {
				writeCleanupFile(t, filepath.Join(work, "inbox.json"), []byte("[]"))
				writeCleanupFile(t, filepath.Join(work, tc.file), []byte(tc.data))
			}
			got, err := scanPoseCleanupWithProbe(t.Context(), f.root, f.dl, 90, true, cleanupProbeOK)
			if err == nil || got.DeletedFrames != 0 {
				t.Fatalf("保护清单缺失或不可读时必须保留 %+v %v", got, err)
			}
			if _, err := os.Stat(f.frame("a")); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestPoseCleanupLearningRecheck(t *testing.T) {
	for _, name := range []string{"inbox.json", "reviews.json", "auto.json", "queue.json"} {
		t.Run(name, func(t *testing.T) {
			work := t.TempDir()
			t.Setenv("POSE_LEARN_ROOT", work)
			f := newCleanupFixture(t, "a")
			writeCleanupFile(t, filepath.Join(work, "inbox.json"), []byte("[]"))
			got, err := scanPoseCleanupWithProbe(t.Context(), f.root, f.dl, 90, true, func(context.Context, string, int) bool {
				writeCleanupFile(t, filepath.Join(work, name), []byte(`["a"]`))
				return true
			})
			if !errors.Is(err, errCleanupChanged) || got.DeletedFrames != 0 {
				t.Fatalf("保护名单变化后仍在删除 %+v %v", got, err)
			}
			if _, err := os.Stat(f.frame("a")); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// 带前置 moov 的 MP4 即使正文被截断，FFprobe 仍可能读到完整时长。
func TestPoseCleanupDecodeBeforeRemoval(t *testing.T) {
	t.Setenv("POSE_LEARN_ROOT", "")
	bin, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg unavailable")
	}
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("ffprobe unavailable")
	}
	f := newCleanupFixture(t, "短片")
	video := filepath.Join(f.dl, "nested", "短片.mp4")
	cmd := exec.CommandContext(t.Context(), bin, "-nostdin", "-v", "error", "-y", "-f", "lavfi", "-i", "testsrc2=size=160x90:rate=20:duration=1", "-c:v", "mpeg4", "-threads", "1", "-movflags", "+faststart", video)
	procutil.HideWindow(cmd)
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("生成测试视频失败 %v %s", err, b)
	}
	b, err := os.ReadFile(video)
	if err != nil {
		t.Fatal(err)
	}
	if !cleanupVideoDecodes(t.Context(), video, 1) || cleanupVideoDecodes(t.Context(), video, 2) {
		t.Fatal("完整解码应准确核对帧数")
	}
	writeCleanupFile(t, video, b[:len(b)*3/4])
	if cleanupVideoDecodes(t.Context(), video, 1) {
		t.Fatal("截断原片不应通过解码")
	}
	got, err := scanPoseCleanup(t.Context(), f.root, f.dl, 90, true)
	if err != nil || got.DeletedFrames != 0 || got.MissingSourceClips != 1 {
		t.Fatalf("不应清理损坏的原片 %+v %v", got, err)
	}
	if _, err := os.Stat(f.frame("短片")); err != nil {
		t.Fatal(err)
	}
}
