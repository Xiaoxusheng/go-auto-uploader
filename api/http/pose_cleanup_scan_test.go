package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"upload/internal/fsutil"
	"upload/internal/procutil"
)

type cleanupFixture struct {
	root, dl, frames string
}

func cleanupProbeOK(context.Context, string, int) bool { return true }

func TestPoseCleanupScanRecheck(t *testing.T) {
	for _, change := range []string{"source", "gold", "frame", "marker", "cancel", "invalid"} {
		t.Run(change, func(t *testing.T) {
			f := newCleanupFixture(t, "a")
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			got, err := scanPoseCleanupWithProbe(ctx, f.root, f.dl, 90, true, func(_ context.Context, path string, n int) bool {
				switch change {
				case "source":
					writeCleanupFile(t, path, []byte("new"))
				case "gold":
					writeCleanupFile(t, filepath.Join(f.root, "_pose_pilot/gold_review.json"), []byte(`{"a":{}}`))
				case "frame":
					writeCleanupFile(t, f.frame("a"), []byte("changed"))
				case "marker":
					writeCleanupFile(t, filepath.Join(f.frames, "a/.keep"), nil)
				case "cancel":
					cancel()
				case "invalid":
					return false
				}
				return true
			})
			if change == "invalid" && got.MissingSourceClips != 1 || change != "invalid" && err == nil {
				t.Fatalf("未检测到变化 %+v %v", got, err)
			}
			if _, err := os.Stat(f.frame("a")); err != nil || got.DeletedFrames != 0 {
				t.Fatal("不应删除")
			}
		})
	}
}

func TestPoseCleanupScanFFprobe(t *testing.T) {
	bin, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg unavailable")
	}
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("ffprobe unavailable")
	}
	f := newCleanupFixture(t, "a", "短片", "bad")
	for _, name := range []string{"a.ts", "短片.mp4"} {
		path := filepath.Join(f.dl, "nested", name)
		cmd := exec.CommandContext(t.Context(), bin, "-v", "error", "-nostdin", "-y", "-f", "lavfi", "-i", "color=black:size=160x90:rate=20:duration=1", "-c:v", "mpeg4", "-threads", "1", path)
		procutil.HideWindow(cmd)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		old := time.Now().Add(-2 * time.Hour)
		if err := os.Chtimes(path, old, old); err != nil {
			t.Fatal(err)
		}
		if cleanupVideoValid(t.Context(), path, 3) {
			t.Fatal("不应接受过短视频")
		}
	}
	got, err := scanPoseCleanup(t.Context(), f.root, f.dl, 90, true)
	if err != nil || got.DeletedFrames != 2 || got.MissingSourceClips != 1 {
		t.Fatalf("清理结果 %+v %v", got, err)
	}
	if _, err := os.Stat(f.frame("bad")); err != nil {
		t.Fatal("无视频流不能删除")
	}
}

func writeCleanupFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-100 * 24 * time.Hour)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
}

func newCleanupFixture(t *testing.T, clips ...string) cleanupFixture {
	t.Helper()
	base := t.TempDir()
	root := filepath.Join(base, "train")
	f := cleanupFixture{root, filepath.Join(base, "downloads"), filepath.Join(root, "_pose_pilot", "frames")}
	pool := []map[string]any{}
	features := map[string]any{}
	for _, clip := range clips {
		pool = append(pool, map[string]any{"clip": clip, "model": clip != "manual"})
		features[clip] = map[string]any{"fps": 1, "feats": [][]float64{{0.5, 0.1, 0, 0, 1}}}
		writeCleanupFile(t, filepath.Join(f.frames, clip, "f_0001.jpg"), []byte("jpeg"))
		if clip != "missing" {
			ext := ".ts"
			if clip == "短片" {
				ext = ".mp4"
			}
			writeCleanupFile(t, filepath.Join(f.dl, "nested", clip+ext), []byte("video"))
		}
	}
	p, _ := json.Marshal(pool)
	v, _ := json.Marshal(features)
	writeCleanupFile(t, filepath.Join(root, "_pose_pilot", "clips_config.json"), p)
	writeCleanupFile(t, filepath.Join(root, "pose_features_go.json"), v)
	writeCleanupFile(t, filepath.Join(root, "_pose_pilot", "gold_review.json"), []byte(`{"gold":{"0":"dance"}}`))
	return f
}

func (f cleanupFixture) frame(clip string) string { return filepath.Join(f.frames, clip, "f_0001.jpg") }

