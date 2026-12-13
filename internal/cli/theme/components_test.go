package theme

import (
	"bytes"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// lineWidths 返回去掉 ANSI 后每一行的显示宽度（含行尾空格），用于断言对齐。
func lineWidths(s string) []int {
	var out []int
	for _, line := range strings.Split(ansi.Strip(s), "\n") {
		out = append(out, ansi.StringWidth(line))
	}
	return out
}

// assertEqualWidths 断言每一行等宽。只适用于每行行尾都顶到右边界的表格：
// 列表模式（各行补齐），或最后一列右对齐的普通表格。普通表格的最后一列不补齐
// （见 Table.Render），左对齐时行尾长短不一，对齐要用 assertSameStart 来验。
func assertEqualWidths(t *testing.T, s string, want int) {
	t.Helper()
	for i, w := range lineWidths(s) {
		if w != want {
			t.Errorf("第 %d 行宽度 %d，应为 %d（中文/图标对齐被撑歪）:\n%s", i, w, want, ansi.Strip(s))
			break
		}
	}
}

// assertFits 断言没有任何一行超过 limit 列（0 表示不检查）。
func assertFits(t *testing.T, s string, limit int) {
	t.Helper()
	if limit <= 0 {
		return
	}
	for i, w := range lineWidths(s) {
		if w > limit {
			t.Errorf("第 %d 行宽度 %d，超过 %d 列:\n%s", i, w, limit, ansi.Strip(s))
			return
		}
	}
}

// columnOf 返回 text 在 line 里的起始列（按显示宽度算）；找不到返回 -1。
func columnOf(line, text string) int {
	i := strings.Index(line, text)
	if i < 0 {
		return -1
	}
	return ansi.StringWidth(line[:i])
}

// assertSameStart 断言 textA 在第 a 行、textB 在第 b 行从同一列开始：
// 这是「列边界对齐」的直接证据，不依赖行尾是否补齐。
func assertSameStart(t *testing.T, s string, a int, textA string, b int, textB string) {
	t.Helper()
	lines := strings.Split(ansi.Strip(s), "\n")
	if a >= len(lines) || b >= len(lines) {
		t.Fatalf("只有 %d 行，取不到第 %d / %d 行:\n%s", len(lines), a, b, ansi.Strip(s))
	}
	x, y := columnOf(lines[a], textA), columnOf(lines[b], textB)
	if x < 0 || y < 0 || x != y {
		t.Errorf("%q 应与 %q 从同一列开始，实际分别在第 %d / %d 列:\n%s", textB, textA, y, x, ansi.Strip(s))
	}
}

func TestTableAlignsCJKAndIcons(t *testing.T) {
	th := New(true)
	tb := Table{
		Columns: []Column{{Title: "平台"}, {Title: "主播名称"}, {Title: "状态"}, {Title: "体积", Right: true}},
		Rows: [][]string{
			{th.Paint(th.PlatformColor("Douyin"), "[抖音]"), "爱喝旺仔", th.StatusBadge("录制中"), "2.61 GB"},
			{"[Twitch]", "sakura_live", th.StatusBadge("检测异常等待中"), "0 B"},
			{"[B站]", "星野", th.StatusBadge("花屏重录中"), "5.42 GB"},
		},
	}
	out := tb.Render(th, 0)
	lines := strings.Split(out, "\n")
	if len(lines) != 5 {
		t.Fatalf("应有 表头+分隔线+3 行，共 5 行，实际 %d:\n%s", len(lines), out)
	}
	assertEqualWidths(t, out, lineWidths(out)[0])
	// 右对齐的数值列：数值应贴着最右边界。
	last := ansi.Strip(lines[4])
	if !strings.HasSuffix(last, "5.42 GB") {
		t.Errorf("数值列应右对齐到行尾，实际行尾为 %q", last[len(last)-12:])
	}
	if !strings.Contains(out, "● REC 录制中") {
		t.Errorf("录制中应渲染为实心徽章文案，实际:\n%s", ansi.Strip(out))
	}
}

func TestTableSelectedRowKeepsWidth(t *testing.T) {
	th := New(true)
	for _, width := range []int{0, 40} {
		tb := Table{
			Columns:    []Column{{Title: "主播"}, {Title: "状态"}},
			Rows:       [][]string{{"爱喝旺仔", th.StatusBadge("录制中")}, {"米粒", "监控中"}},
			ShowCursor: true,
			Selected:   1,
		}
		out := tb.Render(th, width)
		assertEqualWidths(t, out, lineWidths(out)[0])
		if width > 0 && lineWidths(out)[0] > width {
			t.Errorf("带选中行时表宽 %d 超过终端宽度 %d", lineWidths(out)[0], width)
		}
		if !strings.Contains(ansi.Strip(out), "\n▸ 米粒") {
			t.Errorf("选中行前应有光标 ▸:\n%s", ansi.Strip(out))
		}
	}
}

func TestPlainTableHasNoCursor(t *testing.T) {
	// 零值 Table 不能把第一行画成选中态。
	out := ansi.Strip(Table{Columns: []Column{{Title: "主播"}}, Rows: [][]string{{"爱喝旺仔"}}}.Render(New(true), 0))
	if strings.Contains(out, "▸") || strings.Contains(out, "> ") {
		t.Errorf("未开启 ShowCursor 的表格不应出现光标:\n%s", out)
	}
}

func TestPlainTableHasNoTrailingSpaces(t *testing.T) {
	th := New(true)
	// 最后一列比列宽短：普通表格不补齐，输出接管道时不带尾随空白；列边界不受影响。
	tb := Table{
		Columns: []Column{{Title: "主播"}, {Title: "状态", Max: 12}},
		Rows:    [][]string{{"爱喝旺仔", "录制中"}, {"米粒", "检测异常"}},
	}
	out := tb.Render(th, 0)
	for i, line := range strings.Split(out, "\n") {
		if strings.HasSuffix(ansi.Strip(line), " ") {
			t.Errorf("第 %d 行末尾有多余空格: %q", i, ansi.Strip(line))
		}
	}
	assertSameStart(t, out, 0, "状态", 2, "录制中")
	assertSameStart(t, out, 0, "状态", 3, "检测异常")
}

func TestTableNarrowsThenDropsOptionalColumns(t *testing.T) {
	th := New(true)
	long := strings.Repeat("很长的标题内容", 6)
	newTable := func() Table {
		return Table{
			Columns: []Column{{Title: "主播", Min: 6}, {Title: "状态"}, {Title: "标题", Optional: true}, {Title: "错误", Optional: true}},
			Rows:    [][]string{{"爱喝旺仔", "录制中", long, long}},
		}
	}

	// 30 列：次要列收到 8 列宽仍差一点，丢掉最右的「错误」；核心列保持完整。
	narrow := newTable().Render(th, 30)
	assertFits(t, narrow, 30)
	assertSameStart(t, narrow, 0, "状态", 2, "录制中")
	assertSameStart(t, narrow, 0, "标题", 2, "很长的…")
	plain := ansi.Strip(narrow)
	if strings.Contains(plain, "错误") {
		t.Errorf("30 列下应丢弃最右的次要列「错误」:\n%s", plain)
	}
	for _, want := range []string{"爱喝旺仔", "录制中"} {
		if !strings.Contains(plain, want) {
			t.Errorf("30 列下核心列 %q 应完整显示，不应被压成省略号:\n%s", want, plain)
		}
	}

	// 20 列：次要列全丢，只剩主播与状态。
	tiny := newTable().Render(th, 20)
	assertFits(t, tiny, 20)
	assertSameStart(t, tiny, 0, "状态", 2, "录制中")
	plain = ansi.Strip(tiny)
	if strings.Contains(plain, "错误") || strings.Contains(plain, "标题") {
		t.Errorf("20 列下应丢弃全部次要列:\n%s", plain)
	}
	for _, want := range []string{"爱喝旺仔", "录制中"} {
		if !strings.Contains(plain, want) {
			t.Errorf("20 列下必须完整保留 %q:\n%s", want, plain)
		}
	}

	// 只差 1 列时：收窄次要列 1 列即可，不该直接丢列。
	almost := Table{
		Columns: []Column{{Title: "主播"}, {Title: "状态"}, {Title: "标题", Optional: true}},
		Rows:    [][]string{{"爱喝旺仔", "录制中", "今晚热舞专场"}},
	}
	// 自然宽度 8 + 6 + 12 + 4 = 30，给 29 列。
	out := ansi.Strip(almost.Render(th, 29))
	if !strings.Contains(out, "标题") || strings.Contains(out, "今晚热舞专场") {
		t.Errorf("只差 1 列时应保留次要列并截 1 个字，实际:\n%s", out)
	}
}

func TestPanelKeepsWidthAndWraps(t *testing.T) {
	for _, ascii := range []bool{false, true} {
		th := New(true).WithASCII(ascii)
		body := strings.Repeat("今晚热舞专场", 12)
		out := th.Panel("运行概览", body, 40, th.Primary())
		if n := len(lineWidths(out)); n < 3 {
			t.Fatalf("卡片至少应有 上边框+正文+下边框，ascii=%v:\n%s", ascii, out)
		}
		assertEqualWidths(t, out, 40)
		// 标题过长也不能撑破卡片。
		assertEqualWidths(t, th.Panel("这是一个特别特别特别特别特别长的卡片标题", "内容", 30, th.Primary()), 30)
		assertEqualWidths(t, th.Panel("", "内容", 12, th.Primary()), 12)
	}
}

func TestFitTruncatesByDisplayWidth(t *testing.T) {
	cases := []struct {
		in   string
		w    int
		want string
	}{
		{"abc", 3, "abc"},
		{"abcdef", 4, "abc…"},
		{"爱喝旺仔跳舞", 5, "爱喝…"},
		{"爱喝旺仔跳舞", 7, "爱喝旺…"},
		{"", 3, ""},
		{"ab", 0, ""},
	}
	for _, c := range cases {
		if got := Fit(c.in, c.w); got != c.want {
			t.Errorf("Fit(%q, %d) = %q, want %q", c.in, c.w, got, c.want)
		}
	}
}

func TestStatusBadgesCoverAllKnownStatuses(t *testing.T) {
	statuses := []string{
		"录制中", "截屏中", "监控中", "初始化中", "未开播等待中",
		"断流缓冲中", "配置重载中", "花屏重录中", "假死重连中", "切换存储中",
		"已暂停", "非录制时段", "已录满时长上限", "标题已过滤",
		"检测异常等待中", "目录创建失败", "磁盘空间不足",
	}
	for _, s := range statuses {
		if ClassOf(s) == ClassUnknown {
			t.Errorf("状态 %q 未归入任何大类", s)
		}
		badge := ansi.Strip(New(false).StatusBadge(s))
		if strings.TrimSpace(badge) == "" {
			t.Errorf("状态 %q 的徽章为空", s)
		}
	}
	// 未知状态不能崩，也不能被误判成正常态。
	if ClassOf("随便什么新状态") != ClassUnknown {
		t.Error("未知状态应归为 ClassUnknown")
	}
	if got := ansi.Strip(New(false).StatusBadge("新状态")); got != "• 新状态" {
		t.Errorf("未知状态应原样透出，实际 %q", got)
	}
}

// unicodeSymbols 默认图标集里全部非 ASCII 符号。
func unicodeSymbols() string {
	ic := Unicode
	return ic.Rec + ic.Idle + ic.Shot + ic.Busy + ic.Pause + ic.Skip + ic.Error + ic.OK + ic.Warn +
		ic.Cursor + ic.Bullet + ic.Star + ic.BarFull + ic.BarEmpty + strings.Join(ic.Spark[:], "") +
		ic.HeatDance + ic.HeatCloseup + ic.HeatNone + ic.HeatOther +
		ic.TopLeft + ic.TopRight + ic.BottomLeft + ic.BottomRight + ic.Horizontal + ic.Vertical
}

func TestASCIIModeEmitsNoUnicodeSymbols(t *testing.T) {
	th := New(true).WithASCII(true)
	sample := th.StatusBadge("录制中") + th.HealthBadge("invalid") + th.Bar(0.5, 10, th.Success()) +
		th.Spark([]float64{1, 5, 3}, th.Accent()) + th.Heat("dance") + th.Heat("none") +
		th.Panel("设置", "内容", 20, th.Primary()) +
		Table{Columns: []Column{{Title: "状态"}}, Rows: [][]string{{"录制中"}}, ShowCursor: true}.Render(th, 0)
	for _, r := range unicodeSymbols() {
		if r >= 0x80 && strings.ContainsRune(ansi.Strip(sample), r) {
			t.Errorf("--ascii 模式下仍出现了 Unicode 符号 %q: %s", r, ansi.Strip(sample))
			break
		}
	}
}

func TestDetectDark(t *testing.T) {
	t.Setenv("UCLI_THEME", "light")
	if DetectDark() {
		t.Error("UCLI_THEME=light 应判定为浅色")
	}
	t.Setenv("UCLI_THEME", "DARK")
	if !DetectDark() {
		t.Error("UCLI_THEME=dark 应判定为深色（大小写不敏感）")
	}
	t.Setenv("UCLI_THEME", "")
	t.Setenv("COLORFGBG", "15;7")
	if DetectDark() {
		t.Error("COLORFGBG=15;7 背景色 7（白）应判定为浅色")
	}
	t.Setenv("COLORFGBG", "0;15")
	if DetectDark() {
		t.Error("COLORFGBG=0;15 背景色 15（亮白）应判定为浅色")
	}
	t.Setenv("COLORFGBG", "15;0;4")
	if !DetectDark() {
		t.Error("COLORFGBG=15;0;4 末段背景色 4 应判定为深色")
	}
	t.Setenv("COLORFGBG", "garbage")
	if !DetectDark() {
		t.Error("COLORFGBG 非法时应回落默认深色")
	}
	t.Setenv("COLORFGBG", "")
	if !DetectDark() {
		t.Error("无任何线索时应默认深色")
	}
}

func TestNoColorSinkAndHeatBar(t *testing.T) {
	// 验证 --no-color 下所有视觉组件（表格、17 种状态徽章、热力条、Sparkline、卡片）
	// 均零 ANSI 转义符，且在 --ascii 与窄宽度下中文不溢出。
	for _, ascii := range []bool{false, true} {
		th := New(true).WithASCII(ascii)
		var heat strings.Builder
		labels := []string{"dance", "dance", "closeup", "none", "other", "dance", "none"}
		for _, lb := range labels {
			heat.WriteString(th.Heat(lb))
		}
		if got := ansi.StringWidth(ansi.Strip(heat.String())); got != len(labels) {
			t.Errorf("热力条宽度 = %d, want %d (ascii=%v)", got, len(labels), ascii)
		}

		tb := Table{
			Columns: []Column{{Title: "主播"}, {Title: "状态"}, {Title: "热力条", Optional: true}},
			Rows: [][]string{
				{"爱喝旺仔", th.StatusBadge("录制中"), heat.String()},
				{"星野", th.StatusBadge("花屏重录中"), th.Spark([]float64{1, 4, 2, 8}, th.Accent())},
				{"测试主播很长很长的名称", th.StatusBadge("磁盘空间不足"), th.Bar(0.75, 10, th.Success())},
			},
		}
		rendered := strings.Join([]string{
			tb.Render(th, 48),
			th.Panel("高光热力", "中文正文 "+heat.String(), 36, th.Primary()),
		}, "\n")
		assertFits(t, tb.Render(th, 48), 48)
		assertFits(t, th.Panel("高光热力", "中文正文 "+heat.String(), 36, th.Primary()), 36)

		var buf bytes.Buffer
		sink := NewSink(&buf, SinkOptions{NoColor: true})
		if _, err := sink.WriteString(rendered); err != nil {
			t.Fatalf("NoColor Sink 写入失败: %v", err)
		}
		plain := buf.String()
		if strings.Contains(plain, "\x1b") {
			t.Errorf("--no-color 输出仍含 ANSI 转义符 (ascii=%v): %q", ascii, plain)
		}
		if ascii {
			for _, r := range unicodeSymbols() {
				if r >= 0x80 && strings.ContainsRune(plain, r) {
					t.Errorf("--no-color --ascii 下残留 Unicode 符号 %q", r)
					break
				}
			}
		}
	}
}

func TestFitTailAndPanelBox(t *testing.T) {
	// 监控目录路径保留尾部中文名称，不再截成相同前缀。
	if got := FitTail("/home/file/static/抖音直播", 14); !strings.HasSuffix(got, "抖音直播") || Width(got) > 14 {
		t.Errorf("FitTail 应保留尾部目录名且不超宽，实际 %q (w=%d)", got, Width(got))
	}
	if got := New(true).WithASCII(true).FitTail("/home/file/static/SOOP", 12); !strings.HasPrefix(got, "...") || !strings.HasSuffix(got, "SOOP") {
		t.Errorf("ASCII FitTail 应以 ... 开头并保留 SOOP，实际 %q", got)
	}
	// PanelBox 定高并排严格对齐。
	th := New(true)
	left := th.PanelBox("左卡", "5 条", "第一行", 30, 6, th.Border(), th.Text())
	right := th.PanelBox("右卡", "100%", "1\n2\n3\n4\n5\n6\n7", 30, 6, th.Primary(), th.Text())
	if len(strings.Split(left, "\n")) != 6 || len(strings.Split(right, "\n")) != 6 {
		t.Fatalf("PanelBox 定高 6 应严格输出 6 行，实际 left=%d right=%d", len(strings.Split(left, "\n")), len(strings.Split(right, "\n")))
	}
	assertEqualWidths(t, left, 30)
	assertEqualWidths(t, right, 30)
}
