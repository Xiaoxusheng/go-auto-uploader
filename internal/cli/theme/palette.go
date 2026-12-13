// Package theme 提供 ucli 的终端配色、图标与文本组件。
//
// 色板对齐 web/index.html 的设计令牌：浅色终端用网页浅色值，深色终端用
// 对应的深色档。颜色只用于状态与强调，大面积内容保持终端默认前景。
package theme

import (
	"image/color"
	"strings"

	"charm.land/lipgloss/v2"
)

// Theme 终端呈现参数。
type Theme struct {
	// Dark 终端是否为深色背景，决定语义色取深色档还是浅色档。
	Dark bool
	// ASCII 为 true 时图标与边框降级为纯 ASCII，供缺字体或等宽不稳定的终端使用。
	ASCII bool
}

// New 按终端明暗创建主题。
func New(dark bool) Theme { return Theme{Dark: dark} }

// WithASCII 返回切换了图标集的副本。
func (t Theme) WithASCII(ascii bool) Theme {
	t.ASCII = ascii
	return t
}

// adaptive 按明暗取色：第一个值为浅色终端，第二个值为深色终端。
func (t Theme) adaptive(light, dark string) color.Color {
	return lipgloss.LightDark(t.Dark)(lipgloss.Color(light), lipgloss.Color(dark))
}

// —— 语义色（对应 web/index.html 的 :root / html[data-theme='dark'] 两个变量块）——

// Primary 品牌蓝：选中项、表头、主按钮、活动边框。
func (t Theme) Primary() color.Color { return t.adaptive("#1677FF", "#4096FF") }

// Success 成功绿：运行中、上传成功、Cookie 健康、WS 已连接。
func (t Theme) Success() color.Color { return t.adaptive("#16A34A", "#22C55E") }

// Warning 警示橙：重连/缓冲/花屏重录、Cookie 疑似失效、磁盘偏低。
func (t Theme) Warning() color.Color { return t.adaptive("#D97706", "#F59E0B") }

// Danger 危险红：录制中、异常报错、Cookie 失效、熔断告警。
func (t Theme) Danger() color.Color { return t.adaptive("#DC2626", "#EF4444") }

// Accent 图表紫：姿态门标记、Sparkline 柱图、上传趋势。
func (t Theme) Accent() color.Color { return t.adaptive("#7C3AED", "#A78BFA") }

// Muted 次文本：时间戳、房间号、副标题、未选中快捷键。
func (t Theme) Muted() color.Color { return t.adaptive("#71717A", "#A1A1AA") }

// Border 轻边框：卡片边框、分割线。
func (t Theme) Border() color.Color { return t.adaptive("#CBD5E1", "#333A48") }

// Surface 微亮表面底色：顶栏、侧栏、底栏背景分层。
func (t Theme) Surface() color.Color { return t.adaptive("#EEF2F7", "#191D26") }

// SurfaceHi 激活/选中行柔和底色：选中导航项、选中表格行、高亮胶囊。
func (t Theme) SurfaceHi() color.Color { return t.adaptive("#DBEAFE", "#1F2D46") }

// KeyBg 快捷键帽底色。
func (t Theme) KeyBg() color.Color { return t.adaptive("#E2E8F0", "#262C3A") }

// Text 清晰主文字色。
func (t Theme) Text() color.Color { return t.adaptive("#0F172A", "#E6EAF2") }

// OnDanger 叠在红底徽章上的文字色。
func (t Theme) OnDanger() color.Color { return t.adaptive("#FFFFFF", "#FFFFFF") }

// PlatformColor 平台徽章色：抖音粉、B站蓝、快手橙、Twitch 紫、SOOP 青。
func (t Theme) PlatformColor(platform string) color.Color {
	switch platform {
	case "Douyin":
		return t.adaptive("#DB2777", "#F472B6")
	case "Bilibili":
		return t.adaptive("#2563EB", "#60A5FA")
	case "Kuaishou":
		return t.adaptive("#EA580C", "#FB923C")
	case "Twitch":
		return t.adaptive("#7C3AED", "#A78BFA")
	case "Soop":
		return t.adaptive("#0E7490", "#22D3EE")
	}
	return t.Muted()
}

// ModuleColor 日志模块标签色（见 docs/cli-implementation-guide.md §2.4）。
//
// 标签带 -ERROR / -WARNING / -DEBUG 后缀时（如 [BUILTIN-ERROR]）：前两者压过模块色，
// 让报错在日志流里一眼可见；-DEBUG 一律用次文本色，避免调试刷屏抢注意力。
func (t Theme) ModuleColor(tag string) color.Color {
	switch {
	case strings.HasSuffix(tag, "-ERROR"):
		return t.Danger()
	case strings.HasSuffix(tag, "-WARNING"):
		return t.Warning()
	case strings.HasSuffix(tag, "-DEBUG"):
		return t.Muted()
	}
	switch tag {
	case "BUILTIN", "DANMAKU":
		return t.adaptive("#0E7490", "#22D3EE")
	case "UPLOAD":
		return t.Primary()
	case "HIGHLIGHT":
		return t.Accent()
	case "POSE-GATE":
		return t.adaptive("#BE185D", "#F472B6")
	case "COOKIE":
		return t.adaptive("#A16207", "#FACC15")
	case "SYSTEM":
		return t.Success()
	case "SCAN", "DIR_STATUS":
		return t.adaptive("#0369A1", "#7DD3FC")
	case "CONTROL", "QUEUE":
		return t.adaptive("#15803D", "#86EFAC")
	case "STATUS":
		return t.adaptive("#4D7C0F", "#BEF264")
	case "TG-BOT":
		return t.adaptive("#DB2777", "#F472B6")
	case "SEC", "AUTH", "WEB":
		return t.Muted()
	}
	return t.Muted()
}

// —— 着色原语 ——

// FG 纯前景色样式。
func (t Theme) FG(c color.Color) lipgloss.Style { return lipgloss.NewStyle().Foreground(c) }

// Bold 粗体前景色样式。
func (t Theme) Bold(c color.Color) lipgloss.Style {
	return lipgloss.NewStyle().Foreground(c).Bold(true)
}

// Paint 给整段文字着色。
func (t Theme) Paint(c color.Color, s string) string { return t.FG(c).Render(s) }

// PaintBold 给整段文字着色并加粗。
func (t Theme) PaintBold(c color.Color, s string) string { return t.Bold(c).Render(s) }

// Badge 实心徽章：彩色底 + 对比色粗体字，用于「● REC 录制中」这类必须一眼看到的态。
func (t Theme) Badge(bg, fg color.Color, s string) string {
	return lipgloss.NewStyle().Foreground(fg).Background(bg).Bold(true).Padding(0, 1).Render(s)
}