func TestPoseCleanupScanGuards(t *testing.T) {
	names := []string{"manual", "missing", "gold", "keep", "extracting", "recent", "locked", "frozen", "probe", "manifest", "unknown", "newsource", "duplicate", "empty", "ok", "短片"}
	f := newCleanupFixture(t, names...)
	for _, file := range []string{"keep/.keep", "extracting/.extracting", "locked/.pose-cleaning", "unknown/not_a_frame.jpg"} {
		writeCleanupFile(t, filepath.Join(f.frames, file), nil)
	}
	writeCleanupFile(t, filepath.Join(f.root, "freeze_v2_sources/frozen.ts"), []byte("frozen"))
	writeCleanupFile(t, filepath.Join(f.root, "audio_probe/sources/probe.mp4"), []byte("probe"))
	writeCleanupFile(t, filepath.Join(f.root, "_pose_pilot/freeze_v2.json"), []byte(`[{"clip":"manifest"}]`))
	writeCleanupFile(t, filepath.Join(f.dl, "duplicate.mp4"), []byte("duplicate"))
	writeCleanupFile(t, filepath.Join(f.dl, "nested/empty.ts"), nil)
	for _, name := range []string{f.frame("recent"), filepath.Join(f.dl, "nested/newsource.ts")} {
		if err := os.Chtimes(name, time.Now(), time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	for _, remove := range []bool{false, true} {
		got, err := scanPoseCleanupWithProbe(t.Context(), f.root, f.dl, 90, remove, cleanupProbeOK)
		if err != nil {
			t.Fatal(err)
		}
		if got.EligibleClips != 2 || got.EligibleFrames != 2 || got.EligibleBytes != 8 || got.MissingSourceClips != 4 || got.ProtectedClips != 9 || got.RecentClips != 1 {
			t.Fatalf("unexpected preview %+v", got)
		}
		if remove && (got.DeletedFrames != 2 || got.DeletedBytes != 8) || !remove && (got.DeletedBytes != 0 || got.DeletedFrames != 0) {
			t.Fatal(got)
		}
		for _, clip := range names {
			_, err := os.Stat(f.frame(clip))
			if want := remove && (clip == "ok" || clip == "短片"); want != os.IsNotExist(err) {
				t.Errorf("remove=%t, %s err=%v", remove, clip, err)
			}
		}
		for _, src := range []string{"ok.ts", "短片.mp4"} {
			if _, err := os.Stat(filepath.Join(f.dl, "nested", src)); err != nil {
				t.Fatal(err)
			}
		}
	}
	got, err := scanPoseCleanupWithProbe(t.Context(), f.root, f.dl, 90, true, cleanupProbeOK)
	if err != nil || got.EligibleClips != 0 || got.DeletedBytes != 0 {
		t.Fatalf("重复清理 %+v %v", got, err)
	}
}

func TestPoseCleanupScanFailsClosed(t *testing.T) {
	for _, tc := range []struct{ name, file, body string }{
		{"gold", "_pose_pilot/gold_review.json", "null"},
		{"malformed", "_pose_pilot/clips_config.json", "["},
		{"duplicate", "_pose_pilot/clips_config.json", `[{"clip":"a","model":true},{"clip":"a","model":true}]`},
		{"null", "pose_features_go.json", `{"a":{"fps":1,"feats":[[null,0,0,0,0]]}}`},
		{"bad dims", "pose_features_go.json", `{"a":{"fps":1,"feats":[[1,2]]}}`},
		{"missing", "pose_features_go.json", `{}`},
		{"v3", "audio_probe/freeze_v3_tolabel.json", `{"windows":[{"clip":"a"}]}`},
		{"jsonl", "_pose_pilot/gold_labels_all.jsonl", `{"clip":"a"}`},
		{"broken", "_pose_pilot/pilot_labels.jsonl", "["},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newCleanupFixture(t, "a")
			writeCleanupFile(t, filepath.Join(f.root, tc.file), []byte(tc.body))
			got, _ := scanPoseCleanupWithProbe(t.Context(), f.root, f.dl, 90, true, cleanupProbeOK)
			if _, err := os.Stat(f.frame("a")); err != nil || got.DeletedFrames != 0 || got.EligibleClips != 0 {
				t.Fatalf("%v %+v", err, got)
			}
		})
	}
}

func TestPoseCleanupScanCancelLockAndSymlink(t *testing.T) {
	f := newCleanupFixture(t, "a")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := scanPoseCleanup(ctx, f.root, f.dl, 90, true); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := scanPoseCleanup(t.Context(), f.root, f.dl, -1, true); err == nil {
		t.Fatal("未限制天数")
	}
	dir, err := os.OpenRoot(f.frames)
	if err != nil {
		t.Fatal(err)
	}
	defer dir.Close()
	release, err := fsutil.LockPoseCleanup(dir)
	if err != nil {
		t.Fatal(err)
	}
	_, err = scanPoseCleanupWithProbe(t.Context(), f.root, f.dl, 90, true, cleanupProbeOK)
	release()
	if err == nil {
		t.Fatal("锁冲突必须停止清理")
	}
	if _, err := os.Stat(f.frame("a")); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(f.root, "_pose_pilot", "alias")
	if err := os.Symlink(f.frames, alias); err != nil {
		if runtime.GOOS != "windows" {
			t.Fatal(err)
		}
		// Windows 创建符号链接通常要求管理员权限。普通用户也可创建目录联接进行验证。
		cmd := exec.CommandContext(t.Context(), "powershell.exe", "-NoProfile", "-NonInteractive", "-Command",
			"New-Item -ItemType Junction -Path $env:POSE_TEST_ALIAS -Target $env:POSE_TEST_TARGET -ErrorAction Stop | Out-Null")
		cmd.Env = append(cmd.Environ(), "POSE_TEST_ALIAS="+alias, "POSE_TEST_TARGET="+f.frames)
		procutil.HideWindow(cmd)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Logf("当前文件系统不支持联接 %v %s", err, out)
			return
		}
		if err := cleanupCheckDir(alias); err == nil {
			t.Fatal("拒绝目录联接路径")
		}
		return
	}
	if err := cleanupCheckDir(alias); err == nil {
		t.Fatal("拒绝链接根目录")
	}
	if err := os.Rename(f.frame("a"), filepath.Join(f.root, "photo.jpg")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(f.root, "photo.jpg"), f.frame("a")); err != nil {
		t.Fatal(err)
	}
	if got, err := scanPoseCleanupWithProbe(t.Context(), f.root, f.dl, 90, true, cleanupProbeOK); err != nil || got.DeletedFrames != 0 {
		t.Fatalf("不应触碰软链接 %v %+v", err, got)
	}
	if _, err := os.Stat(f.frame("a")); err != nil {
		t.Fatal(err)
	}
}
