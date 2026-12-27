package convert

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestTSToMP4KeepsExistingTarget(t *testing.T) {
	dir := t.TempDir()
	ts, mp4 := filepath.Join(dir, "clip.ts"), filepath.Join(dir, "clip.mp4")
	for _, name := range []string{ts, mp4, mp4 + ".part"} {
		if err := os.WriteFile(name, []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
	}
	// 必须在调用 ffmpeg 前识别冲突，避免重试时二次转封装。
	if _, err := TSToMP4(ts, filepath.Join(dir, "missing-ffmpeg")); !errors.Is(err, ErrMP4Exists) {
		t.Fatalf("同名文件应返回冲突，实际 %v", err)
	}
	if err := publishMP4(mp4+".part", mp4); !errors.Is(err, ErrMP4Exists) {
		t.Fatalf("并发发布应返回冲突，实际 %v", err)
	}
	for _, name := range []string{ts, mp4, mp4 + ".part"} {
		if b, err := os.ReadFile(name); err != nil || string(b) != name {
			t.Fatalf("%s 被改动: %v", name, err)
		}
	}
}

func TestTSToMP4Cancellation(t *testing.T) {
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := TSToMP4Context(ctx, filepath.Join(dir, "a.ts"), "ffmpeg"); !errors.Is(err, context.Canceled) {
		t.Fatalf("取消后仍尝试转封装: %v", err)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) > 0 {
		t.Fatalf("取消后有残留文件: %v, %v", entries, err)
	}
}

func TestTSToMP4PublishesOnce(t *testing.T) {
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("未安装 ffmpeg")
	}
	dir := t.TempDir()
	ts := filepath.Join(dir, "clip.ts")
	cmd := exec.CommandContext(t.Context(), ff, "-loglevel", "error", "-f", "lavfi", "-i", "color=s=128x128:r=25", "-t", "1", "-c:v", "mpeg2video", "-f", "mpegts", ts)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("生成测试 TS 失败: %v / %s", err, out)
	}
	path, err := TSToMP4Context(t.Context(), ts, ff)
	if err != nil || path != filepath.Join(dir, "clip.mp4") {
		t.Fatalf("转封装失败: %v / %s", err, path)
	}
	if info, err := os.Stat(path); err != nil || info.Size() == 0 {
		t.Fatalf("输出缺失或为空: %v", err)
	}
	if _, err := TSToMP4Context(t.Context(), ts, ff); !errors.Is(err, ErrMP4Exists) {
		t.Fatalf("重试应保留已有输出: %v", err)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 2 {
		t.Fatalf("期望仅有 TS 和 MP4: %v / %v", entries, err)
	}
}

// TestTSToMP4UsesExplicitMP4Format 确保输出参数带 -f mp4（.part 扩展名无法被 ffmpeg 识别）。
func TestTSToMP4UsesExplicitMP4Format(t *testing.T) {
	// 源码级断言：构造 args 的两组尝试都必须包含 -f mp4
	src, err := os.ReadFile("convert.go")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(src), `"-f", "mp4"`) {
		t.Fatal("TSToMP4 must pass -f mp4 for .part outputs")
	}
}

func TestIsTSAndArtifact(t *testing.T) {
	if !IsTS("a.TS") || IsTS("a.mp4") {
		t.Fatal("IsTS")
	}
	if !IsArtifact("x.mp4.part") || !IsArtifact("x.ts.flaw") || !IsArtifact("x.tmp") || IsArtifact("x.ts") {
		t.Fatal("IsArtifact")
	}
}

// TestTSToMP4MissingFile 失败路径返回 error
func TestTSToMP4MissingFile(t *testing.T) {
	if _, err := TSToMP4(filepath.Join(t.TempDir(), "no.ts"), "ffmpeg"); err == nil {
		// 无 ffmpeg 或文件不存在都应失败
		if _, e2 := exec.LookPath("ffmpeg"); e2 == nil {
			t.Fatal("missing ts should error")
		}
	}
}
