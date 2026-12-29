package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestHighlightNeighbors(t *testing.T) {
	const (
		a = "host_one_2026-01-03_06-00-00_000.ts"
		b = "host_one_2026-01-03_06-00-00_001.ts"
		c = "host_one_2026-01-03_06-00-00_002.ts"
		d = "host_one_2026-01-03_06-01-00_000.ts"
	)
	start := time.Date(2026, 1, 3, 6, 0, 0, 0, time.Local)
	dir := filepath.Join(t.TempDir(), "host_one", "2026-01-03")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := func(name string) string {
		if name == "" {
			return ""
		}
		return filepath.Join(dir, name)
	}
	makePart := func(name string, end time.Time) {
		t.Helper()
		if err := os.WriteFile(path(name), make([]byte, highlightMinClipSize), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path(name), end, end); err != nil {
			t.Fatal(err)
		}
	}
	minute := func(n int) time.Time { return start.Add(time.Duration(n) * time.Minute) }
	check := func(name, before, after string, duration int) {
		t.Helper()
		gotPrev, gotLen, gotNext := findHighlightNeighbors(t.Context(), path(name), duration, func(string) float64 { return 60 })
		if gotPrev != path(before) || gotNext != path(after) || before == "" && gotLen != 0 || before != "" && gotLen != 60 {
			t.Fatalf("前片 %q 时长 %d，后片 %q，期望 %q 和 %q", filepath.Base(gotPrev), gotLen, filepath.Base(gotNext), before, after)
		}
	}
	makePart(a, minute(1))
	makePart("other_2026-01-03_06-00-00_001.ts", minute(2))
	makePart("host_one_2026-01-02_06-00-00_001.ts", minute(2))
	makePart(c, minute(3))
	check(a, "", "", 60) // 不跨缺号、不跨主播或日期
	makePart(b, minute(2))
	check(b, a, c, 0)
	check(b, a, c, 60)
	makePart(c, minute(3).Add(-5*time.Second))
	check(b, a, "", 60) // 重叠
	makePart(c, minute(3).Add(5*time.Second))
	check(b, a, "", 60) // 中断
	makePart(c, time.Now())
	check(b, a, "", 60) // 写入中
	makePart(c, minute(3))
	makePart("host_one_2026-01-03_06-00-00_002.mp4", minute(3))
	check(b, a, "", 60) // 同一序号有歧义
	check(c, "", "", 60)
	for _, file := range []string{b, c, "host_one_2026-01-03_06-00-00_002.mp4"} {
		if err := os.Remove(path(file)); err != nil {
			t.Fatal(err)
		}
	}
	makePart(d, minute(2))
	check(a, "", d, 60)
	check(d, a, "", 60)
	makePart("host_one_2026-01-03_06-02-10_000.ts", minute(3))
	check(d, a, "", 60) // 单看落盘时间差会误接
	gotPrev, _, gotNext := findHighlightNeighbors(t.Context(), path(d), 60, func(string) float64 { return 0 })
	if gotPrev != "" || gotNext != "" {
		t.Fatal("探测失败应放弃相邻片")
	}
	gotPrev, _, _ = findHighlightNeighbors(t.Context(), path(d), 60, func(file string) float64 {
		if file == path(a) {
			makePart(a, minute(1).Add(time.Second))
		}
		return 60
	})
	if gotPrev != "" {
		t.Fatal("探测期间被修改的文件不能参与关联")
	}
	makePart(a, minute(1))
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if prev, _, next := highlightNeighbors(ctx, "ffmpeg", path(d), 0); prev != "" || next != "" {
		t.Fatal("取消后仍然匹配")
	}
	if err := os.Symlink(path(d), path(b)); err == nil {
		check(a, "", "", 60)
		check(b, "", "", 60)
	}
}

// 仅在显式提供本地测试目录时统计真实录像，日志不包含路径或主播信息。
func TestHighlightNeighborsLocal(t *testing.T) {
	root := os.Getenv("HIGHLIGHT_NEIGHBOR_TEST_ROOT")
	if root == "" {
		t.Skip("未提供本地录像样本")
	}
	var clips, before, after, both int
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.Type().IsRegular() || filepath.Ext(path) != ".ts" {
			return nil
		}
		prev, duration, next := highlightNeighbors(t.Context(), "ffmpeg", path, 0)
		clips++
		if prev != "" {
			if duration < 4 {
				t.Fatal("前片时长不足")
			}
			before++
		}
		if next != "" {
			after++
		}
		if prev != "" && next != "" {
			both++
		}
		return nil
	})
	if err != nil || clips == 0 {
		t.Fatal("无法读取本地样本")
	}
	t.Logf("录像 %d，有前片 %d，有后片 %d，两侧都有 %d", clips, before, after, both)
}
