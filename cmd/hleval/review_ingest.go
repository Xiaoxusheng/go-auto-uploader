// review-ingest：复核池自动入池（Go 全流程）。
//
// 流程：扫 downloads 找新稳定切片（不在 clips_config、3 分钟未写入）→
// ffmpeg 抽帧 1fps → in-process 姿态推理（internal/pose）→ 每秒特征并入
// pose 特征 JSON → det-aware v2 模型预标 → 追加 clips_config.json。
// 每处理完一片立即落盘 pose 特征与 clips_config.json（复核页可边跑边看新片）。
// 幂等：已在 config 的片跳过；pose 特征已有的片直接复用做预标，不重复推理，
// 可随时中断续跑。
//
// 用法：
//
//	hleval review-ingest -downloads <dir> -frames <dir> -config <clips_config.json> \
//	  -pose-out <pose_features.json> -dll <onnxruntime.dll> -model <yolov8n-pose.onnx>
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"image"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"upload/internal/fsutil"
	"upload/internal/pose"
)

type clipConfigEntry struct {
	Clip  string                   `json:"clip"`
	Prior string                   `json:"prior"`
	Spans []map[string]interface{} `json:"spans"`
	Model bool                     `json:"model,omitempty"`
}

type poseSec [5]float64 // vis, face, ext, aspect, detected

// JSON 默认会把 null 和短数组补成零，续跑时不能把损坏的缓存当成无人帧。
func (s *poseSec) UnmarshalJSON(data []byte) error {
	var values []*float64
	if err := json.Unmarshal(data, &values); err != nil {
		return err
	}
	if len(values) != len(s) {
		return fmt.Errorf("姿态特征维度异常: %d", len(values))
	}
	for i, v := range values {
		if v == nil {
			return fmt.Errorf("第 %d 项姿态特征缺失", i+1)
		}
		s[i] = *v
	}
	return nil
}

// riSkipMark 碎片切片的跳过标记：成功抽帧后仍不足 20 秒才记录。
// 记下源文件字节数——文件被重录（大小变化）时标记自动失效，重新尝试。
// 历史问题：这类片不进 clips_config，每轮 walk 都被当「新片」重扫重抽；
// 实测 11 片待入池里 10 片是 3~18 秒碎片，每 3 分钟白跑一遍。
type riSkipMark struct {
	Reason string `json:"reason"`
	Frames int    `json:"frames"`
	Size   int64  `json:"size"`
	At     string `json:"at"`
}

func cmdReviewIngest(args []string) {
	if err := runReviewIngest(args); err != nil {
		fmt.Fprintln(os.Stderr, "review-ingest:", err)
		os.Exit(1)
	}
}

