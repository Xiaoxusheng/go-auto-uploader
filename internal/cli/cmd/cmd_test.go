package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"upload/internal/cli/client"
	"upload/internal/cli/theme"
	"upload/internal/logx"
)

var sampleTasks = []client.BuiltinTask{
	{Platform: "Twitch", RoomID: "sakura_live", AnchorName: "sakura"},
	{Platform: "Twitch", RoomID: "fallback", AnchorName: "fallback"},
	{Platform: "Douyin", RoomID: "123", AnchorName: "爱喝旺仔"},
	{Platform: "Douyin", RoomID: "123456", AnchorName: "旺仔牛奶"},
}

func rooms(tasks []client.BuiltinTask) string {
	out := make([]string, len(tasks))
	for i, t := range tasks {
		out[i] = t.Key()
	}
	return strings.Join(out, ",")
}

func TestFindTargets(t *testing.T) {
	cases := []struct {
		target string
		want   string
	}{
		{"", "Douyin_123,Douyin_123456,Twitch_fallback,Twitch_sakura_live"},
		{"zzz", ""},
		// 主播名部分匹配：命中多个时同分的结果都保留，交给上层让用户选。
		{"旺仔", "Douyin_123,Douyin_123456"},
		{"爱喝旺仔", "Douyin_123"},
		{"s", "Twitch_sakura_live"}, // 只有 sakura 含 s（fallback 没有）
		// 房间号精确命中优先于「包含」：123 只对应 123，不带上 123456。
		{"123", "Douyin_123"},
		{"1234", "Douyin_123456"},
		// 完整键唯一确定，大小写不敏感。
		{"Douyin_123", "Douyin_123"},
		{"douyin_123", "Douyin_123"},
		{"Twitch_sakura_live", "Twitch_sakura_live"},
		// 单个字符不按房间号包含匹配，避免「1」命中所有数字房间。
		{"1", ""},
	}
	for _, c := range cases {
		if got := rooms(FindTargets(sampleTasks, c.target)); got != c.want {
			t.Errorf("FindTargets(%q) = %q, want %q", c.target, got, c.want)
		}
	}
}

func TestMatchPlatform(t *testing.T) {
	yes := [][2]string{
		{"Douyin", ""}, {"Douyin", "douyin"}, {"Douyin", "d"}, {"Douyin", "dy"}, {"Douyin", "抖音"},
		{"Bilibili", "bili"}, {"Bilibili", "b站"}, {"Bilibili", "B"},
		{"Twitch", "tw"}, {"Kuaishou", "ks"}, {"Soop", "soop"}, {"Soop", "sooplive"},
	}
	for _, c := range yes {
		if !matchPlatform(c[0], c[1]) {
			t.Errorf("matchPlatform(%q, %q) = false, want true", c[0], c[1])
		}
	}
	no := [][2]string{{"Douyin", "ks"}, {"Kuaishou", "dy"}, {"Twitch", "s"}, {"Soop", "douyinx"}, {"", "d"}}
	for _, c := range no {
		if matchPlatform(c[0], c[1]) {
			t.Errorf("matchPlatform(%q, %q) = true, want false", c[0], c[1])
		}
	}
}

func TestCanonicalPlatform(t *testing.T) {
	for in, want := range map[string]string{"dy": "Douyin", "B站": "Bilibili", "ks": "Kuaishou", "Twitch": "Twitch", "sooplive": "Soop"} {
		if got, ok := canonicalPlatform(in); !ok || got != want {
			t.Errorf("canonicalPlatform(%q) = %q, %v; want %q, true", in, got, ok, want)
		}
	}
	for _, in := range []string{"", "x", "douyinx"} {
		if _, ok := canonicalPlatform(in); ok {
			t.Errorf("canonicalPlatform(%q) 不应识别成功", in)
		}
	}
}

