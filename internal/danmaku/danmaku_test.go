package danmaku

import (
	"bytes"
	"compress/gzip"
	"compress/zlib"
	"context"
	"encoding/binary"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"upload/internal/scanner"
)

func TestXMLStaysPrivateUntilClosed(t *testing.T) {
	dir := t.TempDir()
	w := NewSegmentWriter(dir, "test_", "test_000.ts", time.Now())
	t.Cleanup(func() { _ = w.Close() })
	if err := w.Write(Event{Text: "first"}); err != nil {
		t.Fatal(err)
	}
	xmlPath := filepath.Join(dir, "test_000.xml")
	old := time.Now().Add(-3 * time.Minute)
	if _, err := os.Stat(xmlPath); !os.IsNotExist(err) {
		t.Fatalf("未收尾 XML 已发布: %v", err)
	}
	if err := os.Chtimes(xmlPath+".part", old, old); err != nil {
		t.Fatal(err)
	}
	opts := scanner.Options{Dirs: []string{dir}}
	if got := scanner.Scan(t.Context(), opts); len(got.Candidates) != 0 {
		t.Fatalf("临时文件被入队: %+v", got)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(xmlPath + ".part"); !os.IsNotExist(err) {
		t.Fatalf("临时文件未被移除: %v", err)
	}
	for _, path := range []string{xmlPath, CompanionASSPath(xmlPath)} {
		b, err := os.ReadFile(path)
		if err != nil || !bytes.Contains(b, []byte("first")) {
			t.Fatalf("收尾不完整 %s: %v", path, err)
		}
		if err := os.Chtimes(path, old, old); err != nil {
			t.Fatal(err)
		}
	}
	if got := scanner.Scan(t.Context(), opts); len(got.Candidates) != 2 {
		t.Fatalf("完成的 XML 和 ASS 未进入扫描结果: %+v", got)
	}
	if _, count, err := ReadDensitySeries(xmlPath, 30); err != nil || count != 1 {
		t.Fatalf("高光读取弹幕失败: %d / %v", count, err)
	}
}

func TestXMLPublishFailureCannotGenerateASS(t *testing.T) {
	dir := t.TempDir()
	w := NewSegmentWriter(dir, "test_", "test_000.ts", time.Now())
	t.Cleanup(func() { _ = w.Close() })
	if err := w.Write(Event{Text: "first"}); err != nil {
		t.Fatal(err)
	}
	// 模拟收尾过程中磁盘写失败。
	if err := w.curFile.Close(); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err == nil {
		t.Fatal("XML 收尾错误被吞掉")
	}
	for _, ext := range []string{".xml", ".ass"} {
		if _, err := os.Stat(filepath.Join(dir, "test_000"+ext)); !os.IsNotExist(err) {
			t.Fatalf("失败后仍发布了 %s: %v", ext, err)
		}
	}
}

func TestLateChatIsRelativeToItsOwnSegment(t *testing.T) {
	for _, firstHadChat := range []bool{true, false} {
		name := "首条弹幕在第二片"
		if firstHadChat {
			name = "两片均有弹幕"
		}
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			now := time.Now()
			createSegment := func(name string, ts time.Time) string {
				t.Helper()
				path := filepath.Join(dir, name)
				if err := os.WriteFile(path, []byte("ts"), 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.Chtimes(path, ts, ts); err != nil {
					t.Fatal(err)
				}
				return path
			}
			start := now.Add(-4 * time.Minute)
			first := createSegment("a_000.ts", start)
			w := NewSegmentWriter(dir, "a", filepath.Base(first), start)
			t.Cleanup(func() { _ = w.Close() })
			if firstHadChat {
				if err := w.Write(Event{Text: "first"}); err != nil {
					t.Fatal(err)
				}
			}
			second := createSegment("a_001.ts", now.Add(-30*time.Second))
			if err := w.RefreshSegment(); err != nil {
				t.Fatal(err)
			}
			if firstHadChat {
				if _, err := os.Stat(CompanionXMLPath(first)); err != nil {
					t.Fatalf("空闲切片时未发布上一片: %v", err)
				}
			}
			// 模拟 FFmpeg 继续追加，mtime 推进至现在，不能改变当前片的起点。
			if err := os.Chtimes(second, now, now); err != nil {
				t.Fatal(err)
			}
			if err := w.Write(Event{Text: "late"}); err != nil {
				t.Fatal(err)
			}
			if err := w.Close(); err != nil {
				t.Fatal(err)
			}
			items, err := readXMLDanmakuItems(CompanionXMLPath(second))
			if err != nil || len(items) != 1 || items[0].offset < 29.9 || items[0].offset > 35 {
				t.Fatalf("第二片弹幕应出现在第 30 秒左右: %+v / %v", items, err)
			}
		})
	}
}

