package recorder

import (
	"testing"
	"time"
)

func TestParseFlagsFromLine(t *testing.T) {
	cases := []struct {
		in       string
		rec      bool
		shot     bool
		interval int
	}{
		{"https://live.douyin.com/1,主播:甲", true, true, 0},
		{"https://live.douyin.com/1,主播:乙,录屏:0,截屏:1", false, true, 0},
		{"#https://live.douyin.com/1,主播:丙,录屏:1,截屏:0", true, false, 0},
		{"https://live.douyin.com/1,别名,录屏:0,截屏:1", false, true, 0},
		{"https://live.douyin.com/1,主播:丁,录屏:1,截屏:1,截图间隔:45", true, true, 45},
		{"https://live.douyin.com/1,截图间隔:abc", true, true, 0},
		{"https://live.douyin.com/1,截图间隔:-5", true, true, 0},
	}
	for _, c := range cases {
		_, _, room, name, _, fl := ParseLine(c.in)
		if fl.Record != c.rec || fl.Screenshot != c.shot || fl.ShotInterval != c.interval {
			t.Fatalf("%q flags=%+v", c.in, fl)
		}
		if fl.Watermark != 0 {
			t.Fatalf("%q watermark=%d, want 0(跟随全局)", c.in, fl.Watermark)
		}
		if room == "" {
			t.Fatalf("%q empty room", c.in)
		}
		_ = name
	}
}

func TestParseWatermarkFlag(t *testing.T) {
	cases := []struct {
		in string
		wm int
	}{
		{"https://live.douyin.com/1,主播:甲", 0},
		{"https://live.douyin.com/1,水印:1", 1},
		{"https://live.douyin.com/1,水印:0", 2},
		{"https://live.douyin.com/1,水印:2", 0},
		{"https://live.douyin.com/1,水印:abc", 0},
		{"#https://live.douyin.com/1,主播:乙,录屏:0,截屏:1,水印:0,截图间隔:30", 2},
	}
	for _, c := range cases {
		_, _, room, _, _, fl := ParseLine(c.in)
		if fl.Watermark != c.wm {
			t.Fatalf("%q watermark=%d, want %d", c.in, fl.Watermark, c.wm)
		}
		if room == "" {
			t.Fatalf("%q empty room", c.in)
		}
	}
}

func TestRebuildWatermarkFlag(t *testing.T) {
	in := "https://live.douyin.com/444,主播:丁,录屏:1,截屏:1"

	// 强制开写回
	out1 := RebuildLineWithFlags(in, TaskFlags{Record: true, Screenshot: true, Watermark: 1})
	if out1 != "https://live.douyin.com/444,主播:丁,录屏:1,截屏:1,水印:1" {
		t.Fatalf("rebuild wm1=%q", out1)
	}
	// 强制关写回（内部 2 对应行内 水印:0）
	out0 := RebuildLineWithFlags(in, TaskFlags{Record: true, Screenshot: true, Watermark: 2})
	if out0 != "https://live.douyin.com/444,主播:丁,录屏:1,截屏:1,水印:0" {
		t.Fatalf("rebuild wm0=%q", out0)
	}
	// 跟随全局时去掉旧后缀；零值 TaskFlags（未显式构造）同样安全
	in2 := "https://live.douyin.com/444,主播:丁,录屏:1,截屏:1,水印:0"
	out2 := RebuildLineWithFlags(in2, TaskFlags{Record: true, Screenshot: true})
	if out2 != "https://live.douyin.com/444,主播:丁,录屏:1,截屏:1" {
		t.Fatalf("rebuild wmFollow=%q", out2)
	}
}

func TestRebuildLineWithFlags(t *testing.T) {
	in := "#https://live.douyin.com/444,主播:丁,录屏:1,截屏:0"
	out := RebuildLineWithFlags(in, TaskFlags{Record: false, Screenshot: true})
	if out != "#https://live.douyin.com/444,主播:丁,录屏:0,截屏:1" {
		t.Fatalf("rebuild=%q", out)
	}

	// 显式间隔写回后缀
	out2 := RebuildLineWithFlags(in, TaskFlags{Record: false, Screenshot: true, ShotInterval: 45})
	if out2 != "#https://live.douyin.com/444,主播:丁,录屏:0,截屏:1,截图间隔:45" {
		t.Fatalf("rebuild2=%q", out2)
	}

	// 间隔归零（跟随全局）时应去掉旧后缀
	in3 := "https://live.douyin.com/444,主播:丁,录屏:1,截屏:1,截图间隔:45"
	out3 := RebuildLineWithFlags(in3, TaskFlags{Record: true, Screenshot: true})
	if out3 != "https://live.douyin.com/444,主播:丁,录屏:1,截屏:1" {
		t.Fatalf("rebuild3=%q", out3)
	}
}

