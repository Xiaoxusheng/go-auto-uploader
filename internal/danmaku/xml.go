// Package danmaku 提供直播录制旁路轻量弹幕采集（抖音 / B站 / Twitch）、
// 按录像分片自动对齐的标准 B 站 XML 弹幕落盘，以及供高光切片使用的秒级弹幕密度读取器。
//
// 本包复用仓库已有依赖，
// 且与录制主链路解耦：采集异常或风控绝不影响 ffmpeg 录像写盘。
package danmaku

import (
	"bufio"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Event 表示单条直播互动弹幕事件。
type Event struct {
	OffsetSec float64 // 相对当前分片起点的秒数（由 SegmentWriter 自动填充）
	UnixSec   int64   // 绝对 Unix 秒时间戳
	Kind      string  // "chat"（文本弹幕）| "gift"（礼物）
	User      string  // 发送者昵称
	Text      string  // 弹幕正文
	Weight    float64 // 高光密度权重（<=0 时按 Kind 赋默认：chat=1.0, gift=1.5）
}

// CompanionXMLPath 返回某录像切片（.ts/.mp4）对应的同名弹幕 XML 路径。
func CompanionXMLPath(videoPath string) string {
	ext := filepath.Ext(videoPath)
	if ext == "" {
		return videoPath + ".xml"
	}
	return strings.TrimSuffix(videoPath, ext) + ".xml"
}

// SegmentWriter 跟随录制目录内的最新 .ts 分片自动切分并写入标准 B 站格式 XML 弹幕文件。
//
// 这样每一段 <主播>_<时间>_000.ts、_001.ts 都会拥有严格对齐自己时间轴（0s 起算）的
// 同名 .xml：播放器（PotPlayer / 弹弹play）可直接挂载回看，高光切片逐片分析也能精准按秒对齐。
type SegmentWriter struct {
	mu           sync.Mutex
	dir          string
	prefix       string
	firstTSName  string
	sessionStart time.Time

	curTSName  string
	nextTSName string
	curStart   time.Time
	curFile    *os.File
	curBuf     *bufio.Writer
	curCount   int
	total      int
	closed     bool
	closeErr   error

	autoASS   bool
	probeSize func(tsPath string) (int, int)
	onASS     func(assPath string, count int, err error)
	convWg    sync.WaitGroup
}

// NewSegmentWriter 创建按分片自动切分的 XML 弹幕写入器。
// firstTSName 为首个预期分片文件名（如 "主播_2026-12-07_14-00-00_000.ts" 或 "...ts"），
// 用于在 ffmpeg 尚未落盘首片的头几秒就开始接住弹幕。
// 默认在每个分片收尾时自动用纯 Go 毫秒级生成同名 .ass 滚动弹幕字幕。
func NewSegmentWriter(dir, prefix, firstTSName string, sessionStart time.Time) *SegmentWriter {
	if sessionStart.IsZero() {
		sessionStart = time.Now()
	}
	return &SegmentWriter{
		dir:          dir,
		prefix:       prefix,
		firstTSName:  firstTSName,
		sessionStart: sessionStart,
		autoASS:      true,
	}
}

// SetAutoASS 控制分片收尾时是否自动将 .xml 转换为同名 .ass 滚动字幕（默认开启）。
func (w *SegmentWriter) SetAutoASS(on bool) {
	w.mu.Lock()
	w.autoASS = on
	w.mu.Unlock()
}

// SetVideoSizeProber 注入可选的视频分辨率探测函数（用于自动匹配横屏/竖屏画布比例）。
func (w *SegmentWriter) SetVideoSizeProber(fn func(tsPath string) (int, int)) {
	w.mu.Lock()
	w.probeSize = fn
	w.mu.Unlock()
}

// SetOnASSGenerated 注入 .ass 转换完成后的通知回调（供日志记录）。
func (w *SegmentWriter) SetOnASSGenerated(fn func(assPath string, count int, err error)) {
	w.mu.Lock()
	w.onASS = fn
	w.mu.Unlock()
}

// Write 追加一条弹幕事件到当前分片对应的 .xml 文件中。
func (w *SegmentWriter) Write(ev Event) error {
	text := sanitizeXMLText(strings.TrimSpace(ev.Text))
	if text == "" {
		return nil
	}
	user := sanitizeXMLText(strings.TrimSpace(ev.User))
	kind := ev.Kind
	if kind == "" {
		kind = "chat"
	}
	now := time.Now()
	unixSec := ev.UnixSec
	if unixSec <= 0 {
		unixSec = now.Unix()
	}

	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return nil
	}

	if err := w.refreshSegmentLocked(); err != nil {
		return err
	}
	if w.curTSName == "" {
		return nil
	}
	if w.curFile == nil {
		if err := w.openCurrentLocked(); err != nil {
			return err
		}
	}

	offset := now.Sub(w.curStart).Seconds()
	if offset < 0 {
		offset = 0
	}
	color := 16777215 // 白色（普通弹幕）
	if kind == "gift" {
		color = 16766720 // 金色（礼物）
	}

	line := fmt.Sprintf(`<d p="%.2f,1,25,%d,%d,0,0,0" user="%s" kind="%s">%s</d>`+"\n",
		offset, color, unixSec, escapeXMLAttr(user), escapeXMLAttr(kind), escapeXMLContent(text))
	if _, err := w.curBuf.WriteString(line); err != nil {
		return err
	}
	w.curCount++
	w.total++
	// 每 10 条或礼物即时刷新，避免崩溃丢大量弹幕且不每条 syscall
	if w.curCount%10 == 0 || kind == "gift" {
		return w.curBuf.Flush()
	}
	return nil
}