func TestSegmentWriterRotateAndReadDensity(t *testing.T) {
	dir := t.TempDir()
	prefix := "小鹿_2026-12-07_14-00-00"
	seg0 := prefix + "_000.ts"
	seg1 := prefix + "_001.ts"

	t0 := time.Now().Add(-10 * time.Second)
	if err := os.WriteFile(filepath.Join(dir, seg0), []byte("ts0"), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = os.Chtimes(filepath.Join(dir, seg0), t0, t0)

	w := NewSegmentWriter(dir, prefix, seg0, t0)
	if err := w.Write(Event{Kind: "chat", User: "A<1>", Text: "太强了\x00&666", UnixSec: t0.Unix()}); err != nil {
		t.Fatal(err)
	}
	if err := w.Write(Event{Kind: "gift", User: "B", Text: "[礼物] 送出 玫瑰 ×5", UnixSec: t0.Unix()}); err != nil {
		t.Fatal(err)
	}

	// 新分片出现：自动关闭 seg0.xml 并切到 seg1.xml
	t1 := time.Now()
	if err := os.WriteFile(filepath.Join(dir, seg1), []byte("ts1"), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = os.Chtimes(filepath.Join(dir, seg1), t1, t1)

	if err := w.Write(Event{Kind: "chat", User: "C", Text: "第二段开场", UnixSec: t1.Unix()}); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}

	if w.Total() != 3 {
		t.Fatalf("Total = %d, want 3", w.Total())
	}

	xml0 := CompanionXMLPath(filepath.Join(dir, seg0))
	raw0, err := os.ReadFile(xml0)
	if err != nil {
		t.Fatalf("读取 seg0.xml 失败: %v", err)
	}
	s0 := string(raw0)
	if !strings.Contains(s0, "太强了&amp;666") || !strings.Contains(s0, "</i>") {
		t.Fatalf("seg0.xml 内容异常: %s", s0)
	}

	series, total, err := ReadDensitySeries(xml0, 30)
	if err != nil {
		t.Fatalf("ReadDensitySeries 失败: %v", err)
	}
	if total != 2 {
		t.Fatalf("seg0 事件数 = %d, want 2", total)
	}
	var sum float64
	for _, v := range series {
		sum += v
	}
	// 1 条 chat(1.0) + 1 条 gift(1.5) = 2.5
	if sum != 2.5 {
		t.Fatalf("seg0 权重总和 = %.2f, want 2.5", sum)
	}

	xml1 := CompanionXMLPath(filepath.Join(dir, seg1))
	_, total1, err := ReadDensitySeries(xml1, 30)
	if err != nil || total1 != 1 {
		t.Fatalf("seg1 解析失败: total=%d err=%v", total1, err)
	}

	// 验证分片切换与 Close 后均自动生成了同名 .ass 滚动字幕
	for _, seg := range []string{seg0, seg1} {
		assPath := CompanionASSPath(filepath.Join(dir, seg))
		raw, err := os.ReadFile(assPath)
		if err != nil {
			t.Fatalf("应自动生成 %s: %v", assPath, err)
		}
		if !bytes.HasPrefix(raw, []byte{0xEF, 0xBB, 0xBF}) {
			t.Fatalf("%s 应带 UTF-8 BOM 以兼容 Windows 播放器", assPath)
		}
		if !strings.Contains(string(raw), "Dialogue:") {
			t.Fatalf("%s 缺少 Dialogue 行: %s", assPath, string(raw))
		}
	}
}

func TestSegmentWriterNoEmptyFile(t *testing.T) {
	dir := t.TempDir()
	w := NewSegmentWriter(dir, "empty_2026", "empty_2026.ts", time.Now())
	if err := w.Write(Event{Text: "   "}); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "empty_2026.xml")); !os.IsNotExist(err) {
		t.Fatal("空白弹幕不应产生空 XML 文件")
	}
}