func TestParseQualityAndMaxDurationFlags(t *testing.T) {
	cases := []struct {
		in          string
		quality     string
		maxDuration int
	}{
		{"https://live.douyin.com/1,主播:甲", "", 0},
		{"https://live.douyin.com/1,画质:uhd", "uhd", 0},
		{"https://live.douyin.com/1,画质:hd,录制时长:120", "hd", 120},
		{"https://live.douyin.com/1,主播:乙,录制时长:30,画质:sd", "sd", 30},
		{"https://live.douyin.com/1,画质:4k", "", 0},    // 非法档位忽略
		{"https://live.douyin.com/1,录制时长:abc", "", 0}, // 非法数值忽略
		{"https://live.douyin.com/1,录制时长:-5", "", 0},  // 负数忽略
		{"https://live.douyin.com/1,录制时长:0", "", 0},   // 0 = 不限制
		{"#https://live.douyin.com/1,录屏:0,画质:hd,录制时长:60", "hd", 60},
	}
	for _, c := range cases {
		_, _, room, _, _, fl := ParseLine(c.in)
		if fl.Quality != c.quality || fl.MaxDuration != c.maxDuration {
			t.Fatalf("%q quality=%q maxDuration=%d, want %q/%d", c.in, fl.Quality, fl.MaxDuration, c.quality, c.maxDuration)
		}
		if room == "" {
			t.Fatalf("%q empty room", c.in)
		}
	}
}

func TestRebuildQualityAndMaxDurationFlags(t *testing.T) {
	in := "https://live.douyin.com/444,主播:丁,录屏:1,截屏:1"

	// 覆盖画质 + 时长写回
	out1 := RebuildLineWithFlags(in, TaskFlags{Record: true, Screenshot: true, Quality: "hd", MaxDuration: 90})
	if out1 != "https://live.douyin.com/444,主播:丁,录屏:1,截屏:1,画质:hd,录制时长:90" {
		t.Fatalf("rebuild q+md=%q", out1)
	}

	// 回到跟随全局/不限制时旧后缀应被剥掉
	in2 := "https://live.douyin.com/444,主播:丁,录屏:1,截屏:1,画质:hd,录制时长:90"
	out2 := RebuildLineWithFlags(in2, TaskFlags{Record: true, Screenshot: true})
	if out2 != "https://live.douyin.com/444,主播:丁,录屏:1,截屏:1" {
		t.Fatalf("rebuild follow=%q", out2)
	}

	// 带暂停前缀与截图间隔时写回位置正确
	in3 := "#https://live.douyin.com/444,主播:丁,截图间隔:30"
	out3 := RebuildLineWithFlags(in3, TaskFlags{Record: true, Screenshot: true, ShotInterval: 30, Quality: "sd", MaxDuration: 45})
	if out3 != "#https://live.douyin.com/444,主播:丁,录屏:1,截屏:1,截图间隔:30,画质:sd,录制时长:45" {
		t.Fatalf("rebuild3=%q", out3)
	}

	// 写回结果必须能原样解析回同样的 flags（往返一致）
	_, _, _, _, _, fl := ParseLine(out3)
	if fl.Quality != "sd" || fl.MaxDuration != 45 || fl.ShotInterval != 30 || !fl.Record || !fl.Screenshot {
		t.Fatalf("roundtrip flags=%+v", fl)
	}
}

