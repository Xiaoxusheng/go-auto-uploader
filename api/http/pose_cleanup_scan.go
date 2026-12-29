package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"upload/internal/app"
	"upload/internal/fsutil"
	"upload/internal/procutil"
)

type poseCleanupResult struct {
	EligibleClips      int64 `json:"eligible_clips"`
	EligibleFrames     int64 `json:"eligible_frames"`
	EligibleBytes      int64 `json:"eligible_bytes"`
	ProtectedClips     int64 `json:"protected_clips"`
	MissingSourceClips int64 `json:"missing_source_clips"`
	RecentClips        int64 `json:"recent_clips"`
	DeletedFrames      int64 `json:"deleted_frames"`
	DeletedBytes       int64 `json:"deleted_bytes"`
}

// 预览和实际执行使用同一套判定。只从磁盘枚举片名，不将元数据里的字符串当作路径。
func scanPoseCleanup(ctx context.Context, trainRoot, downloads string, keepDays int, remove bool) (poseCleanupResult, error) {
	probe := cleanupVideoValid
	if remove {
		// 实际移除前重新解码整片，预览只做快速探测。
		probe = func(ctx context.Context, path string, frames int) bool {
			return cleanupVideoValid(ctx, path, frames) && cleanupVideoDecodes(ctx, path, frames)
		}
	}
	return scanPoseCleanupWithProbe(ctx, trainRoot, downloads, keepDays, remove, probe)
}

type cleanupVideoProbe func(context.Context, string, int) bool

func scanPoseCleanupWithProbe(ctx context.Context, trainRoot, downloads string, keepDays int, remove bool, probe cleanupVideoProbe) (poseCleanupResult, error) {
	var result poseCleanupResult
	if err := ctx.Err(); err != nil {
		return result, err
	}
	if !validCleanupDays(keepDays) {
		return result, errors.New("保留天数须为 7 至 3650")
	}
	if err := cleanupCheckDir(trainRoot); err != nil {
		return result, err
	}
	if err := cleanupCheckDir(downloads); err != nil {
		return result, err
	}
	train, err := os.OpenRoot(trainRoot)
	if err != nil {
		return result, err
	}
	defer train.Close()
	for _, name := range []string{"_pose_pilot", "_pose_pilot/frames"} {
		if info, err := train.Lstat(name); err != nil || info.Mode().Type() != os.ModeDir {
			return result, errors.New("训练图片路径异常")
		}
	}
	frames, err := train.OpenRoot("_pose_pilot/frames")
	if err != nil {
		return result, err
	}
	defer frames.Close()
	if remove {
		release, err := fsutil.LockPoseCleanup(frames)
		if err != nil {
			return result, err
		}
		defer release()
	}
	dl, err := os.OpenRoot(downloads)
	if err != nil {
		return result, err
	}
	defer dl.Close()
	s := cleanupScan{train: train, dl: dl, frames: frames, meta: map[string]os.FileInfo{}, probe: probe,
		allowed: map[string]bool{}, sources: map[string]cleanupSource{}, result: &result}
	if path := strings.TrimSpace(os.Getenv("POSE_LEARN_ROOT")); path != "" {
		if err := cleanupCheckDir(path); err != nil {
			return result, err
		}
		s.learn, err = os.OpenRoot(path)
		if err != nil {
			return result, err
		}
		defer s.learn.Close()
	}
	if err := s.load(ctx); err != nil {
		return result, err
	}
	feats, err := train.Open("pose_features_go.json")
	if err != nil {
		return result, err
	}
	defer feats.Close()
	index, err := poseFeatureIndexFor(feats)
	if err != nil {
		return result, err
	}
	s.index, s.feats = index, feats
	if !cleanupSame(index.FileInfo(), s.meta["pose_features_go.json"]) {
		return result, errCleanupChanged
	}
	entries, err := fs.ReadDir(frames.FS(), ".")
	if err != nil {
		return result, err
	}
	cutoff := time.Now().Add(-time.Duration(keepDays) * 24 * time.Hour)
	for _, e := range entries {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		clip := e.Name()
		if e.Type() != os.ModeDir || !s.allowed[clip] {
			if e.IsDir() {
				result.ProtectedClips++
			}
			continue
		}
		// 历史池内大量文件已不在本机，先核对原片，再打开帧目录。
		source := s.sources[clip]
		if source.info == nil {
			result.MissingSourceClips++
			continue
		}
		if err := s.scanClip(ctx, clip, source, cutoff, remove); err != nil {
			return result, err
		}
	}
	return result, ctx.Err()
}