func runReviewIngest(args []string) error {
	fs := flag.NewFlagSet("review-ingest", flag.ExitOnError)
	downloads := fs.String("downloads", "D:/upload/downloads", "录制根目录")
	framesRoot := fs.String("frames", "D:/upload/_diag/train/_pose_pilot/frames", "帧输出根目录")
	cfgPath := fs.String("config", "D:/upload/_diag/train/_pose_pilot/clips_config.json", "clips_config.json 路径")
	poseOut := fs.String("pose-out", "D:/upload/_diag/train/pose_features_go.json", "每秒姿态特征 JSON（增量合并）")
	dllPath := fs.String("dll", "onnxruntime.dll", "onnxruntime.dll 路径")
	modelPath := fs.String("model", "yolov8n-pose.onnx", "姿态 ONNX 模型路径")
	ffmpegBin := fs.String("ffmpeg", "ffmpeg", "ffmpeg 路径")
	stableAge := fs.Int("stable-age", 180, "切片 mtime 超过该秒数才算稳定")
	winSec := fs.Int("win", 8, "预标窗口秒数")
	detMin := fs.Float64("detmin", pose.PrelabelDetMin, "窗口姿态检出率下限")
	visMin := fs.Float64("vismin", pose.PrelabelVisMin, "检出秒 vis 均值下限")
	faceMax := fs.Float64("facemax", pose.PrelabelFaceMax, "检出秒 face 均值上限")
	_ = fs.Parse(args)
	if *winSec <= 0 {
		return errors.New("预标窗口 -win 必须大于 0")
	}
	// 仅取已有片名，保留人工标注与尚未被本工具识别的字段。
	var cfg []json.RawMessage
	cfgFile, err := riReadJSON(*cfgPath, &cfg)
	if err != nil {
		return fmt.Errorf("读取 clips_config: %w", err)
	}
	known := map[string]bool{}
	for _, raw := range cfg {
		var c struct{ Clip string }
		if err := json.Unmarshal(raw, &c); err != nil {
			return fmt.Errorf("解析 clips_config: %w", err)
		}
		known[c.Clip] = true
	}

	now := time.Now()
	var news []string
	skipped := 0
	walkErr := filepath.WalkDir(*downloads, func(p string, entry os.DirEntry, werr error) error {
		if werr != nil {
			return werr
		}
		if entry.IsDir() {
			return nil
		}
		// 网页导入的 MP4 由监听器按单文件传入，不改变目录批量扫描的范围。
		importMP4 := p == *downloads && strings.EqualFold(filepath.Ext(p), ".mp4")
		if (!strings.HasSuffix(strings.ToLower(p), ".ts") && !importMP4) || strings.Contains(p, "高光") {
			return nil
		}
		stem := strings.TrimSuffix(filepath.Base(p), filepath.Ext(p))
		if known[stem] {
			return nil
		}
		info, err := entry.Info()
		if errors.Is(err, os.ErrNotExist) {
			return nil // 并行归档已移走
		}
		if err != nil {
			return err
		}
		if now.Sub(info.ModTime()) < time.Duration(*stableAge)*time.Second {
			return nil
		}
		// 已判死的碎片：源文件字节数未变则不再重抽（历史：每轮重扫重抽同一批）
		if riSkipFresh(*framesRoot, stem, info.Size()) {
			skipped++
			return nil
		}
		news = append(news, p)
		return nil
	})
	if walkErr != nil {
		return fmt.Errorf("扫目录失败: %w", walkErr)
	}
	sort.Strings(news)
	fmt.Printf("待入池新切片: %d（已跳过碎片 %d）\n", len(news), skipped)
	if len(news) == 0 {
		fmt.Println("无新增，完成。")
		return nil
	}

	cache, err := riLoadPoseFeats(*poseOut)
	if err != nil {
		return err
	}
	det := riDetector{dll: *dllPath, model: *modelPath}
	defer det.close()

	added, failed := 0, 0
	for i, src := range news {
		stem := strings.TrimSuffix(filepath.Base(src), filepath.Ext(src))
		if known[stem] {
			continue
		}
		feats, err := cache.lookup(stem)
		if err != nil {
			return err
		}
		reuse := "续跑复用 "
		if len(feats) == 0 {
			reuse = ""
			fdir := filepath.Join(*framesRoot, stem)
			jpegs, err := riFrameList(fdir)
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
			if len(jpegs) < 20 || riExtractIncomplete(fdir) {
				if err := riExtractFrames(*ffmpegBin, src, fdir); err != nil {
					fmt.Fprintf(os.Stderr, "  [%d/%d] 抽帧失败 %s: %v\n", i+1, len(news), stem, err)
					failed++
					continue
				}
				jpegs, err = riFrameList(fdir)
				if err != nil {
					return err
				}
			}
			if len(jpegs) < 20 {
				fmt.Printf("  [%d/%d] 帧不足，跳过 %s (%d)\n", i+1, len(news), stem, len(jpegs))
				riWriteSkip(*framesRoot, stem, "too-few-frames", len(jpegs), riFileSize(src))
				continue
			}
			feats, err = riInferFrames(jpegs, det.detect)
			if err != nil {
				if det.initErr != nil {
					return err
				}
				fmt.Fprintf(os.Stderr, "  [%d/%d] %s: %v\n", i+1, len(news), stem, err)
				failed++
				continue
			}
			// 先落特征，再发布预标。第二步中断时，下次只需复用缓存。
			if err := cache.put(stem, feats); err != nil {
				return err
			}
			if err := cache.save(); err != nil {
				return err
			}
		}
		spans := riPrelabel(feats, *winSec, *detMin, *visMin, *faceMax)
		entry, err := json.Marshal(clipConfigEntry{
			Clip:  stem,
			Prior: "模型预标（自动入池）",
			Spans: spans,
			Model: true,
		})
		if err != nil {
			return err
		}
		cfg = append(cfg, entry)
		b, err := json.MarshalIndent(cfg, "", " ")
		if err != nil {
			return err
		}
		if err := cfgFile.replace(b); err != nil {
			return fmt.Errorf("写 config 失败: %w", err)
		}
		// 曾判死但这次成功（源文件变过），清掉旧标记
		_ = os.Remove(riSkipPath(*framesRoot, stem))
		known[stem] = true
		added++
		fmt.Printf("  [%d/%d] %s: %s%d 帧 / %d 段预标\n", i+1, len(news), stem, reuse, len(feats), len(spans))
	}
	if failed > 0 {
		return fmt.Errorf("新增 %d 片，%d 片失败未入池，待重试", added, failed)
	}
	fmt.Printf("review-ingest 完成: 新增 %d 片（config 总 %d 片）\n", added, len(cfg))
	return nil
}

// riSkipPath 碎片跳过标记路径（放在该片的帧目录下，与帧同生共死）。
func riSkipPath(framesRoot, stem string) string {
	return filepath.Join(framesRoot, stem, ".skipped")
}