// Total 返回本场会话累计写入的弹幕条数。
func (w *SegmentWriter) Total() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.total
}

// Close 安全闭合当前正在写入的 .xml 文件并生成同名 .ass 字幕；0 条弹幕的空文件会自动清理。
func (w *SegmentWriter) Close() error {
	w.mu.Lock()
	if !w.closed {
		w.closed = true
		w.closeErr = w.closeCurrentLocked()
	}
	err := w.closeErr
	w.mu.Unlock()
	w.convWg.Wait()
	return err
}

func convertClosedSegmentToASS(xmlPath, tsPath string, prober func(string) (int, int), onASS func(string, int, error)) {
	var opt ASSOptions
	if prober != nil && tsPath != "" {
		if vw, vh := prober(tsPath); vw > 0 && vh > 0 {
			opt.PlayResX = vw
			opt.PlayResY = vh
		}
	}
	assPath := CompanionASSPath(xmlPath)
	n, err := ConvertXMLToASS(xmlPath, assPath, opt)
	if onASS != nil {
		onASS(assPath, n, err)
	}
}

// RefreshSegment 由录制协程定期调用。即使房间一直没有新消息，也要在
// 切片时立即封口上一片 XML，记录新片的起点。没有弹幕的片不创建文件。
func (w *SegmentWriter) RefreshSegment() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return nil
	}
	return w.refreshSegmentLocked()
}

func (w *SegmentWriter) refreshSegmentLocked() error {
	name, start := w.detectCurrentSegmentLocked()
	if name == "" || name == w.curTSName {
		return nil
	}
	err := w.closeCurrentLocked()
	w.curTSName = name
	// 内置 FFmpeg 用 %03d 顺序切片，平时只需探测下一个文件，避免每条弹幕遍历整个目录。
	w.nextTSName = ""
	if base, ok := strings.CutSuffix(w.firstTSName, "_000.ts"); ok {
		if n, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(name, base+"_"), ".ts")); err == nil {
			w.nextTSName = fmt.Sprintf("%s_%03d.ts", base, n+1)
		}
	}
	if name == w.firstTSName {
		start = w.sessionStart
	} else if created := segmentBirthTime(filepath.Join(w.dir, name)); !created.IsZero() && created.Before(start) && !created.Before(w.sessionStart) {
		// 直播时分片可能已追加多次；能读到创建时间时优先取它。
		start = created
	}
	// 在首次观察到分片时固定时间，不能随 TS 持续追加而重读起点。
	w.curStart = start
	return err
}

func (w *SegmentWriter) detectCurrentSegmentLocked() (string, time.Time) {
	if w.nextTSName != "" {
		next, err := os.Stat(filepath.Join(w.dir, w.nextTSName))
		if err == nil && next.Mode().IsRegular() {
			return w.nextTSName, next.ModTime()
		}
		if _, err := os.Stat(filepath.Join(w.dir, w.curTSName)); err == nil {
			return w.curTSName, w.curStart
		}
	}
	entries, err := os.ReadDir(w.dir)
	if err == nil {
		var latestName string
		var latestMod time.Time
		for _, e := range entries {
			if e.IsDir() || !strings.HasPrefix(e.Name(), w.prefix) || !strings.HasSuffix(e.Name(), ".ts") {
				continue
			}
			// 走 os.Stat 避免 Windows DirEntry 缓存旧 mtime/size
			st, serr := os.Stat(filepath.Join(w.dir, e.Name()))
			if serr != nil || st.ModTime().Before(w.curStart) {
				continue
			}
			if latestName == "" || st.ModTime().After(latestMod) || (st.ModTime().Equal(latestMod) && e.Name() > latestName) {
				latestMod = st.ModTime()
				latestName = e.Name()
			}
		}
		if latestName != "" {
			return latestName, latestMod
		}
	}
	if w.curTSName != "" {
		return w.curTSName, w.curStart
	}
	return w.firstTSName, w.sessionStart
}