func TestTaskFilter(t *testing.T) {
	paused, live := theme.ClassPaused, theme.ClassLive
	tasks := []client.BuiltinTask{
		{Platform: "Douyin", RoomID: "1", Status: "录制中"},
		{Platform: "Douyin", RoomID: "2", Status: "已暂停"},
		{Platform: "Twitch", RoomID: "3", Status: "已暂停"},
	}
	if got := (taskFilter{}).apply(tasks); len(got) != 3 {
		t.Errorf("空筛选应原样返回，得到 %d 个", len(got))
	}
	if got := rooms((taskFilter{class: &paused}).apply(tasks)); got != "Douyin_2,Twitch_3" {
		t.Errorf("按「已暂停」筛选 = %q", got)
	}
	if got := rooms((taskFilter{class: &live, platform: "dy"}).apply(tasks)); got != "Douyin_1" {
		t.Errorf("按「录制中 + 抖音」筛选 = %q", got)
	}
	if got := (taskFilter{platform: "twitch"}).apply(tasks); len(got) != 1 {
		t.Errorf("按平台筛选应剩 1 个，得到 %d 个", len(got))
	}
}

func TestPlatformLabel(t *testing.T) {
	for in, want := range map[string]string{"Douyin": "抖音", "Bilibili": "B站", "Kuaishou": "快手", "Soop": "SOOP", "Twitch": "Twitch"} {
		if got := platformLabel(in); got != want {
			t.Errorf("platformLabel(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSwitchMarks(t *testing.T) {
	th := theme.New(true)
	cases := []struct {
		task client.BuiltinTask
		want string
	}{
		{client.BuiltinTask{}, "-"},
		{client.BuiltinTask{Record: true, Screenshot: true}, "录 截"},
		{client.BuiltinTask{Watermark: 1, Highlight: 1, HighlightOnly: 1, Danmaku: 1}, "水 高 只高 弹"},
		// 2 = 强制关（暗色显示）与 0 = 跟随全局（不显示）要能区分开。
		{client.BuiltinTask{Record: true, Watermark: 2, Highlight: 0}, "录 水"},
	}
	for _, c := range cases {
		if got := ansi.Strip(switchMarks(c.task, th)); got != c.want {
			t.Errorf("switchMarks(%+v) = %q, want %q", c.task, got, c.want)
		}
	}
}

func TestFormatDurationSec(t *testing.T) {
	cases := map[int64]string{-5: "0s", 0: "0s", 41: "41s", 5*60 + 41: "05m41s", 2*3600 + 5*60 + 41: "02h05m41s", 3*86400 + 4*3600: "3d 4h"}
	for in, want := range cases {
		if got := FormatDurationSec(in); got != want {
			t.Errorf("FormatDurationSec(%d) = %q, want %q", in, got, want)
		}
	}
}

func TestFormatAgo(t *testing.T) {
	now := time.Now()
	cases := []struct {
		ms   int64
		want string
	}{
		{0, "-"},
		{now.Add(-90 * time.Second).UnixMilli(), "1 分钟前"},
		{now.Add(-3 * time.Hour).UnixMilli(), "3 小时前"},
		{now.Add(-2 * 24 * time.Hour).UnixMilli(), "2 天前"},
	}
	for _, c := range cases {
		if got := FormatAgo(c.ms); got != c.want {
			t.Errorf("FormatAgo(%d) = %q, want %q", c.ms, got, c.want)
		}
	}
	if got := FormatAgo(now.UnixMilli()); got != "刚刚" {
		t.Errorf("FormatAgo(now) = %q, want 刚刚", got)
	}
	if got := FormatAgo(now.AddDate(0, -2, 0).UnixMilli()); got == "-" || strings.HasSuffix(got, "前") {
		t.Errorf("两个月前应给出具体日期时间，得到 %q", got)
	}
}

func TestFormatLogLine(t *testing.T) {
	th := theme.New(true).WithASCII(true)
	multi := formatLogLine(th, logx.Entry{Time: "2026-12-12 21:00:01", Level: "info", Message: "[BUILTIN] 第一行\n第二行"})
	lines := strings.Split(multi, "\n")
	if len(lines) != 2 {
		t.Fatalf("多行日志应保持两行，得到 %d 行", len(lines))
	}
	// 续行按时间戳宽度缩进，不会和下一条日志的开头混在一起。
	if lines[1] != "               第二行" {
		t.Errorf("续行缩进不对: %q", lines[1])
	}
	if !strings.HasPrefix(ansi.Strip(lines[0]), "12-12 21:00:01 [BUILTIN] 第一行") {
		t.Errorf("info 行去掉颜色后应为「时间 [标签] 正文」，得到 %q", ansi.Strip(lines[0]))
	}

	errLine := ansi.Strip(formatLogLine(th, logx.Entry{Time: "2026-12-12 21:00:02", Level: "error", Message: "[UPLOAD] 上传失败 boom", Error: "disk full"}))
	if errLine != "12-12 21:00:02 [ERR] [UPLOAD] 上传失败 boom  disk full" {
		t.Errorf("error 行 = %q", errLine)
	}
	if got := ansi.Strip(formatLogLine(th, logx.Entry{Time: "2026-12-12 21:00:03", Level: "warn", Message: "磁盘偏低\n"})); got != "12-12 21:00:03 [WRN] 磁盘偏低" {
		t.Errorf("warn 行 = %q", got)
	}
	// --ascii 模式去掉正文里的 Emoji，保证缺字体的终端不出现方块。
	if got := ansi.Strip(formatLogLine(th, logx.Entry{Level: "info", Message: "[BUILTIN] 🔄 已热加载 ✅"})); strings.ContainsAny(got, "🔄✅") {
		t.Errorf("--ascii 下仍残留 Emoji: %q", got)
	}
}

func TestSplitLogTag(t *testing.T) {
	cases := []struct {
		in   string
		tag  string
		rest string
		has  bool
	}{
		{"[BUILTIN] 已加载", "BUILTIN", "已加载", true},
		{"[POSE-GATE] x", "POSE-GATE", "x", true},
		{"[BUILTIN-ERROR] boom", "BUILTIN-ERROR", "boom", true},
		{"[TG-BOT_DEBUG] 1", "TG-BOT_DEBUG", "1", true},
		{"[control] 小写不算标签", "", "[control] 小写不算标签", false},
		{"[带中文] 不算标签", "", "[带中文] 不算标签", false},
		{"没有方括号", "", "没有方括号", false},
		{"[空] x", "", "[空] x", false},
		{"]倒着[ x", "", "]倒着[ x", false},
	}
	for _, c := range cases {
		tag, rest, ok := splitLogTag(c.in)
		if tag != c.tag || rest != c.rest || ok != c.has {
			t.Errorf("splitLogTag(%q) = (%q, %q, %v), want (%q, %q, %v)", c.in, tag, rest, ok, c.tag, c.rest, c.has)
		}
	}
}

func TestReadAddLines(t *testing.T) {
	args, err := readAddLines([]string{` "https://live.douyin.com/1" `, "", "https://b23.tv/abc"}, "")
	if err != nil || len(args) != 2 {
		t.Fatalf("命令行参数解析: %v, %d 行", err, len(args))
	}
	if _, err := readAddLines([]string{"live.douyin.com/1"}, ""); err == nil {
		t.Error("不带协议头的地址应报错")
	}

	path := filepath.Join(t.TempDir(), "urls.txt")
	// 文件允许带 BOM、空行、注释行与「,主播:名称」后缀，与服务端的导入格式一致。
	content := "\ufeff// 注释行\n\nhttps://live.douyin.com/2,主播:旺仔\n  https://live.douyin.com/3  \n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	lines, err := readAddLines(nil, path)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"https://live.douyin.com/2,主播:旺仔", "https://live.douyin.com/3"}
	if strings.Join(lines, "|") != strings.Join(want, "|") {
		t.Errorf("文件行 = %q, want %q", lines, want)
	}
	if _, err := readAddLines(nil, filepath.Join(t.TempDir(), "missing.txt")); err == nil {
		t.Error("文件不存在应报错")
	}
}

func TestStatusFiltersCoverAllClasses(t *testing.T) {
	for _, cls := range []theme.StatusClass{theme.ClassLive, theme.ClassIdle, theme.ClassTransient, theme.ClassPaused, theme.ClassSkipped, theme.ClassError} {
		found := false
		for _, v := range statusFilters {
			if v == cls {
				found = true
			}
		}
		if !found {
			t.Errorf("--status 没有覆盖状态大类 %v", cls)
		}
	}
}

func TestDirProgress(t *testing.T) {
	if got := dirProgress(client.DirStatus{}); got != 0 {
		t.Errorf("空目录进度应为 0，得到 %v", got)
	}
	// 有总量按体积算，否则按文件数算。
	if got := dirProgress(client.DirStatus{TotalSize: 200, UploadedSize: 100, TotalFiles: 10, UploadedFiles: 1}); got != 0.5 {
		t.Errorf("按体积算进度 = %v, want 0.5", got)
	}
	if got := dirProgress(client.DirStatus{TotalFiles: 4, UploadedFiles: 1}); got != 0.25 {
		t.Errorf("按文件数算进度 = %v, want 0.25", got)
	}
	// 已传超过总量（统计口径变化）时夹到 1，不让进度条越界。
	if got := dirProgress(client.DirStatus{TotalSize: 100, UploadedSize: 150}); got != 1 {
		t.Errorf("越界进度应夹到 1，得到 %v", got)
	}
}

func TestClosestNamesAndLevenshtein(t *testing.T) {
	if d := levenshtein("quality", "qaulity"); d != 2 {
		t.Errorf("levenshtein(quality, qaulity) = %d, want 2", d)
	}
	if d := levenshtein("画质", "画质1"); d != 1 {
		t.Errorf("中文 rune 距离 = %d, want 1", d)
	}
	near := closestNames([]string{"--quality", "--segment-time", "--save-path", "--danmaku-enable"}, "--qaulity", 3)
	if len(near) != 1 || near[0] != "--quality" {
		t.Errorf("closestNames(--qaulity) = %v, want [--quality]", near)
	}
	near2 := closestNames([]string{"workers", "dayRate", "nightRate", "rate"}, "rate", 3)
	if len(near2) != 3 {
		t.Errorf("closestNames(rate, limit=3) = %v, want 3 项", near2)
	}
}

func TestStatsView(t *testing.T) {
	th := theme.New(true).WithASCII(true)
	if got := ansi.Strip(statsView(nil, th, 100)); !strings.Contains(got, "还没有录制数据") {
		t.Errorf("空统计应给空态提示，得到 %q", got)
	}
	st := &client.RecorderStats{
		TotalSize:   "3.00 GB",
		TotalBytes:  3 << 30,
		TotalFiles:  5,
		GeneratedAt: "2026-12-12 12:00:00",
		Anchors: []client.AnchorStat{
			{Anchor: "小B", SizeBytes: 1 << 30, Size: "1.00 GB", Files: 2, Days: 1, LastRecord: "2026-12-12 10:00"},
			{Anchor: "大A", SizeBytes: 2 << 30, Size: "2.00 GB", Files: 3, Days: 2, LastRecord: "2026-12-12 11:00"},
		},
		Daily: []client.DailyStat{
			{Date: "2026-12-12", Bytes: 2 << 30, Files: 3},
			{Date: "2026-12-11", Bytes: 1 << 30, Files: 2},
		},
	}
	out := ansi.Strip(statsView(st, th, 100))
	for _, want := range []string{"3.00 GB", "5 个文件", "2 位主播", "主播占用 Top2", "大A", "小B", "近 2 天录制量", "2026-12-11", "2026-12-12"} {
		if !strings.Contains(out, want) {
			t.Errorf("statsView 应包含 %q:\n%s", want, out)
		}
	}
	// 大A 体积更大，应排在小B 前面；每日趋势段落里日期按升序（12-11 在 12-12 前）。
	if strings.Index(out, "大A") > strings.Index(out, "小B") {
		t.Errorf("主播排行应按体积降序:\n%s", out)
	}
	_, dailyPart, ok := strings.Cut(out, "近 2 天录制量")
	if !ok || strings.Index(dailyPart, "2026-12-11") > strings.Index(dailyPart, "2026-12-12") {
		t.Errorf("每日趋势应按日期升序:\n%s", out)
	}
}

func TestUploadAndHighlightViews(t *testing.T) {
	th := theme.New(true).WithASCII(true)
	up := uploadView(&uploadSnap{
		Queue: &client.QueueStatus{Waiting: 2, Uploading: 1, Success: 9, Failed: 1},
		Tasks: []client.UploadTask{
			{ID: "t1", Filename: "clip1.mp4", Size: 100 << 20, Uploaded: 50 << 20, Speed: 10 << 20, Status: "uploading"},
			{ID: "t2", Filename: "clip2.mp4", Size: 20 << 20, Uploaded: 0, Status: "failed", Error: "timeout"},
		},
	}, th, 120, 0)
	upPlain := ansi.Strip(up)
	for _, want := range []string{"上传队列", "clip1.mp4", "上传中", "50%", "10.00 MB/s", "clip2.mp4", "timeout"} {
		if !strings.Contains(upPlain, want) {
			t.Errorf("uploadView 应包含 %q:\n%s", want, upPlain)
		}
	}

	hl := highlightView(&client.HighlightSnapshot{
		Enabled: true, Running: true, GateEnabled: true, Workers: 2, Pending: 3,
		LastPass: "12:00", ScanIntervalMin: 2,
		Today:    client.HighlightToday{Analyzed: 8, Highlights: 3, Segments: 5, Failed: 1},
		Currents: []client.HighlightCurrent{{Clip: "a.ts", Streamer: "旺仔", Stage: "gate", ElapsedSec: 48}},
		QueueHead: []client.HighlightQueueItem{
			{Clip: "b.ts", Streamer: "桃子", AgeMin: 12, Claimed: true},
			{Clip: "c.ts", Streamer: "米粒", AgeMin: 5, Claimed: false},
		},
		RecentDone: []client.HighlightDoneItem{
			{Clip: "d.ts", Streamer: "旺仔", Segments: 2, Output: "d_hl.mp4", SizeMB: 18.5, AnalyzedAt: "2026-12-12 11:50:00"},
			{Clip: "e.ts", Streamer: "米粒", Err: "ffmpeg err", AnalyzedAt: "2026-12-12 11:40:00"},
		},
	}, th, 120, 0)
	hlPlain := ansi.Strip(hl)
	for _, want := range []string{"已开启", "姿态门 开", "产出高光 3 片（5 段）", "probe + > gate ~ 48s > cut o", "[认领]", "产出 2 段（18.5 MB）", "ffmpeg err"} {
		if !strings.Contains(hlPlain, want) {
			t.Errorf("highlightView 应包含 %q:\n%s", want, hlPlain)
		}
	}
}

func TestPoseViewsAndHeatmap(t *testing.T) {
	th := theme.New(true).WithASCII(true)
	detail := &client.PoseClipDetail{
		Clip:     "旺仔_2026-12-12_21-00-00_01",
		Streamer: "旺仔",
		FPS:      5,
		Frames:   160,
		Windows: []client.PoseWindow{
			{S: 0, Det: 0.9, Vis: 0.8, Face: 0.1, Ext: 0.6, Label: "dance"},
			{S: 8, Det: 0.9, Vis: 0.4, Face: 0.25, Ext: 0.3, Label: "closeup"},
			{S: 16, Det: 0.0, Vis: 0.0, Face: 0.0, Ext: 0.0, Label: "none"},
			{S: 24, Det: 0.5, Vis: 0.5, Face: 0.12, Ext: 0.4, Label: "other"},
		},
	}
	out := ansi.Strip(poseClipView(detail, th, 100))
	for _, want := range []string{"旺仔", "8s 窗彩色热力时间轴", "#%.:", "0s", "32s", "dance", "closeup", "0.90"} {
		if !strings.Contains(out, want) {
			t.Errorf("poseClipView 应包含 %q:\n%s", want, out)
		}
	}

	sum := &client.PoseSummary{
		Pool: 120, Features: 118, GoldClips: 26, TrainReady: true, DiskFreeGB: 88.5,
		Sweep: []byte(`{"generated_at":"2026-12-12 10:00","best":{"vis":0.65,"face":0.13,"det":0.25,"P":0.75,"R":0.91,"F1":0.822},"live":{"F1":0.792,"P":0.70,"R":0.91}}`),
	}
	sOut := ansi.Strip(poseSummaryView(sum, th, 100))
	for _, want := range []string{"已就绪", "片池 120", "vis 0.65 / face 0.13 / det 0.25", "0.822"} {
		if !strings.Contains(sOut, want) {
			t.Errorf("poseSummaryView 应包含 %q:\n%s", want, sOut)
		}
	}
}

func TestSortTasksForDisplay(t *testing.T) {
	in := []client.BuiltinTask{
		{RoomID: "1", Status: "已暂停"},
		{RoomID: "2", Status: "未开播等待中"},
		{RoomID: "3", Status: "花屏重录中"},
		{RoomID: "4", Status: "检测异常等待中"},
		{RoomID: "5", Status: "录制中"},
		{RoomID: "6", Status: "非录制时段"},
	}
	got := sortTasksForDisplay(in)
	wantOrder := []string{"5", "4", "3", "2", "6", "1"}
	for i, w := range wantOrder {
		if got[i].RoomID != w {
			t.Fatalf("第 %d 位应为房间 %s，实际 %s", i, w, got[i].RoomID)
		}
	}
}