// 单主播切片时长：解析、写回与往返一致性。
// 切片由 ffmpeg 原生 -segment_time 完成，不影响 MaxDuration（那才是整场停录）。
func TestParseAndRebuildSegmentTime(t *testing.T) {
	cases := []struct {
		in      string
		segment int
	}{
		{"https://live.douyin.com/1,主播:甲", 0}, // 缺省跟随全局
		{"https://live.douyin.com/1,切片:30", 30},
		{"https://live.douyin.com/1,主播:乙,切片:60,画质:hd", 60},
		{"https://live.douyin.com/1,切片:abc", 0}, // 非法忽略
		{"https://live.douyin.com/1,切片:-5", 0},  // 负数忽略
		{"https://live.douyin.com/1,切片:0", 0},   // 0 = 跟随全局
		{"#https://live.douyin.com/1,录屏:0,切片:120", 120},
	}
	for _, c := range cases {
		_, _, room, _, _, fl := ParseLine(c.in)
		if fl.SegmentTime != c.segment {
			t.Fatalf("%q segment=%d, want %d", c.in, fl.SegmentTime, c.segment)
		}
		if room == "" {
			t.Fatalf("%q empty room", c.in)
		}
	}

	// 写回：切片与录制时长是两个独立后缀，必须共存且互不覆盖
	in := "https://live.douyin.com/444,主播:丁,录屏:1,截屏:1"
	out := RebuildLineWithFlags(in, TaskFlags{Record: true, Screenshot: true, SegmentTime: 45, MaxDuration: 240})
	want := "https://live.douyin.com/444,主播:丁,录屏:1,截屏:1,录制时长:240,切片:45"
	if out != want {
		t.Fatalf("rebuild=%q, want %q", out, want)
	}
	// 往返一致
	_, _, _, _, _, fl := ParseLine(out)
	if fl.SegmentTime != 45 || fl.MaxDuration != 240 {
		t.Fatalf("roundtrip flags=%+v", fl)
	}
	// 回到跟随全局时旧后缀被剥掉
	back := RebuildLineWithFlags(out, TaskFlags{Record: true, Screenshot: true})
	if back != "https://live.douyin.com/444,主播:丁,录屏:1,截屏:1" {
		t.Fatalf("rebuild follow=%q", back)
	}
	// 仅设切片、不设录制时长时，切片后缀必须能单独写回
	out2 := RebuildLineWithFlags(in, TaskFlags{Record: true, Screenshot: true, SegmentTime: 20})
	if out2 != "https://live.douyin.com/444,主播:丁,录屏:1,截屏:1,切片:20" {
		t.Fatalf("rebuild segment-only=%q", out2)
	}
}

func TestParseWindowFlag(t *testing.T) {
	cases := []struct {
		in     string
		window string
	}{
		{"https://live.douyin.com/1,主播:甲", ""},
		{"https://live.douyin.com/1,时段:20:00-24:00", "20:00-24:00"},
		{"https://live.douyin.com/1,时段:20:00-02:00", "20:00-02:00"},
		{"https://live.douyin.com/1,主播:乙,时段:08:30-12:00,录制时长:60", "08:30-12:00"},
		{"https://live.douyin.com/1,时段:8:0-12:00", "08:00-12:00"}, // 宽松解析并归一化
		{"https://live.douyin.com/1,时段:25:00-26:00", ""},          // 越界忽略
		{"https://live.douyin.com/1,时段:abc-def", ""},              // 非法忽略
		{"https://live.douyin.com/1,时段:10:00-10:00", ""},          // 起止相同视为无效
		{"https://live.douyin.com/1,时段:10:00", ""},                // 缺结束忽略
	}
	for _, c := range cases {
		_, _, room, _, _, fl := ParseLine(c.in)
		if fl.Window != c.window {
			t.Fatalf("%q window=%q, want %q", c.in, fl.Window, c.window)
		}
		if room == "" {
			t.Fatalf("%q empty room", c.in)
		}
	}
}

func TestInRecordingWindow(t *testing.T) {
	mk := func(h, m int) time.Time { return time.Date(2026, 9, 13, h, m, 0, 0, time.Local) }

	// 空/非法窗口 = 不限制
	if !inRecordingWindow("", mk(3, 0)) || !inRecordingWindow("abc", mk(3, 0)) {
		t.Fatal("empty/invalid window must not restrict")
	}
	// 普通窗口含头不含尾
	if !inRecordingWindow("20:00-24:00", mk(20, 0)) || !inRecordingWindow("20:00-24:00", mk(23, 59)) {
		t.Fatal("in-window start..end-1")
	}
	if inRecordingWindow("20:00-24:00", mk(19, 59)) || inRecordingWindow("20:00-24:00", mk(0, 0)) {
		t.Fatal("out-of-window")
	}
	// 跨午夜窗口
	if !inRecordingWindow("20:00-02:00", mk(21, 0)) || !inRecordingWindow("20:00-02:00", mk(1, 30)) {
		t.Fatal("overnight in-window")
	}
	if inRecordingWindow("20:00-02:00", mk(12, 0)) || inRecordingWindow("20:00-02:00", mk(2, 0)) {
		t.Fatal("overnight out-of-window")
	}
}

