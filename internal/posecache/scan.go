package posecache

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"upload/internal/pose"
)

// ReadScan 只为本机已入池的原片提供完整 1 fps 特征，不读标签。
// 索引仅按片名登记，来源、时长或格式存在疑问时返回 nil，由调用方自行解码。
func ReadScan(src string, duration int) []pose.FrameFeatures {
	train, learn, dl := os.Getenv("POSE_TRAIN_ROOT"), os.Getenv("POSE_LEARN_ROOT"), os.Getenv("DOWNLOADS_ROOT")
	if duration <= 0 || !filepath.IsAbs(train) || !filepath.IsAbs(learn) || !filepath.IsAbs(dl) {
		return nil
	}
	path, err := filepath.Abs(src)
	if err != nil || !strings.EqualFold(filepath.Ext(path), ".ts") {
		return nil
	}
	rel, err := filepath.Rel(dl, path)
	if err != nil || !filepath.IsLocal(rel) || !localPath(path) {
		return nil
	}
	source, err := os.Lstat(path)
	if err != nil || !source.Mode().IsRegular() || source.Size() == 0 {
		return nil
	}
	stem := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	if !filepath.IsLocal(stem) || stem == "." || strings.ContainsAny(stem, "/\\:") {
		return nil
	}
	inbox := filepath.Join(learn, "inbox.json")
	features := filepath.Join(train, "pose_features_go.json")
	if !localPath(inbox) || !localPath(features) || !registered(inbox, stem, source) || !uniqueSource(dl, stem) {
		return nil
	}
	f, err := os.Open(features)
	if err != nil {
		return nil
	}
	defer f.Close()
	if st, err := f.Stat(); err != nil || !st.Mode().IsRegular() {
		return nil
	}
	idx, err := IndexFor(f)
	if err != nil || idx.file.ModTime().Before(source.ModTime()) || idx.clips[stem].duplicate {
		return nil
	}
	row := idx.Section(f, stem)
	if row == nil {
		return nil
	}
	var entry struct {
		FPS   int          `json:"fps"`
		Feats [][]*float64 `json:"feats"`
	}
	if json.NewDecoder(row).Decode(&entry) != nil || entry.FPS != 1 || len(entry.Feats) == 0 ||
		len(entry.Feats) < duration-2 || len(entry.Feats) > duration+2 {
		return nil
	}
	seconds := make([]pose.FrameFeatures, len(entry.Feats))
	for i, v := range entry.Feats {
		if len(v) != 5 {
			return nil
		}
		for _, x := range v {
			if x == nil || *x < 0 {
				return nil
			}
		}
		if *v[0] > 1 || (*v[4] != 0 && *v[4] != 1) {
			return nil
		}
		seconds[i] = pose.FrameFeatures{VisRatio: *v[0], FaceFrac: *v[1], ExtH: *v[2], Aspect: *v[3], Detected: *v[4] == 1}
	}
	// 共享文件会被后续入池反复改写，首张抽帧的时间才能排除单片被替换的情况。
	dir := filepath.Join(train, "_pose_pilot", "frames", stem)
	frame := filepath.Join(dir, "f_0001.jpg")
	if !localPath(frame) || !completeFrames(dir, len(seconds)) {
		return nil
	}
	first, err := os.Lstat(frame)
	if err != nil || !first.Mode().IsRegular() || first.Size() == 0 ||
		first.ModTime().Before(source.ModTime()) || first.ModTime().After(idx.file.ModTime()) {
		return nil
	}
	now, err := os.Lstat(path)
	if err != nil || !os.SameFile(source, now) || now.Size() != source.Size() ||
		!now.ModTime().Equal(source.ModTime()) || idx.checkFile(f) != nil {
		return nil
	}
	return seconds
}

// 逐个校验编号，避免把中间缺帧的特征错位套到原片时间轴上。只读目录，不解码图片。
func completeFrames(dir string, count int) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	names := make(map[string]bool, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		if name == ".extracting" || name == ".skipped" {
			return false
		}
		if strings.HasPrefix(name, "f_") && strings.HasSuffix(name, ".jpg") && entry.Type().IsRegular() {
			names[name] = true
		}
	}
	if len(names) != count {
		return false
	}
	for i := 1; i <= count; i++ {
		if !names[fmt.Sprintf("f_%04d.jpg", i)] {
			return false
		}
	}
	return true
}

// 禁止 UNC 和逐级路径中的符号链接或目录联接。
func localPath(path string) bool {
	if strings.HasPrefix(filepath.ToSlash(path), "//") {
		return false
	}
	if parent := filepath.Dir(path); parent != path && !localPath(parent) {
		return false
	}
	info, err := os.Lstat(path)
	return err == nil && info.Mode()&os.ModeSymlink == 0
}

func registered(inbox, stem string, source os.FileInfo) bool {
	info, err := os.Lstat(inbox)
	if err != nil || !info.Mode().IsRegular() || info.ModTime().Before(source.ModTime()) {
		return false
	}
	data, err := os.ReadFile(inbox)
	var clips []string
	if err != nil || json.Unmarshal(data, &clips) != nil {
		return false
	}
	n := 0
	for _, name := range clips {
		if name == stem {
			n++
		}
	}
	return n == 1
}

func uniqueSource(root, stem string) bool {
	count := 0
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		ext := filepath.Ext(entry.Name())
		if !entry.IsDir() && (strings.EqualFold(ext, ".ts") || strings.EqualFold(ext, ".mp4")) &&
			strings.EqualFold(strings.TrimSuffix(entry.Name(), ext), stem) {
			count++
		}
		return nil
	})
	return err == nil && count == 1
}