func buildDouyinTestResponse(cursor, ext string, chatUser, chatText, giftUser, giftName string, combo uint64) []byte {
	user1 := appendProtoString(nil, 3, chatUser)
	chatPayload := appendProtoBytes(nil, 2, user1)
	chatPayload = appendProtoString(chatPayload, 3, chatText)
	msg1 := appendProtoString(nil, 1, "WebcastChatMessage")
	msg1 = appendProtoBytes(msg1, 2, chatPayload)

	user2 := appendProtoString(nil, 3, giftUser)
	giftStruct := appendProtoString(nil, 16, giftName)
	giftPayload := appendProtoVarint(nil, 6, combo)
	giftPayload = appendProtoBytes(giftPayload, 7, user2)
	giftPayload = appendProtoBytes(giftPayload, 15, giftStruct)
	msg2 := appendProtoString(nil, 1, "WebcastGiftMessage")
	msg2 = appendProtoBytes(msg2, 2, giftPayload)

	resp := appendProtoBytes(nil, 1, msg1)
	resp = appendProtoBytes(resp, 1, msg2)
	resp = appendProtoString(resp, 2, cursor)
	resp = appendProtoVarint(resp, 3, 1500)
	resp = appendProtoString(resp, 5, ext)
	return resp
}

func TestDecodeDouyinResponseGzipAndRunDouyin(t *testing.T) {
	rawProto := buildDouyinTestResponse("c_100", "ext_abc", "粉丝甲", "跳得太好了", "老板乙", "小心心", 9)

	var gzBuf bytes.Buffer
	gw := gzip.NewWriter(&gzBuf)
	_, _ = gw.Write(rawProto)
	_ = gw.Close()

	// 1) 直接解码测试
	parsed, err := decodeDouyinResponse(gzBuf.Bytes())
	if err != nil {
		t.Fatalf("decodeDouyinResponse 失败: %v", err)
	}
	if parsed.Cursor != "c_100" || parsed.InternalExt != "ext_abc" || len(parsed.Events) != 2 {
		t.Fatalf("解码字段不符: %+v", parsed)
	}
	if parsed.Events[0].User != "粉丝甲" || parsed.Events[0].Text != "跳得太好了" || parsed.Events[0].Kind != "chat" {
		t.Fatalf("chat 解码错误: %+v", parsed.Events[0])
	}
	if parsed.Events[1].User != "老板乙" || !strings.Contains(parsed.Events[1].Text, "小心心 ×9") || parsed.Events[1].Kind != "gift" {
		t.Fatalf("gift 解码错误: %+v", parsed.Events[1])
	}

	// 2) 端到端 mock HTTP 服务测试（验证 a_bogus、cursor 续传、ctx 立即退出）
	var mu sync.Mutex
	calls := 0
	var seenCursors []string
	var seenBogus []string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls++
		c := calls
		seenCursors = append(seenCursors, r.URL.Query().Get("cursor"))
		seenBogus = append(seenBogus, r.URL.Query().Get("a_bogus"))
		mu.Unlock()
		if c == 1 {
			_, _ = w.Write(gzBuf.Bytes())
			return
		}
		// 第二次返回空事件新游标
		resp2 := appendProtoString(nil, 2, "c_200")
		resp2 = appendProtoVarint(resp2, 3, 1500)
		_, _ = w.Write(resp2)
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	var gotEvents []Event
	var evMu sync.Mutex
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = RunDouyin(ctx, DouyinOptions{
			RoomID:     "7400000000000000001",
			Cookie:     "ttwid=test",
			Endpoint:   srv.URL,
			HTTPClient: srv.Client(),
			SignABogus: func(_, _ string) string { return "sig_test" },
		}, func(ev Event) {
			evMu.Lock()
			gotEvents = append(gotEvents, ev)
			n := len(gotEvents)
			evMu.Unlock()
			if n >= 2 {
				cancel()
			}
		})
	}()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		cancel()
		t.Fatal("RunDouyin 未按时响应取消退出")
	}

	mu.Lock()
	defer mu.Unlock()
	if len(seenBogus) == 0 || seenBogus[0] != "sig_test" {
		t.Fatalf("未透传 a_bogus: %v", seenBogus)
	}
	evMu.Lock()
	defer evMu.Unlock()
	if len(gotEvents) != 2 {
		t.Fatalf("应收到 2 条事件，实际 %d", len(gotEvents))
	}
}

