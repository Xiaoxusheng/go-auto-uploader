package theme

// Icons 图标表。终端图标全部收口在这里：默认用稳定的单宽 Unicode 符号，
// 字体缺字或等宽不稳定的终端可用 --ascii 降级为纯 ASCII，避免 Emoji 撑歪表格。
type Icons struct {
	Rec    string // 录制中
	Idle   string // 空闲/未连接
	Shot   string // 截屏中
	Busy   string // 过渡态（重连/重录/切盘）
	Pause  string // 已暂停
	Skip   string // 策略跳过（时段外/已过滤）
	Error  string // 异常
	OK     string // 成功
	Warn   string // 警告
	Cursor string // 列表选中
	Bullet string // 普通条目
	Star   string // 优先/认领
	Arrow  string // 提示里的「接下来怎么做」

	BarFull  string // 进度条已填充
	BarEmpty string // 进度条未填充

	// Spark 8 档迷你柱图，从低到高。
	Spark [8]string

	// Heat 各预标段的热力块：dance / closeup / none / other。
	HeatDance   string
	HeatCloseup string
	HeatNone    string
	HeatOther   string

	// 边框字符（圆角卡片 / ASCII 两套）。
	TopLeft, TopRight, BottomLeft, BottomRight, Horizontal, Vertical string
}

// Unicode 默认图标集。
var Unicode = Icons{
	Rec:    "●",
	Idle:   "○",
	Shot:   "◉",
	Busy:   "⟳",
	Pause:  "⏸",
	Skip:   "⊘",
	Error:  "✖",
	OK:     "✔",
	Warn:   "▲",
	Cursor: "▸",
	Bullet: "•",
	Star:   "★",
	Arrow:  "→",

	BarFull:  "━",
	BarEmpty: "─",

	Spark: [8]string{"▁", "▂", "▃", "▄", "▅", "▆", "▇", "█"},

	HeatDance:   "█",
	HeatCloseup: "▓",
	HeatNone:    "░",
	HeatOther:   "▒",

	TopLeft: "╭", TopRight: "╮", BottomLeft: "╰", BottomRight: "╯",
	Horizontal: "─", Vertical: "│",
}

// ASCII 纯 ASCII 图标集。
var ASCII = Icons{
	Rec:    "*",
	Idle:   "o",
	Shot:   "@",
	Busy:   "~",
	Pause:  "=",
	Skip:   "/",
	Error:  "x",
	OK:     "+",
	Warn:   "!",
	Cursor: ">",
	Bullet: "-",
	Star:   "*",
	Arrow:  "->",

	BarFull:  "#",
	BarEmpty: ".",

	Spark: [8]string{"_", ".", ":", "-", "=", "+", "*", "#"},

	HeatDance:   "#",
	HeatCloseup: "%",
	HeatNone:    ".",
	HeatOther:   ":",

	TopLeft: "+", TopRight: "+", BottomLeft: "+", BottomRight: "+",
	Horizontal: "-", Vertical: "|",
}

// Icons 返回当前主题应使用的图标集。
func (t Theme) Icons() Icons {
	if t.ASCII {
		return ASCII
	}
	return Unicode
}
