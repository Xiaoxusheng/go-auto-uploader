// Package posecache 共享本机姿态特征的只读索引，供高光扫描、网页和清理检查使用。
package posecache

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
)

type featureRange struct {
	offset    int64
	length    int
	duplicate bool
}

// 索引发布后只读；刷新时整体替换，正在处理的请求仍可读自己打开的那一版。
type Index struct {
	file  os.FileInfo
	clips map[string]featureRange
}

var cache struct {
	sync.Mutex
	index *Index
}

func (idx *Index) matches(st os.FileInfo) bool {
	return idx != nil && idx.file.Size() == st.Size() &&
		idx.file.ModTime().Equal(st.ModTime()) && os.SameFile(idx.file, st)
}

// 每次只解出一个值，复用 raw。InputOffset 给出值的字节终点，减去原始值长度
// 即可跳过冒号和任意缩进，片名含中文或 JSON 转义时也无需推算字符数。
func scanRanges(r io.Reader) (map[string]featureRange, error) {
	dec := json.NewDecoder(r)
	start, err := dec.Token()
	if err != nil {
		return nil, err
	}
	if start != json.Delim('{') {
		return nil, fmt.Errorf("姿态特征文件应为 JSON 对象")
	}
	clips := make(map[string]featureRange)
	var raw json.RawMessage
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return nil, err
		}
		clip, ok := key.(string)
		if !ok {
			return nil, fmt.Errorf("姿态特征的片名应为字符串")
		}
		if err := dec.Decode(&raw); err != nil {
			return nil, err
		}
		_, duplicate := clips[clip]
		clips[clip] = featureRange{duplicate: duplicate, offset: dec.InputOffset() - int64(len(raw)), length: len(raw)}
	}
	if _, err := dec.Token(); err != nil { // 读取对象的右花括号，拒绝截断文件
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, fmt.Errorf("姿态特征文件末尾存在多余内容")
	}
	return clips, nil
}

// Current 返回当前发布的索引，是否匹配某个文件仍由 IndexFor 在打开后核实。
func Current() *Index {
	cache.Lock()
	defer cache.Unlock()
	return cache.index
}

// FileInfo 返回创建索引时的文件快照。
func (idx *Index) FileInfo() os.FileInfo { return idx.file }

// Section 仅在调用方用于建立索引的文件描述符上读取对应条目。
func (idx *Index) Section(f *os.File, clip string) *io.SectionReader {
	entry, ok := idx.clips[clip]
	if !ok {
		return nil
	}
	return io.NewSectionReader(f, entry.offset, int64(entry.length))
}

// IndexFor 为已打开的特征文件获取索引，相同文件版本只扫描一次。
func IndexFor(f *os.File) (*Index, error) {
	cache.Lock()
	defer cache.Unlock()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if cache.index.matches(st) {
		return cache.index, nil
	}
	cache.index = nil
	clips, err := scanRanges(io.NewSectionReader(f, 0, st.Size()))
	if err != nil {
		return nil, err
	}
	idx := &Index{file: st, clips: clips}
	if err := idx.checkFile(f); err != nil {
		return nil, err
	}
	cache.index = idx
	return idx, nil
}

// 原子替换不会影响已打开的文件。旧版本原地写入时，丢弃读取期间发生变化的结果。
func (idx *Index) checkFile(f *os.File) error {
	st, err := f.Stat()
	if err != nil {
		return err
	}
	if !idx.matches(st) {
		return fmt.Errorf("读取期间姿态特征文件已变化")
	}
	return nil
}

// 总览和实时卡只取计数，单片详情再从建立/校验索引时的同一文件描述符按需读取。
func FeatureData(trainRoot, clip string) (int, json.RawMessage, error) {
	f, err := os.Open(filepath.Join(trainRoot, "pose_features_go.json"))
	if err != nil {
		return 0, nil, err
	}
	defer f.Close()
	idx, err := IndexFor(f)
	if err != nil {
		return 0, nil, err
	}
	entry, ok := idx.clips[clip]
	if clip == "" || !ok {
		return len(idx.clips), nil, nil
	}
	raw := make(json.RawMessage, entry.length)
	if _, err := f.ReadAt(raw, entry.offset); err != nil {
		return 0, nil, err
	}
	if err := idx.checkFile(f); err != nil {
		return 0, nil, err
	}
	return len(idx.clips), raw, nil
}
