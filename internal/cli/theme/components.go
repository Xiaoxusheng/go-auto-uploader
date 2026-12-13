package theme

import (
	"image/color"
	"math"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// Width 返回字符串的显示宽度（忽略 ANSI 转义，中文等宽字符按 2 列计）。
func Width(s string) int { return ansi.StringWidth(s) }

// Fit 把字符串截断到显示宽度 w；超出部分以省略号结尾。
func Fit(s string, w int) string {
	if w <= 0 {
		return ""
	}
	return ansi.Truncate(s, w, "…")
}

// Fit 按当前主题截断字符串：--ascii 模式下省略号降级为 "..."。
func (t Theme) Fit(s string, w int) string {
	if w <= 0 {
		return ""
	}
	if t.ASCII {
		if w <= 3 {
			return ansi.Truncate(s, w, "")
		}
		return ansi.Truncate(s, w, "...")
	}
	return ansi.Truncate(s, w, "…")
}

// FitTail 把路径类字符串从左侧截断到显示宽度 w，保留尾部最关键的目录名或文件名。
// 避免 "/home/file/static/抖音直播" 和 "/home/file/static/SOOP" 都变成 "/home/file/stat…"。
func FitTail(s string, w int) string {
	return fitTailWith(s, w, "…")
}

// FitTail 按当前主题（Unicode 或 ASCII）从左侧截断路径，保留尾部目录名。
func (t Theme) FitTail(s string, w int) string {
	if t.ASCII {
		return fitTailWith(s, w, "...")
	}
	return fitTailWith(s, w, "…")
}

func fitTailWith(s string, w int, ellipsis string) string {
	if w <= 0 {
		return ""
	}
	plain := ansi.Strip(s)
	if ansi.StringWidth(plain) <= w {
		return s
	}
	ew := ansi.StringWidth(ellipsis)
	if w <= ew {
		return strings.Repeat(".", w)
	}
	runes := []rune(plain)
	budget := w - ew
	cur := 0
	start := len(runes)
	for i := len(runes) - 1; i >= 0; i-- {
		rw := ansi.StringWidth(string(runes[i]))
		if cur+rw > budget {
			break
		}
		cur += rw
		start = i
	}
	return ellipsis + string(runes[start:])
}

// Pad 在右侧补空格到显示宽度 w；已经不短于 w 时原样返回。
func Pad(s string, w int) string {
	if n := ansi.StringWidth(s); n < w {
		return s + strings.Repeat(" ", w-n)
	}
	return s
}

// Clamp 把比例夹到 [0,1]；NaN 按 0 处理。
func Clamp(ratio float64) float64 {
	if math.IsNaN(ratio) || ratio < 0 {
		return 0
	}
	if ratio > 1 {
		return 1
	}
	return ratio
}

// StripEmoji 去掉文本里的 Emoji 及其变体选择符（FE0F）、零宽连接符（200D）、
// 键帽组合符（20E3）。
//
// --ascii 模式下用：缺 Emoji 字体的终端会把它们画成方块，而且实际占宽与
// StringWidth 的估算不一致，会把表格列撑歪。只处理非 ASCII 字符——数字、#、*
// 也能当 Emoji 基础字符，但它们首先就是正文。
func StripEmoji(s string) string {
	if !strings.ContainsFunc(s, func(r rune) bool { return r > 0x7F }) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if r > 0x7F && (r == 0xFE0F || r == 0x200D || r == 0x20E3 || isEmojiRune(r)) {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// emojiRanges 具有 Emoji 属性的码位区间（不含 ASCII 与 © ®），按 Unicode 的
// emoji-data.txt 整理。标准库没有现成的区间表，这里列出实际会用到的范围。
var emojiRanges = [...][2]rune{
	{0x203C, 0x203C}, {0x2049, 0x2049}, // ‼ ⁉
	{0x2122, 0x2122}, {0x2139, 0x2139}, // ™ ℹ
	{0x2194, 0x21AA},                   // 双向箭头等
	{0x231A, 0x231B}, {0x2328, 0x2328}, // ⌚ ⌛ ⌨
	{0x23CF, 0x23FA},                                                       // ⏏ ⏰ …
	{0x24C2, 0x24C2},                                                       // Ⓜ
	{0x25AA, 0x25AB}, {0x25B6, 0x25B6}, {0x25C0, 0x25C0}, {0x25FB, 0x25FE}, // ▪ ▫ ▶ ◀ ◻ ◼
	{0x2600, 0x27BF},                   // 杂项符号、丁贝符号：☀ ⚡ ✅ ❌ ⬆ ⭐ …
	{0x2934, 0x2935}, {0x2B00, 0x2BFF}, // ⤴ ⤵ 与杂项符号及箭头
	{0x3030, 0x3030}, {0x303D, 0x303D}, {0x3297, 0x3297}, {0x3299, 0x3299}, // 〰 〽 ㊗ ㊙
	{0x1F000, 0x1FAFF}, // 麻将、多米诺、表情、杂项图形及象形文字补充等
	{0x1FC00, 0x1FFFD}, // 符号及象形文字扩展甲
}

// isEmojiRune 判断码位是否落在 Emoji 区间内。
func isEmojiRune(r rune) bool {
	for _, seg := range &emojiRanges {
		if r >= seg[0] && r <= seg[1] {
			return true
		}
	}
	return false
}

// SideBySide 把若干文本块从左到右并排（顶对齐），块与块之间留 gap 列。
// 宽度不足并排时由调用方改成上下堆叠，这里不做判断。
func SideBySide(gap int, blocks ...string) string {
	if gap < 1 {
		gap = 2
	}
	padded := make([]string, len(blocks))
	for i, b := range blocks {
		if i < len(blocks)-1 {
			b = lipgloss.NewStyle().MarginRight(gap).Render(b)
		}
		padded[i] = b
	}
	return lipgloss.JoinHorizontal(lipgloss.Top, padded...)
}

// oneline 把控制字符换成空格并去掉首尾空白，保证单元格只占一行。
func oneline(s string) string {
	return strings.TrimSpace(strings.NewReplacer("\r", " ", "\n", " ", "\t", "  ").Replace(s))
}

// —— 状态徽章 ——

// StatusClass 录制状态大类，供筛选与计数使用。
type StatusClass int

// 状态大类。
const (
	ClassUnknown StatusClass = iota
	ClassLive
	ClassIdle
	ClassTransient
	ClassPaused
	ClassSkipped
	ClassError
)

// String 返回大类的短名。
func (c StatusClass) String() string {
	switch c {
	case ClassLive:
		return "录制中"
	case ClassIdle:
		return "监控中"
	case ClassTransient:
		return "过渡中"
	case ClassPaused:
		return "已暂停"
	case ClassSkipped:
		return "已跳过"
	case ClassError:
		return "异常"
	}
	return "未知"
}

// ClassOf 把后端 status 原值归入大类。
// 取值见 internal/recorder/builtin_status.go、builtin_monitor.go、builtin_ffmpeg.go。
func ClassOf(status string) StatusClass {
	switch status {
	case "录制中", "截屏中":
		return ClassLive
	case "监控中", "初始化中", "未开播等待中":
		return ClassIdle
	case "断流缓冲中", "配置重载中", "花屏重录中", "假死重连中", "切换存储中":
		return ClassTransient
	case "已暂停":
		return ClassPaused
	case "非录制时段", "已录满时长上限", "标题已过滤":
		return ClassSkipped
	case "检测异常等待中", "目录创建失败", "磁盘空间不足":
		return ClassError
	}
	return ClassUnknown
}

// StatusStyle 一个录制状态的呈现方式。
type StatusStyle struct {
	// Icon 前置图标（不含空格）。
	Icon string
	// Label 终端展示文案，比后端原值更短。
	Label string
	// Color 语义色。
	Color color.Color
	// Solid 为 true 时渲染成实心徽章（录制中）。
	Solid bool
}

// ClassStyle 状态大类的呈现方式，用于概况行「● 录制中 3」这类计数标签。
func (t Theme) ClassStyle(c StatusClass) StatusStyle {
	ic := t.Icons()
	switch c {
	case ClassLive:
		return StatusStyle{Icon: ic.Rec, Color: t.Danger()}
	case ClassIdle:
		return StatusStyle{Icon: ic.Idle, Color: t.Primary()}
	case ClassTransient:
		return StatusStyle{Icon: ic.Busy, Color: t.Warning()}
	case ClassPaused:
		return StatusStyle{Icon: ic.Pause, Color: t.Muted()}
	case ClassSkipped:
		return StatusStyle{Icon: ic.Skip, Color: t.Accent()}
	case ClassError:
		return StatusStyle{Icon: ic.Error, Color: t.Danger()}
	}
	return StatusStyle{Icon: ic.Bullet, Color: t.Muted()}
}

// Status 返回录制状态的呈现方式。
func (t Theme) Status(status string) StatusStyle {
	ic := t.Icons()
	switch status {
	case "录制中":
		return StatusStyle{Icon: ic.Rec, Label: "REC 录制中", Color: t.Danger(), Solid: true}
	case "截屏中":
		return StatusStyle{Icon: ic.Shot, Label: "SHOT 截屏中", Color: t.Success()}
	case "监控中", "初始化中":
		return StatusStyle{Icon: ic.Idle, Label: status, Color: t.Primary()}
	case "未开播等待中":
		return StatusStyle{Icon: ic.Idle, Label: "待播", Color: t.Muted()}
	case "断流缓冲中", "配置重载中", "花屏重录中", "假死重连中", "切换存储中":
		return StatusStyle{Icon: ic.Busy, Label: strings.TrimSuffix(status, "中"), Color: t.Warning()}
	case "已暂停":
		return StatusStyle{Icon: ic.Pause, Label: "已暂停", Color: t.Muted()}
	case "非录制时段":
		return StatusStyle{Icon: ic.Skip, Label: "时段外", Color: t.Accent()}
	case "已录满时长上限":
		return StatusStyle{Icon: ic.Skip, Label: "已录满", Color: t.Accent()}
	case "标题已过滤":
		return StatusStyle{Icon: ic.Skip, Label: "已过滤", Color: t.Accent()}
	case "检测异常等待中":
		return StatusStyle{Icon: ic.Error, Label: "检测异常", Color: t.Danger()}
	case "目录创建失败":
		return StatusStyle{Icon: ic.Error, Label: "目录创建失败", Color: t.Danger()}
	case "磁盘空间不足":
		return StatusStyle{Icon: ic.Error, Label: "磁盘不足", Color: t.Danger()}
	}
	return StatusStyle{Icon: ic.Bullet, Label: status, Color: t.Muted()}
}

// StatusBadge 渲染录制状态徽章。
func (t Theme) StatusBadge(status string) string {
	st := t.Status(status)
	if st.Solid {
		return t.Badge(st.Color, t.OnDanger(), st.Icon+" "+st.Label)
	}
	return st.Icon + " " + t.PaintBold(st.Color, st.Label)
}

// HealthStyle Cookie 健康状态的呈现方式：ok / suspect / invalid / unknown。
type HealthStyle struct {
	Icon  string
	Label string
	Color color.Color
}

// Health 返回 Cookie 健康状态的呈现方式。
func (t Theme) Health(state string) HealthStyle {
	ic := t.Icons()
	switch state {
	case "ok":
		return HealthStyle{Icon: ic.OK, Label: "正常", Color: t.Success()}
	case "suspect":
		return HealthStyle{Icon: ic.Warn, Label: "疑似失效（连续报错）", Color: t.Warning()}
	case "invalid":
		return HealthStyle{Icon: ic.Error, Label: "已失效", Color: t.Danger()}
	}
	return HealthStyle{Icon: "?", Label: "未检测", Color: t.Muted()}
}

// HealthBadge 渲染 Cookie 健康徽章。
func (t Theme) HealthBadge(state string) string {
	h := t.Health(state)
	return t.PaintBold(h.Color, h.Icon+" "+h.Label)
}

// —— 图形组件 ——

// Bar 渲染进度条：已填充部分着色，未填充部分用次文本色。
func (t Theme) Bar(ratio float64, width int, c color.Color) string {
	if width < 1 {
		width = 1
	}
	ic := t.Icons()
	full := int(math.Round(Clamp(ratio) * float64(width)))
	return t.Paint(c, strings.Repeat(ic.BarFull, full)) +
		t.Paint(t.Muted(), strings.Repeat(ic.BarEmpty, width-full))
}

// Spark 把一组数值画成迷你柱图，按这组数的最大值归一化。
func (t Theme) Spark(vals []float64, c color.Color) string {
	if len(vals) == 0 {
		return ""
	}
	max := vals[0]
	for _, v := range vals[1:] {
		if v > max {
			max = v
		}
	}
	ic := t.Icons()
	var b strings.Builder
	for _, v := range vals {
		idx := 0
		if max > 0 && v > 0 {
			// 最小也画一档，避免极小值与 0 无法区分。
			idx = int(math.Floor(v/max*7)) + 1
			if idx > 7 {
				idx = 7
			}
		}
		b.WriteString(ic.Spark[idx])
	}
	return t.Paint(c, b.String())
}

// Heat 返回 8s 窗预标段对应的热力块：dance 绿、closeup 橙、none 灰、other 蓝。
func (t Theme) Heat(label string) string {
	ic := t.Icons()
	switch label {
	case "dance":
		return t.Paint(t.Success(), ic.HeatDance)
	case "closeup":
		return t.Paint(t.Warning(), ic.HeatCloseup)
	case "other":
		return t.Paint(t.Primary(), ic.HeatOther)
	}
	return t.Paint(t.Muted(), ic.HeatNone)
}

// Panel 圆角卡片：标题嵌在上边框里，正文按宽度硬换行。
// accent 为边框与标题色；width 是整张卡片含边框的显示宽度。
func (t Theme) Panel(title, body string, width int, accent color.Color) string {
	if width < 4 {
		width = 4
	}
	ic := t.Icons()
	inner := width - 2
	border := func(s string) string { return t.Paint(accent, s) }

	top := border(ic.TopLeft)
	if title = strings.TrimSpace(title); title != "" {
		// "─ 标题 " 共占 3 列 + 标题宽度，标题本身最多占 inner-3 列。
		title = Fit(title, inner-3)
		rest := inner - 3 - Width(title)
		if rest < 0 {
			rest = 0
		}
		top += border(ic.Horizontal+" ") + t.PaintBold(accent, title) +
			border(" "+strings.Repeat(ic.Horizontal, rest))
	} else {
		top += border(strings.Repeat(ic.Horizontal, inner))
	}
	top += border(ic.TopRight)

	var lines []string
	for _, raw := range strings.Split(strings.TrimRight(body, "\n"), "\n") {
		for _, wrapped := range strings.Split(ansi.Hardwrap(raw, inner, true), "\n") {
			// 多行单元格的续行没有首尾空格，统一补齐到内宽。
			line := Pad(Fit(wrapped, inner), inner)
			lines = append(lines, border(ic.Vertical)+line+border(ic.Vertical))
		}
	}
	if len(lines) == 0 {
		lines = append(lines, border(ic.Vertical)+strings.Repeat(" ", inner)+border(ic.Vertical))
	}
	return top + "\n" + strings.Join(lines, "\n") + "\n" +
		border(ic.BottomLeft) + border(strings.Repeat(ic.Horizontal, inner)) + border(ic.BottomRight)
}

// PanelBox 现代定高圆角卡片：左右内置 1 列留白、支持左上标题 + 右上角副信息、
// 边框色与标题色解耦（默认统一克制冷灰边框，只高亮标题/状态点），height > 0 时严格对齐底边。
func (t Theme) PanelBox(title, rightTitle, body string, width, height int, borderColor, titleColor color.Color) string {
	if width < 6 {
		width = 6
	}
	ic := t.Icons()
	inner := width - 2
	contentW := max(inner-2, 1) // 左右各 1 列呼吸留白
	bd := func(s string) string { return t.Paint(borderColor, s) }

	// 顶边：╭─ 标题 ──────── 副标题 ─╮
	title = strings.TrimSpace(title)
	rightTitle = strings.TrimSpace(rightTitle)
	top := bd(ic.TopLeft)
	switch {
	case title != "" && rightTitle != "":
		rw := Width(rightTitle)
		maxTitle := max(inner-rw-6, 4)
		title = t.Fit(title, maxTitle)
		tw := Width(title)
		if tw+rw+6 > inner {
			rightTitle = t.Fit(rightTitle, max(inner-tw-6, 0))
			rw = Width(rightTitle)
		}
		if rw > 0 {
			rest := max(inner-tw-rw-6, 0)
			top += bd(ic.Horizontal+" ") + t.PaintBold(titleColor, title) +
				bd(" "+strings.Repeat(ic.Horizontal, rest)+" ") + t.Paint(t.Muted(), rightTitle) + bd(" "+ic.Horizontal)
		} else {
			rest := max(inner-tw-3, 0)
			top += bd(ic.Horizontal+" ") + t.PaintBold(titleColor, title) + bd(" "+strings.Repeat(ic.Horizontal, rest))
		}
	case title != "":
		title = t.Fit(title, max(inner-3, 1))
		rest := max(inner-3-Width(title), 0)
		top += bd(ic.Horizontal+" ") + t.PaintBold(titleColor, title) + bd(" "+strings.Repeat(ic.Horizontal, rest))
	default:
		top += bd(strings.Repeat(ic.Horizontal, inner))
	}
	top += bd(ic.TopRight)

	var bodyLines []string
	if body != "" {
		for _, raw := range strings.Split(strings.TrimRight(body, "\n"), "\n") {
			if raw == "" {
				bodyLines = append(bodyLines, "")
				continue
			}
			line := t.Fit(raw, contentW)
			bodyLines = append(bodyLines, line)
		}
	}
	targetBody := len(bodyLines)
	if height >= 3 {
		targetBody = height - 2
	}
	if targetBody < 1 {
		targetBody = 1
	}
	if len(bodyLines) > targetBody {
		bodyLines = bodyLines[:targetBody]
	}
	for len(bodyLines) < targetBody {
		bodyLines = append(bodyLines, "")
	}

	rows := make([]string, 0, targetBody+2)
	rows = append(rows, top)
	for _, line := range bodyLines {
		padded := " " + Pad(t.Fit(line, contentW), contentW) + " "
		rows = append(rows, bd(ic.Vertical)+padded+bd(ic.Vertical))
	}
	rows = append(rows, bd(ic.BottomLeft)+bd(strings.Repeat(ic.Horizontal, inner))+bd(ic.BottomRight))
	return strings.Join(rows, "\n")
}

// SoftSelectBG 用柔和品牌蓝底块高亮整行（替代刺眼的终端反白），保留精确显示宽度。
func (t Theme) SoftSelectBG(line string, width int) string {
	clean := ansi.Strip(line)
	if width > 0 {
		clean = Pad(Fit(clean, width), width)
	}
	return lipgloss.NewStyle().Background(t.SurfaceHi()).Foreground(t.Text()).Bold(true).Render(clean)
}

// SurfaceBar 渲染一整行带柔和表面底色的水平条（顶栏/底栏使用）。
func (t Theme) SurfaceBar(left, right string, width int) string {
	if width <= 0 {
		return left + "  " + right
	}
	lw, rw := Width(left), Width(right)
	var content string
	if gap := width - lw - rw; gap >= 1 {
		content = left + strings.Repeat(" ", gap) + right
	} else if lw < width {
		content = Pad(Fit(left, width), width)
	} else {
		content = Fit(left, width)
	}
	content = Pad(Fit(content, width), width)
	return lipgloss.NewStyle().Background(t.Surface()).Render(content)
}

// KeyCap 渲染精致的按键胶囊（微亮键帽 + 说明文字）。
func (t Theme) KeyCap(key, label string) string {
	k := lipgloss.NewStyle().Background(t.KeyBg()).Foreground(t.Primary()).Bold(true).Render(" " + key + " ")
	if label == "" {
		return k
	}
	return k + " " + t.Paint(t.Muted(), label)
}

// PillTag 渲染圆润胶囊标签（用于激活状态、可点击按钮与筛选标签）。
func (t Theme) PillTag(label string, active bool) string {
	if active {
		return lipgloss.NewStyle().Background(t.Primary()).Foreground(t.OnDanger()).Bold(true).Render(" " + label + " ")
	}
	return lipgloss.NewStyle().Background(t.KeyBg()).Foreground(t.Muted()).Render(" " + label + " ")
}

// KV 渲染键值对清单：标签统一宽度、次文本色，值原样输出（可含着色）。
func (t Theme) KV(rows [][2]string, gap int) string {
	if gap < 1 {
		gap = 2
	}
	max := 0
	for _, r := range rows {
		if w := Width(oneline(r[0])); w > max {
			max = w
		}
	}
	var b strings.Builder
	for _, r := range rows {
		b.WriteString(t.Paint(t.Muted(), Pad(oneline(r[0]), max+gap)))
		b.WriteString(r[1])
		b.WriteString("\n")
	}
	return strings.TrimSuffix(b.String(), "\n")
}

// —— 表格 ——

// Column 表格列定义。
type Column struct {
	Title string
	// Max 该列内容显示宽度上限，0 表示不单独限制。
	Max int
	// Min 终端过窄时该列最多能收到的宽度，0 表示取默认值 4。
	Min int
	// Optional 终端过窄时优先丢弃的次要列。
	Optional bool
	// Right 右对齐（数值列）。
	Right bool
}

// Table 文本表格：按显示宽度对齐中文与图标，终端过窄时自动收窄、丢弃次要列。
type Table struct {
	Columns []Column
	// Rows 每行的单元格，允许包含 ANSI 着色；内容必须已转成字符串。
	Rows [][]string
	// ShowCursor 是否渲染选中光标（TUI 列表用）；普通 CLI 表格保持 false。
	ShowCursor bool
	// SoftSelect 为 true 时选中行使用柔和品牌蓝底高亮（TUI 用），否则使用经典终端反白。
	SoftSelect bool
	// Selected 选中行下标，仅 ShowCursor 为 true 时生效。
	Selected int
}

const (
	tableGap       = 2 // 列间距
	tableMinCol    = 4 // 收窄下限
	tableUsefulCol = 8 // 次要列收到这个宽度以下就没有可读性了，宁可丢列
	tableCursorPad = 2 // 选中光标占用的列数
)

// cell 截断并补齐单元格到列宽。
func cell(s string, w int, right bool) string {
	s = Fit(oneline(s), w)
	if right {
		return strings.Repeat(" ", w-Width(s)) + s
	}
	return Pad(s, w)
}

// floor 该列最多能收窄到多少。
func (c Column) floor() int {
	if c.Min > 0 {
		return c.Min
	}
	return tableMinCol
}

// clean 单元格内容的预处理：去掉控制字符；--ascii 模式下去掉 Emoji。
func (t Theme) clean(s string) string {
	s = oneline(s)
	if t.ASCII {
		return StripEmoji(s)
	}
	return s
}

// colWidths 计算各列显示宽度。width <= 0 表示不限宽。
//
// 放不下时按信息价值从低到高让位，保证「平台 + 主播名 + 状态」这类核心列尽量完整：
//  1. 先把次要列（Optional）收到仍有可读性的宽度（tableUsefulCol）
//  2. 仍放不下：从右往左丢弃次要列
//  3. 再收窄其余列，直到各自下限
//  4. 兜底：无视下限继续收最宽的列，保证不超出终端宽度
func (tb Table) colWidths(th Theme, width int) (widths []int, keep []bool) {
	n := len(tb.Columns)
	widths, keep = make([]int, n), make([]bool, n)
	for i, col := range tb.Columns {
		keep[i] = true
		w := Width(oneline(col.Title))
		for _, row := range tb.Rows {
			if i >= len(row) {
				continue
			}
			if cw := Width(th.clean(row[i])); cw > w {
				w = cw
			}
		}
		if col.Max > 0 && w > col.Max {
			w = col.Max
		}
		widths[i] = w
	}
	if width <= 0 {
		return
	}
	used := func() int {
		sum, cnt := 0, 0
		for i, w := range widths {
			if keep[i] {
				sum += w
				cnt++
			}
		}
		return sum + tableGap*max(cnt-1, 0)
	}
	// shrink 把「可收缩余量」最大的符合条件的列收 1 列；没有可收的列返回 false。
	// limit 为 nil 时不设下限。
	shrink := func(optionalOnly bool, limit func(Column) int) bool {
		best, room := -1, 0
		for i, w := range widths {
			if !keep[i] || w <= 0 {
				continue
			}
			if optionalOnly && !tb.Columns[i].Optional {
				continue
			}
			r := w
			if limit != nil {
				r = w - limit(tb.Columns[i])
			}
			if r > room {
				best, room = i, r
			}
		}
		if best < 0 {
			return false
		}
		widths[best]--
		return true
	}
	dropOptional := func() bool {
		for i := n - 1; i >= 0; i-- {
			if keep[i] && tb.Columns[i].Optional {
				keep[i] = false
				return true
			}
		}
		return false
	}
	useful := func(c Column) int { return max(c.floor(), tableUsefulCol) }
	for used() > width && shrink(true, useful) {
	}
	for used() > width && dropOptional() {
	}
	for used() > width && shrink(false, Column.floor) {
	}
	for used() > width && shrink(false, nil) {
	}
	return
}

// Render 渲染表格：表头 + 分隔线 + 数据行。没有数据行时返回空串，由调用方给空态提示。
func (tb Table) Render(th Theme, width int) string {
	if len(tb.Columns) == 0 || len(tb.Rows) == 0 {
		return ""
	}
	pad := ""
	cursor := ""
	if tb.ShowCursor {
		// 有选中行时为光标预留列，保证所有行等宽、不会因右移而折行。
		if width > 0 {
			width -= tableCursorPad
		}
		pad = strings.Repeat(" ", tableCursorPad)
		cursor = th.PaintBold(th.Primary(), th.Icons().Cursor) + " "
	}
	widths, keep := tb.colWidths(th, width)

	var headers, dashes []string
	for i, col := range tb.Columns {
		if !keep[i] {
			continue
		}
		headers = append(headers, cell(th.PaintBold(th.Primary(), col.Title), widths[i], col.Right))
		dashes = append(dashes, th.Paint(th.Muted(), strings.Repeat(th.Icons().Horizontal, widths[i])))
	}
	gap := strings.Repeat(" ", tableGap)
	var b strings.Builder
	b.WriteString(pad + strings.Join(headers, gap) + "\n")
	b.WriteString(pad + strings.Join(dashes, gap))

	for r, row := range tb.Rows {
		cells := make([]string, 0, len(tb.Columns))
		for i, col := range tb.Columns {
			if !keep[i] {
				continue
			}
			s := ""
			if i < len(row) {
				s = th.clean(row[i])
			}
			cells = append(cells, cell(s, widths[i], col.Right))
		}
		line := strings.Join(cells, gap)
		if tb.ShowCursor && r == tb.Selected {
			if tb.SoftSelect {
				targetW := width
				if targetW <= 0 {
					targetW = Width(line)
				}
				line = cursor + th.SoftSelectBG(line, targetW)
			} else {
				line = cursor + Reverse(line)
			}
		} else {
			line = pad + line
		}
		b.WriteString("\n" + line)
	}
	if tb.ShowCursor {
		// 列表模式各行必须等宽，行尾空格要留着。
		return b.String()
	}
	// 普通表格的最后一列不必补齐到列宽：去掉行尾空格，输出接管道时不带尾随空白。
	lines := strings.Split(b.String(), "\n")
	for i, line := range lines {
		lines[i] = strings.TrimRight(line, " ")
	}
	return strings.Join(lines, "\n")
}

// Reverse 整行反显。直接写 SGR 而不走 lipgloss：要保留行尾对齐用的空格，
// 且该序列不含颜色，去色后仍能表达「选中」。
func Reverse(s string) string { return "\x1b[1;7m" + s + "\x1b[0m" }