func TestRebuildWindowFlag(t *testing.T) {
	in := "https://live.douyin.com/444,主播:丁,录屏:1,截屏:1"
	out := RebuildLineWithFlags(in, TaskFlags{Record: true, Screenshot: true, Window: "20:00-24:00"})
	if out != "https://live.douyin.com/444,主播:丁,录屏:1,截屏:1,时段:20:00-24:00" {
		t.Fatalf("rebuild window=%q", out)
	}
	// 回到全天时旧后缀被剥掉
	in2 := "#https://live.douyin.com/444,主播:丁,时段:20:00-24:00"
	out2 := RebuildLineWithFlags(in2, TaskFlags{Record: true, Screenshot: true})
	if out2 != "#https://live.douyin.com/444,主播:丁,录屏:1,截屏:1" {
		t.Fatalf("rebuild follow=%q", out2)
	}
	// 往返一致
	_, _, _, _, _, fl := ParseLine(out)
	if fl.Window != "20:00-24:00" || !fl.Record || !fl.Screenshot {
		t.Fatalf("roundtrip flags=%+v", fl)
	}
}

func TestExtractRoomID(t *testing.T) {
	if ExtractRoomID("https://live.douyin.com/12345") != "12345" {
		t.Fatal("douyin room")
	}
	if ExtractRoomID("https://play.sooplive.co.kr/foo/0") != "foo" {
		t.Fatal("soop channel")
	}
}

func TestIsLiveStatus(t *testing.T) {
	if !IsLiveStatus("录制中") || !IsLiveStatus("截屏中") || IsLiveStatus("监控中") {
		t.Fatal("live status")
	}
}

func TestParseAndRebuildTitleBlockAndDanmaku(t *testing.T) {
	in := "https://live.douyin.com/444,主播:小鹿,录屏:1,截屏:1"
	out := RebuildLineWithFlags(in, TaskFlags{
		Record:     true,
		Screenshot: true,
		TitleBlock: "带货，挂机\n回放",
		Danmaku:    1,
	})
	want := "https://live.douyin.com/444,主播:小鹿,录屏:1,截屏:1,过滤词:带货|挂机|回放,弹幕:1"
	if out != want {
		t.Fatalf("rebuild = %q, want %q", out, want)
	}

	_, platform, room, name, _, fl := ParseLine(out)
	if platform != "Douyin" || room != "444" || name != "小鹿" || fl.TitleBlock != "带货|挂机|回放" || fl.Danmaku != 1 {
		t.Fatalf("roundtrip failed: p=%q r=%q n=%q fl=%+v", platform, room, name, fl)
	}

	// 强制关闭弹幕写回 弹幕:0，清空过滤词后应剥掉后缀
	out2 := RebuildLineWithFlags(out, TaskFlags{Record: true, Screenshot: true, Danmaku: 2})
	if out2 != "https://live.douyin.com/444,主播:小鹿,录屏:1,截屏:1,弹幕:0" {
		t.Fatalf("rebuild2 = %q", out2)
	}
	_, _, _, _, _, fl2 := ParseLine(out2)
	if fl2.TitleBlock != "" || fl2.Danmaku != 2 {
		t.Fatalf("roundtrip2 failed: %+v", fl2)
	}
}

func TestMatchBlockedTitle(t *testing.T) {
	if kw, hit := matchBlockedTitle("今晚练舞不带货？", "回放,挂机", "带货|睡觉"); !hit || kw != "带货" {
		t.Fatalf("应命中单主播词「带货」，实际 kw=%q hit=%v", kw, hit)
	}
	if kw, hit := matchBlockedTitle("LIVE Replay 录播回放", "replay,带货", ""); !hit || kw != "replay" {
		t.Fatalf("应大小写不敏感命中 replay，实际 kw=%q hit=%v", kw, hit)
	}
	if kw, hit := matchBlockedTitle("今晚跳新舞", "回放,带货,挂机", "睡觉"); hit {
		t.Fatalf("正常标题不应被过滤，实际命中 %q", kw)
	}
	if _, hit := matchBlockedTitle("", "回放,带货", "挂机"); hit {
		t.Fatal("空标题不应误过滤")
	}
}
