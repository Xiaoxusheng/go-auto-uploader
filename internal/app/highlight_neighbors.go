package app

import (
	"context"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"upload/internal/procutil"
)

// 同一轮 FFmpeg 分段共用启动时间，序号递增，重启后序号归零。
type highlightPart struct {
	path  string
	start time.Time
	seq   int
}

const recordingStamp = "2006-01-02_15-04-05"

func parseHighlightPart(dir, name string) (highlightPart, bool) {
	ext := filepath.Ext(name)
	if !strings.EqualFold(ext, ".ts") && !strings.EqualFold(ext, ".mp4") {
		return highlightPart{}, false
	}
	stamp, ok := strings.CutPrefix(strings.TrimSuffix(name, ext), filepath.Base(filepath.Dir(dir))+"_")
	if !ok || !strings.HasPrefix(stamp, filepath.Base(dir)+"_") || len(stamp) < len(recordingStamp) {
		return highlightPart{}, false
	}
	start, err := time.ParseInLocation(recordingStamp, stamp[:len(recordingStamp)], time.Local)
	if err != nil {
		return highlightPart{}, false
	}
	var seq uint64
	if suffix := stamp[len(recordingStamp):]; suffix != "" {
		if len(suffix) < 4 || suffix[0] != '_' {
			return highlightPart{}, false
		}
		seq, err = strconv.ParseUint(suffix[1:], 10, 31)
		if err != nil {
			return highlightPart{}, false
		}
	}
	return highlightPart{filepath.Join(dir, name), start, int(seq)}, true
}

// 逐级检查父目录，避免先穿过软链接或 Windows 联接点再访问文件。
func localRecordingDir(dir string) bool {
	if strings.HasPrefix(filepath.ToSlash(dir), "//") {
		return false
	}
	if parent := filepath.Dir(dir); parent != dir && !localRecordingDir(parent) {
		return false
	}
	info, err := os.Lstat(dir)
	return err == nil && info.IsDir() && info.Mode()&os.ModeSymlink == 0
}

// highlightNeighbors 只读检查同主播同一天的直接相邻片。有歧义、探测失败或超时就放弃对应方向。
func highlightNeighbors(ctx context.Context, ffmpegBin, src string, duration int) (prev string, prevDuration int, next string) {
	if ctx.Err() != nil || strings.HasPrefix(filepath.ToSlash(ffmpegBin), "//") {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	probe := "ffprobe"
	if filepath.Dir(ffmpegBin) != "." {
		probe = filepath.Join(filepath.Dir(ffmpegBin), "ffprobe"+filepath.Ext(ffmpegBin))
	}
	return findHighlightNeighbors(ctx, src, duration, func(path string) float64 {
		format := "mpegts"
		if strings.EqualFold(filepath.Ext(path), ".mp4") {
			format = "mov"
		}
		// 强制容器格式，禁止把伪装成录像的播放列表当成外部资源加载。
		cmd := exec.CommandContext(ctx, probe, "-v", "quiet", "-protocol_whitelist", "file",
			"-f", format, "-show_entries", "format=duration", "-of", "default=nw=1:nk=1", path)
		procutil.HideWindow(cmd)
		b, err := cmd.Output()
		if err != nil {
			return 0
		}
		seconds, _ := strconv.ParseFloat(strings.TrimSpace(string(b)), 64)
		return seconds
	})
}

func findHighlightNeighbors(ctx context.Context, src string, duration int, probe func(string) float64) (prev string, prevDuration int, next string) {
	src, err := filepath.Abs(src)
	dir := filepath.Dir(src)
	if err != nil || !localRecordingDir(dir) {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	var parts []highlightPart
	for _, entry := range entries {
		if p, ok := parseHighlightPart(dir, entry.Name()); ok {
			parts = append(parts, p)
		}
	}
	// 不预先滤掉写入中或异常片，防止跨过它们匹配到更远的片段。
	compare := func(a, b highlightPart) int {
		if order := a.start.Compare(b.start); order != 0 {
			return order
		}
		return a.seq - b.seq
	}
	slices.SortFunc(parts, compare)
	i := slices.IndexFunc(parts, func(p highlightPart) bool { return p.path == src })
	stable := func(j int) os.FileInfo {
		if j < 0 || j >= len(parts) || ctx.Err() != nil ||
			j > 0 && compare(parts[j-1], parts[j]) == 0 ||
			j+1 < len(parts) && compare(parts[j], parts[j+1]) == 0 {
			return nil
		}
		info, err := os.Lstat(parts[j].path)
		if err != nil || !info.Mode().IsRegular() || info.Size() < highlightMinClipSize || time.Since(info.ModTime()) < highlightStableAge {
			return nil
		}
		return info
	}
	current := stable(i)
	if current == nil {
		return
	}
	left, right := stable(i-1), stable(i+1)
	if left == nil && right == nil {
		return
	}
	seconds := float64(duration)
	if duration <= 0 {
		seconds = probe(src)
	}
	if !(seconds >= 4 && seconds < 86400) {
		return
	}
	// 文件尾部落盘时间差应与后片时长一致。秒级采样和音视频尾差允许 1 秒偏差。
	adjacent := func(j int, a, b os.FileInfo, da, db float64) bool {
		if !(da >= 4 && da < 86400 && db >= 4 && db < 86400) || math.Abs(b.ModTime().Sub(a.ModTime()).Seconds()-db) > 1 {
			return false
		}
		left, right := parts[j], parts[j+1]
		if a.ModTime().Before(left.start) || b.ModTime().Before(right.start) {
			return false
		}
		if left.start.Equal(right.start) {
			return right.seq == left.seq+1
		}
		// 重启后，文件名只有秒精度。启动时间须紧接前片落盘，首片还要核对实测时长。
		gap := right.start.Sub(a.ModTime())
		return right.seq == 0 && gap >= -time.Second && gap <= time.Second &&
			(left.seq != 0 || math.Abs(right.start.Sub(left.start).Seconds()-da) <= 1)
	}
	// 探测期间如果有文件重新写入或替换，丢弃过期结果。
	unchanged := func(j int, old os.FileInfo) bool {
		now := stable(j)
		return now != nil && now.Size() == old.Size() && now.ModTime().Equal(old.ModTime()) && os.SameFile(now, old)
	}
	if left != nil {
		d := probe(parts[i-1].path)
		if adjacent(i-1, left, current, d, seconds) {
			prev, prevDuration = parts[i-1].path, int(d)
		}
	}
	if right != nil {
		d := probe(parts[i+1].path)
		if adjacent(i, current, right, seconds, d) {
			next = parts[i+1].path
		}
	}
	if !unchanged(i, current) {
		return "", 0, ""
	}
	if prev != "" && !unchanged(i-1, left) {
		prev, prevDuration = "", 0
	}
	if next != "" && !unchanged(i+1, right) {
		next = ""
	}
	return
}