func (w *SegmentWriter) openCurrentLocked() error {
	xmlPath := CompanionXMLPath(filepath.Join(w.dir, w.curTSName))
	if err := os.MkdirAll(filepath.Dir(xmlPath), os.ModePerm); err != nil {
		return err
	}
	// 稀疏弹幕可能几分钟只写一次，不能让扫描器凭 mtime 把半份 XML 当成已结束。
	f, err := os.OpenFile(xmlPath+".part", os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if err != nil {
		return err
	}
	bw := bufio.NewWriterSize(f, 16*1024)
	if _, err := bw.WriteString("<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<i>\n"); err != nil {
		_ = f.Close()
		_ = os.Remove(f.Name())
		return err
	}
	w.curFile = f
	w.curBuf = bw
	w.curCount = 0
	return nil
}

func (w *SegmentWriter) closeCurrentLocked() error {
	if w.curFile == nil {
		return nil
	}
	f, buf := w.curFile, w.curBuf
	count := w.curCount
	w.curFile = nil
	w.curBuf = nil
	w.curCount = 0
	if count == 0 {
		return errors.Join(f.Close(), os.Remove(f.Name()))
	}
	_, err := buf.WriteString("</i>\n")
	if err == nil {
		err = buf.Flush()
	}
	if err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return fmt.Errorf("弹幕文件收尾失败 %s: %w", f.Name(), err)
	}
	tsPath := filepath.Join(w.dir, w.curTSName)
	xmlPath := CompanionXMLPath(tsPath)
	if err := os.Rename(f.Name(), xmlPath); err != nil {
		return fmt.Errorf("发布弹幕文件失败: %w", err)
	}
	if w.autoASS {
		prober, onASS := w.probeSize, w.onASS
		w.convWg.Add(1)
		go func() {
			defer w.convWg.Done()
			convertClosedSegmentToASS(xmlPath, tsPath, prober, onASS)
		}()
	}
	return nil
}

// ReadDensitySeries 从弹幕 XML 文件按秒聚合弹幕活跃度曲线，供高光切片作为第三因子使用。
// 返回长度固定为 durationSec 的每秒权重和切片及有效事件总数。
// 若文件不存在或非合法 XML，返回错误，由调用方平滑回退双因子模式。
func ReadDensitySeries(xmlPath string, durationSec int) ([]float64, int, error) {
	if durationSec <= 0 {
		return nil, 0, nil
	}
	f, err := os.Open(xmlPath)
	if err != nil {
		return nil, 0, err
	}
	defer f.Close()

	series := make([]float64, durationSec)
	dec := xml.NewDecoder(io.LimitReader(f, 32<<20))
	dec.Strict = false

	total := 0
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			// 半写或截断的 XML：已解析出的弹幕仍有效，尽量不浪费
			if total > 0 {
				break
			}
			return nil, 0, err
		}
		se, ok := tok.(xml.StartElement)
		if !ok || se.Name.Local != "d" {
			continue
		}
		var pAttr, kindAttr string
		for _, a := range se.Attr {
			switch a.Name.Local {
			case "p":
				pAttr = a.Value
			case "kind":
				kindAttr = a.Value
			}
		}
		if pAttr == "" {
			continue
		}
		first := pAttr
		if idx := strings.IndexByte(pAttr, ','); idx >= 0 {
			first = pAttr[:idx]
		}
		secF, perr := strconv.ParseFloat(strings.TrimSpace(first), 64)
		if perr != nil || math.IsNaN(secF) || math.IsInf(secF, 0) || secF < 0 {
			continue
		}
		sec := int(secF)
		if sec >= durationSec {
			continue
		}
		weight := 1.0
		if kindAttr == "gift" {
			weight = 1.5
		}
		series[sec] += weight
		total++
	}
	return series, total, nil
}

// sanitizeXMLText 剔除 XML 1.0 非法控制字符，防止播放器解析整份弹幕文件失败。
func sanitizeXMLText(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\t' || r == '\n' || r == '\r' {
			return ' '
		}
		if r < 0x20 || r == 0x7f || r == 0xFFFE || r == 0xFFFF {
			return -1
		}
		return r
	}, s)
}

func escapeXMLContent(s string) string {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")
	return r.Replace(s)
}

func escapeXMLAttr(s string) string {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&apos;")
	return r.Replace(s)
}