func TestDecodeBilibiliZlibMultiPacket(t *testing.T) {
	p1 := encodeBilibiliPacket(biliOpNormalMessage, []byte(`{"cmd":"DANMU_MSG","info":[[],"前方高能",[12345,"观众A"]]}`))
	// inner ver 必须是 0 才是明文 JSON
	binary.BigEndian.PutUint16(p1[6:8], 0)

	p2 := encodeBilibiliPacket(biliOpNormalMessage, []byte(`{"cmd":"SEND_GIFT","data":{"uname":"舰长B","giftName":"小花花","num":3}}`))
	binary.BigEndian.PutUint16(p2[6:8], 0)

	var zbuf bytes.Buffer
	zw := zlib.NewWriter(&zbuf)
	_, _ = zw.Write(p1)
	_, _ = zw.Write(p2)
	_ = zw.Close()

	outer := encodeBilibiliPacket(biliOpNormalMessage, zbuf.Bytes())
	binary.BigEndian.PutUint16(outer[6:8], 2) // ver=2 zlib

	evs := decodeBilibiliPackets(outer)
	if len(evs) != 2 {
		t.Fatalf("应解出 2 条事件，实际 %d: %+v", len(evs), evs)
	}
	if evs[0].User != "观众A" || evs[0].Text != "前方高能" {
		t.Fatalf("ev0=%+v", evs[0])
	}
	if evs[1].User != "舰长B" || !strings.Contains(evs[1].Text, "小花花 ×3") {
		t.Fatalf("ev1=%+v", evs[1])
	}
}

func TestParseTwitchIRCPrivmsg(t *testing.T) {
	line1 := "@badge-info=;display-name=CoolViewer;color=#1E90FF :coolviewer!coolviewer@coolviewer.tmi.twitch.tv PRIVMSG #streamer :POG nice dance!"
	ev1, ok := parseTwitchIRCPrivmsg(line1, 1700000000)
	if !ok || ev1.User != "CoolViewer" || ev1.Text != "POG nice dance!" {
		t.Fatalf("tagged privmsg failed: ok=%v ev=%+v", ok, ev1)
	}

	line2 := ":plainuser!plainuser@tmi.twitch.tv PRIVMSG #streamer :hello world"
	ev2, ok := parseTwitchIRCPrivmsg(line2, 1700000000)
	if !ok || ev2.User != "plainuser" || ev2.Text != "hello world" {
		t.Fatalf("plain privmsg failed: ok=%v ev=%+v", ok, ev2)
	}

	if _, ok := parseTwitchIRCPrivmsg("PING :tmi.twitch.tv", 1700000000); ok {
		t.Fatal("PING 不应解析为 PRIVMSG")
	}
}