// riSkipFresh 标记存在且源文件字节数未变 → 本片可跳过（重试也不会成功）。
// size<=0（stat 失败）一律不跳过，宁可多跑一次也不漏片。
func riSkipFresh(framesRoot, stem string, size int64) bool {
	if size <= 0 {
		return false
	}
	b, err := os.ReadFile(riSkipPath(framesRoot, stem))
	if err != nil {
		return false
	}
	var m riSkipMark
	if json.Unmarshal(b, &m) != nil {
		return false
	}
	return m.Size == size
}

// riWriteSkip 落跳过标记；best-effort，失败不影响主流程。
func riWriteSkip(framesRoot, stem, reason string, frames int, size int64) {
	dir := filepath.Join(framesRoot, stem)
	if os.MkdirAll(dir, 0o755) != nil {
		return
	}
	m := riSkipMark{Reason: reason, Frames: frames, Size: size, At: time.Now().Format(time.RFC3339)}
	if b, err := json.MarshalIndent(m, "", " "); err == nil {
		_ = os.WriteFile(riSkipPath(framesRoot, stem), b, 0o644)
	}
}

// riFileSize 源文件字节数；失败返回 0（此时 riSkipFresh 不会跳过）。
func riFileSize(p string) int64 {
	if fi, err := os.Stat(p); err == nil {
		return fi.Size()
	}
	return 0
}

// 记录读取的版本。若推理过程中有别的进程更新了文件，拒绝用旧快照覆盖它。
type riJSONFile struct {
	path string
	info os.FileInfo
}

func riReadJSON(path string, dst any) (riJSONFile, error) {
	f := riJSONFile{path: path}
	info, err := os.Stat(path)
	if err != nil {
		return f, err
	}
	f.info = info
	b, err := os.ReadFile(path)
	if err != nil {
		return f, err
	}
	return f, json.Unmarshal(b, dst)
}

func (f *riJSONFile) replace(data []byte) error {
	current, err := os.Stat(f.path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if (current == nil) != (f.info == nil) || current != nil && (!os.SameFile(current, f.info) ||
		current.Size() != f.info.Size() || !current.ModTime().Equal(f.info.ModTime())) {
		return fmt.Errorf("%s 已被其他进程修改，请重新运行", f.path)
	}
	perm := os.FileMode(0o644)
	if current != nil {
		perm = current.Mode().Perm()
	}
	if err := fsutil.AtomicWrite(f.path, data, perm); err != nil {
		return err
	}
	f.info, err = os.Stat(f.path)
	return err
}

type riPoseCache struct {
	file    riJSONFile
	entries map[string]json.RawMessage
}

type riPoseEntry struct {
	FPS   int       `json:"fps"`
	Feats []poseSec `json:"feats"`
}

// 仅在有新切片时读一次索引。只展开需要续跑的片，保留其余片的所有字段。
func riLoadPoseFeats(path string) (*riPoseCache, error) {
	c := &riPoseCache{entries: make(map[string]json.RawMessage)}
	var err error
	c.file, err = riReadJSON(path, &c.entries)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("读取姿态特征 %s: %w", path, err)
	}
	if c.entries == nil {
		return nil, fmt.Errorf("姿态特征 %s 应为 JSON 对象", path)
	}
	return c, nil
}

func (c *riPoseCache) lookup(clip string) ([]poseSec, error) {
	raw, ok := c.entries[clip]
	if !ok {
		return nil, nil
	}
	var entry riPoseEntry
	if err := json.Unmarshal(raw, &entry); err != nil {
		return nil, fmt.Errorf("解析 %s 姿态特征: %w", clip, err)
	}
	if len(entry.Feats) == 0 || (entry.FPS != 0 && entry.FPS != 1) {
		return nil, fmt.Errorf("%s 姿态特征为空或帧率非 1 fps", clip)
	}
	return entry.Feats, nil
}

func (c *riPoseCache) put(clip string, feats []poseSec) error {
	b, err := json.Marshal(riPoseEntry{FPS: 1, Feats: feats})
	if err != nil {
		return fmt.Errorf("编码 %s 姿态特征: %w", clip, err)
	}
	c.entries[clip] = b
	return nil
}

func (c *riPoseCache) save() error {
	// 特征 JSON 可达数十 MB，使用紧凑格式以减少写盘量。
	b, err := json.Marshal(c.entries)
	if err != nil {
		return err
	}
	if err := c.file.replace(b); err != nil {
		return fmt.Errorf("保存姿态特征: %w", err)
	}
	return nil
}