var errCleanupChanged = errors.New("原片、标注或抽帧在扫描期间发生变化，已停止清理")

// 与录制器一致，先在已配置 FFmpeg 旁查找 FFprobe，再回落到 PATH。
// 只解析本地 TS/MP4 的第一路视频流，按 1 fps 的取整误差核对时长。超时或元信息不足时保留。
func cleanupVideoValid(ctx context.Context, path string, frames int) bool {
	bin := "ffprobe"
	if app.FFmpegPathHook != nil {
		if ff := app.FFmpegPathHook(); filepath.IsAbs(ff) {
			if p, err := exec.LookPath(filepath.Join(filepath.Dir(ff), "ffprobe")); err == nil {
				bin = p
			}
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "-v", "error", "-protocol_whitelist", "file", "-format_whitelist", "mov,mpegts",
		"-select_streams", "v:0", "-show_entries", "stream=width,height,duration", "-of", "json", "-i", path)
	procutil.HideWindow(cmd)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	data, err := cmd.Output()
	if err != nil || stderr.Len() != 0 {
		return false
	}
	var report struct {
		Streams []struct {
			Width, Height int
			Duration      string
		}
	}
	if json.Unmarshal(data, &report) != nil || len(report.Streams) != 1 {
		return false
	}
	v := report.Streams[0]
	duration, err := strconv.ParseFloat(v.Duration, 64)
	return err == nil && v.Width > 0 && v.Height > 0 && duration > 0 && math.Abs(duration-float64(frames)) <= 0.55
}

// 与入池时的 1 fps 时间轴一致。遇到解码错误、提前结束、工具缺失或超时一律留图。
func cleanupVideoDecodes(ctx context.Context, path string, frames int) bool {
	bin := "ffmpeg"
	if app.FFmpegPathHook != nil {
		if configured := app.FFmpegPathHook(); configured != "" {
			bin = configured
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "-nostdin", "-v", "error", "-xerror", "-err_detect", "explode",
		"-protocol_whitelist", "file", "-format_whitelist", "mov,mpegts", "-threads", "1", "-filter_threads", "1",
		"-i", path, "-map", "0:v:0", "-vf", "fps=1", "-nostats", "-stats_period", "3600",
		"-progress", "pipe:1", "-f", "null", "-")
	procutil.HideWindow(cmd)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	data, err := cmd.Output()
	if err != nil || stderr.Len() != 0 || frames <= 0 {
		return false
	}
	decoded := 0
	for _, line := range strings.Fields(string(data)) {
		if value, ok := strings.CutPrefix(line, "frame="); ok {
			decoded, _ = strconv.Atoi(value)
		}
	}
	return decoded == frames && strings.HasSuffix(strings.TrimSpace(string(data)), "progress=end")
}

func cleanupMetaCurrent(root *os.Root, meta map[string]os.FileInfo) bool {
	for name, prev := range meta {
		now, err := root.Lstat(name)
		if prev == nil && errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil || !cleanupSame(prev, now) {
			return false
		}
	}
	return true
}

func (s *cleanupScan) current(source cleanupSource) bool {
	if !cleanupMetaCurrent(s.train, s.meta) || !cleanupMetaCurrent(s.learn, s.learnMeta) {
		return false
	}
	if s.learn != nil {
		info, err := os.Lstat(s.learn.Name())
		if err != nil || !os.SameFile(info, s.learnInfo) {
			return false
		}
	}
	now, err := s.dl.Lstat(source.name)
	return err == nil && cleanupSame(now, source.info)
}

// 清理索引只用于定位；有效的 1 fps 特征行必须恰好有五列，且覆盖该片全部抽帧。
func (s *cleanupScan) complete(clip string, count int) bool {
	reader := s.index.Section(s.feats, clip)
	if reader == nil {
		return false
	}
	var row struct {
		FPS   int          `json:"fps"`
		Feats [][]*float64 `json:"feats"`
	}
	if json.NewDecoder(reader).Decode(&row) != nil || row.FPS != 1 || len(row.Feats) != count {
		return false
	}
	for _, v := range row.Feats {
		if len(v) != 5 {
			return false
		}
		for _, value := range v {
			if value == nil {
				return false
			}
		}
		if *v[4] != 0 && *v[4] != 1 {
			return false
		}
	}
	return true
}

func cleanupBusy(dir *os.Root) bool {
	for _, name := range []string{".keep", ".extracting", ".skipped"} {
		if _, err := dir.Lstat(name); !errors.Is(err, os.ErrNotExist) {
			return true
		}
	}
	return false
}

func (s *cleanupScan) scanClip(ctx context.Context, clip string, source cleanupSource, cutoff time.Time, remove bool) error {
	before, err := s.frames.Lstat(clip)
	if err != nil || before.Mode().Type() != os.ModeDir {
		return errCleanupChanged
	}
	dir, err := s.frames.OpenRoot(clip)
	if err != nil {
		return err
	}
	defer dir.Close()
	if opened, err := dir.Stat("."); err != nil || !os.SameFile(opened, before) {
		return errCleanupChanged
	}
	files, err := fs.ReadDir(dir.FS(), ".")
	if err != nil {
		return err
	}
	if len(files) == 0 {
		return nil
	}
	var bytes int64
	photos := make([]os.FileInfo, len(files))
	for _, f := range files {
		if err := ctx.Err(); err != nil {
			return err
		}
		name := f.Name()
		n, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(name, "f_"), ".jpg"))
		if err != nil || n < 1 || n > len(files) || name != fmt.Sprintf("f_%04d.jpg", n) || !f.Type().IsRegular() {
			s.result.ProtectedClips++
			return nil
		}
		info, err := f.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() || info.Size() <= 0 {
			s.result.ProtectedClips++
			return nil
		}
		if !info.ModTime().Before(cutoff) {
			s.result.RecentClips++
			return nil
		}
		photos[n-1] = info
		bytes += info.Size()
	}
	if !s.complete(clip, len(photos)) || cleanupBusy(dir) {
		s.result.ProtectedClips++
		return nil
	}
	if !s.current(source) {
		return errCleanupChanged
	}
	// 避免仅凭文件名删除。持有只读原片句柄，并在每张图移除前复核目录项与标注版本。
	video, err := s.dl.Open(source.name)
	if err != nil {
		return err
	}
	defer video.Close()
	fi, err := video.Stat()
	if err != nil || !cleanupSame(fi, source.info) {
		return errCleanupChanged
	}
	if !s.probe(ctx, filepath.Join(s.dl.Name(), source.name), len(photos)) {
		s.result.MissingSourceClips++
		return ctx.Err()
	}
	if !s.current(source) {
		return errCleanupChanged
	}
	s.result.EligibleClips++
	s.result.EligibleFrames += int64(len(photos))
	s.result.EligibleBytes += bytes
	if !remove {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	// 若清理中途退出，保留标记阻止 CLI 用残缺的帧集作为删除源片的依据。
	const mark = ".pose-cleaning"
	m, err := dir.OpenFile(mark, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	if err := m.Close(); err != nil {
		return err
	}
	for _, photo := range photos {
		if err := ctx.Err(); err != nil {
			return err
		}
		if cleanupBusy(dir) || !s.current(source) {
			return errCleanupChanged
		}
		now, err := dir.Lstat(photo.Name())
		if err != nil || !cleanupSame(now, photo) {
			return errCleanupChanged
		}
		if current, err := s.frames.Lstat(clip); err != nil || current.Mode().Type() != os.ModeDir || !os.SameFile(current, before) {
			return errCleanupChanged
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := dir.Remove(photo.Name()); err != nil {
			return err
		}
		s.result.DeletedFrames++
		s.result.DeletedBytes += photo.Size()
	}
	return dir.Remove(mark)
}

type cleanupSource struct {
	name string
	info os.FileInfo
}

type cleanupScan struct {
	probe             cleanupVideoProbe
	train, dl, frames *os.Root
	meta              map[string]os.FileInfo
	learn             *os.Root
	learnInfo         os.FileInfo
	learnMeta         map[string]os.FileInfo
	allowed           map[string]bool
	sources           map[string]cleanupSource
	feats             *os.File
	index             *poseFeatureIndex
	result            *poseCleanupResult
}

func cleanupSame(a, b os.FileInfo) bool {
	return a != nil && b != nil && a.Mode().Type() == b.Mode().Type() && a.Size() == b.Size() &&
		a.ModTime().Equal(b.ModTime()) && os.SameFile(a, b)
}

func cleanupCheckDir(path string) error {
	if strings.TrimSpace(path) == "" {
		return errors.New("未配置训练或下载目录")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	for dir := abs; ; dir = filepath.Dir(dir) {
		info, err := os.Lstat(dir)
		if err != nil {
			return err
		}
		if info.Mode().Type() != os.ModeDir {
			return errors.New("目录不是普通目录或指向链接")
		}
		if dir == filepath.Dir(dir) {
			return nil
		}
	}
}

// 为每份标注和保护清单保存快照。文件不存在也记录，处理期间新产生的标注会中止清理。
func (s *cleanupScan) track(name string, optional bool) (bool, error) {
	return trackCleanupFile(s.train, s.meta, name, optional)
}

func trackCleanupFile(root *os.Root, meta map[string]os.FileInfo, name string, optional bool) (bool, error) {
	info, err := root.Lstat(name)
	if optional && errors.Is(err, os.ErrNotExist) {
		meta[name] = nil
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !info.Mode().IsRegular() || info.Size() == 0 {
		return false, fmt.Errorf("训练清单异常 %s", name)
	}
	meta[name] = info
	return true, nil
}

// 首轮训练前可能只有收件清单。筛选过程中有新旧版本交错时，取所有清单的并集保护整片。
func (s *cleanupScan) protectLearning() error {
	if s.learn == nil {
		return nil
	}
	var err error
	s.learnInfo, err = s.learn.Stat(".")
	if err != nil {
		return err
	}
	s.learnMeta = make(map[string]os.FileInfo)
	for _, name := range []string{"inbox.json", "reviews.json", "queue.json", "auto.json"} {
		if _, err := trackCleanupFile(s.learn, s.learnMeta, name, true); err != nil {
			return err
		}
	}
	if s.learnMeta["inbox.json"] == nil && (s.learnMeta["queue.json"] == nil || s.learnMeta["auto.json"] == nil) {
		return errors.New("本机训练保护清单尚未就绪，已停止图片清理")
	}
	bad := errors.New("本机训练保护清单不可读，已停止图片清理")
	for name, info := range s.learnMeta {
		if info == nil {
			continue
		}
		data, err := s.learn.ReadFile(name)
		if err != nil {
			return bad
		}
		var clips []string
		switch name {
		case "inbox.json":
			if json.Unmarshal(data, &clips) != nil || clips == nil {
				return bad
			}
		case "reviews.json":
			var reviews poseReviews
			if json.Unmarshal(data, &reviews) != nil || reviews == nil {
				return bad
			}
			for clip := range reviews {
				clips = append(clips, clip)
			}
		default:
			var windows []struct{ Clip string }
			if json.Unmarshal(data, &windows) != nil || windows == nil {
				return bad
			}
			for _, w := range windows {
				clips = append(clips, w.Clip)
			}
		}
		for _, clip := range clips {
			if strings.TrimSpace(clip) == "" {
				return bad
			}
			s.allowed[clip] = false
		}
	}
	return nil
}

func (s *cleanupScan) load(ctx context.Context) error {
	const clips = "_pose_pilot/clips_config.json"
	const gold = "_pose_pilot/gold_review.json"
	for _, name := range []string{clips, gold, "pose_features_go.json"} {
		if _, err := s.track(name, false); err != nil {
			return err
		}
	}
	data, err := s.train.ReadFile(clips)
	if err != nil {
		return err
	}
	var pool []struct {
		Clip  string `json:"clip"`
		Model bool   `json:"model"`
	}
	if json.Unmarshal(data, &pool) != nil || pool == nil {
		return errors.New("片池清单损坏")
	}
	for _, entry := range pool {
		name := entry.Clip
		_, duplicate := s.allowed[name]
		s.allowed[name] = entry.Model && !duplicate && filepath.IsLocal(name) && !strings.HasPrefix(name, ".") && !strings.HasSuffix(name, ".") &&
			!strings.ContainsAny(name, "/\\:") && name == strings.TrimSpace(name)
	}
	data, err = s.train.ReadFile(gold)
	if err != nil {
		return err
	}
	var reviewed map[string]map[string]string
	if json.Unmarshal(data, &reviewed) != nil || reviewed == nil {
		return errors.New("人工标注清单损坏")
	}
	for clip := range reviewed {
		s.allowed[clip] = false
	}
	if err := s.protectLearning(); err != nil {
		return err
	}
	for _, name := range []string{"freeze_v2.json", "pilot_clips.json", "gold_labels_all.jsonl", "pilot_labels.jsonl"} {
		if err := s.protectList("_pose_pilot/" + name); err != nil {
			return err
		}
	}
	for _, dir := range []string{"freeze_v2_sources", "audio_probe/sources"} {
		if err := s.protectDir(ctx, dir); err != nil {
			return err
		}
	}
	const frozen = "audio_probe/freeze_v3_tolabel.json"
	if found, err := s.track(frozen, true); err != nil {
		return err
	} else if found {
		data, err := s.train.ReadFile(frozen)
		var set struct{ Windows []struct{ Clip string } }
		if err != nil || json.Unmarshal(data, &set) != nil || set.Windows == nil {
			return errors.New("冻结窗口清单损坏")
		}
		for _, w := range set.Windows {
			if w.Clip == "" {
				return errors.New("冻结窗口缺失片名")
			}
			s.allowed[w.Clip] = false
		}
	}
	minAge := time.Now().Add(-time.Hour)
	return fs.WalkDir(s.dl.FS(), ".", func(path string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if e.IsDir() {
			if e.Type() != os.ModeDir {
				return fs.SkipDir
			}
			return nil
		}
		ext := filepath.Ext(e.Name())
		clip := strings.TrimSuffix(e.Name(), ext)
		if !s.allowed[clip] || (!strings.EqualFold(ext, ".ts") && !strings.EqualFold(ext, ".mp4")) {
			return nil
		}
		fi, err := e.Info()
		if err != nil {
			return err
		}
		_, duplicate := s.sources[clip]
		if duplicate || !fi.Mode().IsRegular() || fi.Size() == 0 || fi.ModTime().After(minAge) {
			s.sources[clip] = cleanupSource{}
		} else {
			s.sources[clip] = cleanupSource{path, fi}
		}
		return nil
	})
}

func (s *cleanupScan) protectList(name string) error {
	if ok, err := s.track(name, true); !ok {
		return err
	}
	file, err := s.train.Open(name)
	if err != nil {
		return err
	}
	defer file.Close()
	type item struct {
		Clip string `json:"clip"`
	}
	dec := json.NewDecoder(file)
	if strings.HasSuffix(name, ".jsonl") {
		for {
			var row item
			if err := dec.Decode(&row); err == io.EOF {
				return nil
			} else if err != nil {
				return err
			}
			if row.Clip == "" {
				return errors.New("保护清单缺失片名")
			}
			s.allowed[row.Clip] = false
		}
	}
	var list []item
	if dec.Decode(&list) != nil || list == nil || dec.Decode(new(any)) != io.EOF {
		return errors.New("样本保护清单损坏")
	}
	for _, row := range list {
		if row.Clip == "" {
			return errors.New("保护清单缺失片名")
		}
		s.allowed[row.Clip] = false
	}
	return nil
}

func (s *cleanupScan) protectDir(ctx context.Context, name string) error {
	if name == "audio_probe/sources" {
		fi, err := s.train.Lstat("audio_probe")
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if fi != nil && fi.Mode().Type() != os.ModeDir {
			return errors.New("探针目录异常")
		}
	}
	fi, err := s.train.Lstat(name)
	if errors.Is(err, os.ErrNotExist) {
		s.meta[name] = nil
		return nil
	}
	if err != nil {
		return err
	}
	if fi.Mode().Type() != os.ModeDir {
		return errors.New("保护目录异常")
	}
	return fs.WalkDir(s.train.FS(), name, func(path string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if e.IsDir() {
			if e.Type() != os.ModeDir {
				return errors.New("保护目录异常")
			}
			s.meta[path], err = e.Info()
			return err
		}
		if !e.Type().IsRegular() {
			return errors.New("保护目录内存在链接或特殊文件")
		}
		s.allowed[strings.TrimSuffix(e.Name(), filepath.Ext(e.Name()))] = false
		return nil
	})
}