func TestConvertXMLToASSPortraitAndCollision(t *testing.T) {
	dir := t.TempDir()
	xmlPath := filepath.Join(dir, "live_000.xml")
	assPath := CompanionASSPath(xmlPath)

	xmlContent := `<?xml version="1.0" encoding="UTF-8"?>
<i>
<d p="1.00,1,25,16777215,1796626303,0,0,0" user="U1" kind="chat">第一条弹幕</d>
<d p="1.00,1,25,16777215,1796626303,0,0,0" user="U2" kind="chat">{注入}\N防逃逸</d>
<d p="1.00,1,25,16766720,1796626303,0,0,0" user="U3" kind="gift">[礼物] 送出 玫瑰 ×5</d>
<d p="15.50,1,25,16777215,1796626318,0,0,0" user="U4" kind="chat">空闲后复用顶轨</d>
</i>
`
	if err := os.WriteFile(xmlPath, []byte(xmlContent), 0o644); err != nil {
		t.Fatal(err)
	}

	n, err := ConvertXMLToASS(xmlPath, assPath, ASSOptions{PlayResX: 1088, PlayResY: 1920})
	if err != nil {
		t.Fatalf("ConvertXMLToASS 失败: %v", err)
	}
	if n != 4 {
		t.Fatalf("转换条数 = %d, want 4", n)
	}

	raw, err := os.ReadFile(assPath)
	if err != nil {
		t.Fatalf("读取 .ass 失败: %v", err)
	}
	if !bytes.HasPrefix(raw, []byte{0xEF, 0xBB, 0xBF}) {
		t.Fatal("缺少 UTF-8 BOM")
	}
	s := string(raw)
	if !strings.Contains(s, "PlayResX: 1080\nPlayResY: 1906\n") {
		t.Fatalf("竖屏画布未按比例归一化:\n%s", s)
	}
	if !strings.Contains(s, "｛注入｝＼N防逃逸") {
		t.Fatalf("ASS 控制字符未正确转义:\n%s", s)
	}
	if !strings.Contains(s, ",Gift,,0,0,0,,") {
		t.Fatalf("礼物未应用 Gift 样式:\n%s", s)
	}

	// 同秒 3 条并发弹幕应落在 3 条不同 Y 轨道，避免重叠；15.5s 后顶轨释放可重新复用
	var ys []string
	for _, line := range strings.Split(s, "\n") {
		if !strings.HasPrefix(line, "Dialogue:") {
			continue
		}
		idx := strings.Index(line, `\move(`)
		if idx < 0 {
			t.Fatalf("Dialogue 缺少 \\move: %s", line)
		}
		rest := line[idx+len(`\move(`):]
		parts := strings.Split(rest[:strings.IndexByte(rest, ')')], ",")
		if len(parts) != 4 {
			t.Fatalf("move 参数非法: %s", line)
		}
		ys = append(ys, parts[1])
	}
	if len(ys) != 4 {
		t.Fatalf("Dialogue 条数 = %d, want 4", len(ys))
	}
	if ys[0] == ys[1] || ys[1] == ys[2] || ys[0] == ys[2] {
		t.Fatalf("并发 3 条弹幕轨道冲突: ys=%v", ys)
	}
	if ys[3] != ys[0] {
		t.Fatalf("15.5s 空闲后应复用最顶层轨道: ys=%v", ys)
	}

	// 空 XML 不产出 .ass 文件
	emptyXML := filepath.Join(dir, "empty.xml")
	emptyASS := CompanionASSPath(emptyXML)
	_ = os.WriteFile(emptyXML, []byte("<?xml version=\"1.0\"?><i></i>"), 0o644)
	n2, err := ConvertXMLToASS(emptyXML, emptyASS, ASSOptions{})
	if err != nil || n2 != 0 {
		t.Fatalf("空 XML 返回 n=%d err=%v, want 0 nil", n2, err)
	}
	if _, err := os.Stat(emptyASS); !os.IsNotExist(err) {
		t.Fatal("空 XML 不应产出空 .ass 文件")
	}
}