// riPrelabel 8s 窗预标 → 连续段。
// 判定走 pose.AggregateWindow —— 与线上姿态门、控制台可视化**同一口径**（ext 带已去）。
// 返回**空切片**而非 nil：nil 会被 JSON 序列化成 `"spans": null`，历史上让复核页
// （c.spans.find）与控制台片池详情直接抛错（§22 记录的 4 片 null）。
func riPrelabel(feats []poseSec, winSec int, detMin, visMin, faceMax float64) []map[string]interface{} {
	spans := make([]map[string]interface{}, 0)
	prevLabel, prevEnd := "", -1
	for s := 0; s < len(feats); s += winSec {
		e := s + winSec
		if e > len(feats) {
			e = len(feats)
		}
		win := make([]pose.FrameFeatures, e-s)
		for i, f := range feats[s:e] {
			win[i] = pose.FrameFeatures{
				Detected: f[4] == 1,
				VisRatio: f[0],
				FaceFrac: f[1],
				ExtH:     f[2],
				Aspect:   f[3],
			}
		}
		lb := pose.AggregateWindow(win, detMin, visMin, faceMax).Label
		if len(spans) > 0 && lb == prevLabel && s == prevEnd {
			spans[len(spans)-1]["end"] = e
			prevEnd = e
			continue
		}
		spans = append(spans, map[string]interface{}{"label": lb, "start": s, "end": e})
		prevLabel, prevEnd = lb, e
	}
	return spans
}

func riFrameList(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var files []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasPrefix(e.Name(), "f_") && strings.HasSuffix(e.Name(), ".jpg") {
			files = append(files, filepath.Join(dir, e.Name()))
		}
	}
	// 超过 9999 帧时，按纯字典序会把 f_10000.jpg 排在 f_1001.jpg 前面。
	sort.Slice(files, func(i, j int) bool {
		if len(files[i]) != len(files[j]) {
			return len(files[i]) < len(files[j])
		}
		return files[i] < files[j]
	})
	return files, nil
}

func riExtractIncomplete(fdir string) bool {
	_, err := os.Stat(filepath.Join(fdir, ".extracting"))
	return !errors.Is(err, os.ErrNotExist)
}

func riExtractFrames(ffmpegBin, src, fdir string) error {
	if mkerr := os.MkdirAll(fdir, 0o755); mkerr != nil {
		return mkerr
	}
	// 中途退出时可能已经写了 20 张以上的 JPG，下轮仍需重新抽帧。
	mark := filepath.Join(fdir, ".extracting")
	if err := os.WriteFile(mark, nil, 0o644); err != nil {
		return err
	}
	cmd := exec.Command(ffmpegBin, "-nostdin", "-y", "-filter_threads", "1", "-threads", "1",
		"-protocol_whitelist", "file", "-format_whitelist", "mov,mpegts",
		"-i", src, "-vf", "fps=1,scale=480:-2", "-threads", "1", "-q:v", "5", filepath.Join(fdir, "f_%04d.jpg"))
	if err := cmd.Run(); err != nil {
		return err
	}
	return os.Remove(mark)
}

// 第一次真正需要推理时才加载 ORT，缓存命中或仅有碎片时无需运行时。
type riDetector struct {
	dll, model string
	det        *pose.Detector
	initErr    error
}

func (d *riDetector) detect(img image.Image) (*pose.FramePose, error) {
	if d.det == nil {
		d.det, d.initErr = pose.NewDetector(d.dll, d.model)
		if d.initErr != nil {
			return nil, fmt.Errorf("姿态初始化失败: %w", d.initErr)
		}
	}
	return d.det.DetectImage(img)
}

func (d *riDetector) close() {
	if d.det != nil {
		_ = d.det.Close()
	}
}

// 抽帧按每秒一张对齐。缺图、坏图与推理错误不能作为无人负样本，也不能压缩时间轴。
func riInferFrames(files []string, detect func(image.Image) (*pose.FramePose, error)) ([]poseSec, error) {
	for i, file := range files {
		name := filepath.Base(file)
		n, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(name, "f_"), ".jpg"))
		if err != nil || n != i+1 {
			return nil, fmt.Errorf("帧号不连续，需要 f_%04d.jpg，实际 %s", i+1, name)
		}
	}
	feats := make([]poseSec, len(files))
	for i, file := range files {
		name := filepath.Base(file)
		img, err := loadFrameImage(file)
		if err != nil {
			return nil, fmt.Errorf("解码 %s: %w", name, err)
		}
		fp, err := detect(img)
		if err != nil {
			return nil, fmt.Errorf("推理 %s: %w", name, err)
		}
		if fp == nil {
			return nil, fmt.Errorf("推理 %s 未返回结果", name)
		}
		ff := pose.FeaturesFromFrame(fp, img.Bounds().Dx(), img.Bounds().Dy())
		if ff.Detected {
			feats[i] = poseSec{ff.VisRatio, ff.FaceFrac, ff.ExtH, ff.Aspect, 1}
		}
	}
	return feats, nil
}
