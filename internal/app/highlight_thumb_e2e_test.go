package app

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"upload/internal/config"
)

// TestHighlightThumbE2E 用真实 ffmpeg 验证源片缩略图链路（单测覆盖不到抽帧与超时）：
// 按名找源片（含状态键去扩展名后的补试）、缓存先于源片存在性、抽帧超时能终止卡住的 ffmpeg。
//
// 需要设置 HIGHLIGHT_E2E_FFMPEG（ffmpeg 路径）才执行；末尾的超时用例要等满 60 秒。
func TestHighlightThumbE2E(t *testing.T) {
	ff := os.Getenv("HIGHLIGHT_E2E_FFMPEG")
	if ff == "" {
		t.Skip("未设置 HIGHLIGHT_E2E_FFMPEG，跳过")
	}
	root := t.TempDir() // 主播目录
	day := filepath.Join(root, "2026-11-08")
	if err := os.MkdirAll(day, 0o755); err != nil {
		t.Fatal(err)
	}
	gen := func(dst string) {
		t.Helper()
		cmd := exec.Command(ff, "-hide_banner", "-loglevel", "error", "-f", "lavfi",
			"-i", "testsrc=duration=3:size=320x240:rate=25", "-pix_fmt", "yuv420p", "-y", dst)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Skipf("ffmpeg 无法生成测试素材，跳过: %v | %s", err, out)
		}
	}
	src := filepath.Join(day, "a_001.mp4")
	gen(src)

	prev := AppCfg()
	t.Cleanup(func() { CfgStore.Replace(prev) })
	CfgStore.Replace(config.Config{DataDir: filepath.Join(root, "data")})
	defer swapHighlightTargetDirs([]string{filepath.ToSlash(root)})()
	prevHook := FFmpegPathHook
	FFmpegPathHook = func() string { return ff }
	defer func() { FFmpegPathHook = prevHook }()

	size := func(p string) int64 {
		info, err := os.Stat(p)
		if err != nil {
			return -1
		}
		return info.Size()
	}

	// 带扩展名（传送带小车给的片名）：源片在 → 现抽（3s 素材取不到 60s 处，回退第 1 秒）
	first, err := HighlightThumb("a_001.mp4")
	if err != nil || size(first) <= 0 {
		t.Fatalf("带扩展名应抽到帧: path=%q err=%v size=%d", first, err, size(first))
	}
	// 无扩展名（「最近判定」给的状态键片名）：同一份源片应命中同一缓存
	if got, err := HighlightThumb("a_001"); err != nil || got != first {
		t.Fatalf("无扩展名应命中同一缓存: got=%q err=%v，期望 %q", got, err, first)
	}
	// 源片被清理后（认领片分析完即删）：缓存仍要能出图
	if err := os.Remove(src); err != nil {
		t.Fatal(err)
	}
	if got, err := HighlightThumb("a_001"); err != nil || got != first || size(got) <= 0 {
		t.Fatalf("源片删除后应命中缓存: got=%q err=%v size=%d", got, err, size(got))
	}
	// 从未抽过、源片也不在 → 不存在
	if _, err := HighlightThumb("zz_none"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("无源片无缓存应返回 ErrNotExist，实际 %v", err)
	}
	// 换一种封装（.ts）：无扩展名同样能定位并现抽
	ts := filepath.Join(day, "b_002.ts")
	gen(ts)
	if got, err := HighlightThumb("b_002"); err != nil || size(got) <= 0 {
		t.Fatalf("无扩展名的 .ts 源片应现抽: got=%q err=%v size=%d", got, err, size(got))
	}

	// 抽帧超时：本地服务涓流输出让 ffmpeg 卡在探测阶段，应在 60s 处被终止。
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "video/mp2t")
		w.WriteHeader(http.StatusOK)
		fl := w.(http.Flusher)
		pkt := make([]byte, 188)
		// 有界循环：即便超时机制失效，用例也不会无限挂住
		for i := 0; i < 150; i++ {
			if _, err := w.Write(pkt); err != nil {
				return
			}
			fl.Flush()
			select {
			case <-r.Context().Done():
				return
			case <-time.After(2 * time.Second):
			}
		}
	}))
	defer srv.Close()
	part := filepath.Join(t.TempDir(), "x.jpg.part")
	start := time.Now()
	err = highlightExtractFrame(ff, srv.URL+"/x.ts", 1, part)
	elapsed := time.Since(start)
	if err == nil {
		t.Fatal("卡住的 ffmpeg 不应抽帧成功")
	}
	if elapsed < 55*time.Second {
		t.Skipf("ffmpeg 未被涓流输入卡住（%s 即返回：%v），超时路径未被覆盖", elapsed.Truncate(time.Second), err)
	}
	if !strings.Contains(err.Error(), "抽帧超时") || elapsed > 100*time.Second {
		t.Fatalf("应在 60s 处终止并报超时，实际耗时 %s err=%v", elapsed.Truncate(time.Second), err)
	}
}
