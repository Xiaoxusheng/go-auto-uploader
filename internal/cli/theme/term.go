package theme

import (
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/term"
)

// Sink 输出流：把 TrueColor 样式按终端能力降级，非 TTY 时剥离全部转义。
type Sink = colorprofile.Writer

// SinkOptions 输出流降级选项。
type SinkOptions struct {
	// NoColor 强制去色并剥离全部转义（--no-color / --json）。
	NoColor bool
}

// NewSink 按「是否终端 + 环境变量 + 命令行开关」决定色彩档位：
//
//	--no-color / --json / 输出被重定向 → 剥离全部转义（NO_COLOR 的终端只去色、保留粗体）
//	TrueColor 终端 → 原样输出
//	256 色 / 16 色终端 → 自动降采样
//
// w 可以是任意 io.Writer：不是 *os.File（内存缓冲、管道）时一律按重定向处理。
func NewSink(w io.Writer, opts SinkOptions) *Sink {
	f, isFile := w.(*os.File)
	if isFile {
		EnableVT(f)
	}
	switch {
	case opts.NoColor:
		return &Sink{Forward: w, Profile: colorprofile.NoTTY}
	case isFile && isPseudoTerminal(f):
		// Git Bash / MSYS2 的 mintty 下，原生程序的 stdout 是命名管道而非控制台，
		// 标准探测会误判成重定向；这里按终端对待，只看环境变量。
		return &Sink{Forward: f, Profile: colorprofile.Env(os.Environ())}
	}
	return colorprofile.NewWriter(w, os.Environ())
}

// IsTerminal 判断文件是否为交互终端（含 MSYS 伪终端）。
func IsTerminal(f *os.File) bool { return term.IsTerminal(f.Fd()) || isPseudoTerminal(f) }

// IsConsole 判断文件是否为真实控制台 / TTY。
//
// 与 IsTerminal 的区别：Git Bash / MSYS2 的 mintty 给原生程序的是命名管道，
// IsTerminal 也认它（日常命令在 mintty 下输出彩色、取宽度都没问题），但全屏界面
// 在管道下面既取不到窗口尺寸也收不到按键。开 Bubble Tea 之前要用这个判断。
func IsConsole(f *os.File) bool { return term.IsTerminal(f.Fd()) }

// IsPseudoTerminal 判断文件是否为 MSYS / mintty 的伪终端管道。
func IsPseudoTerminal(f *os.File) bool { return isPseudoTerminal(f) }

// TerminalWidth 返回终端列宽；不是终端或取不到时返回 0（表示不限宽）。
func TerminalWidth(f *os.File) int {
	if !IsTerminal(f) {
		return 0
	}
	if w, _, err := term.GetSize(f.Fd()); err == nil && w > 0 {
		return w
	}
	// MSYS 伪终端是命名管道，取不到尺寸；mintty 会把宽度导出到 COLUMNS。
	if w, err := strconv.Atoi(strings.TrimSpace(os.Getenv("COLUMNS"))); err == nil && w > 0 {
		return w
	}
	return 0
}

// DetectDark 判断终端是否为深色背景。
//
// 刻意不向终端发背景色查询：那需要切 raw 模式并等回应，老版 PowerShell / CMD 不回应，
// 每条命令都会白等一个超时。这里用零延迟的确定性规则：
//
//	UCLI_THEME=dark|light  直接生效
//	COLORFGBG=<fg>;<bg>    mintty / rxvt 等导出的背景色，0~6、8 为深色
//	其余                    默认深色
//
// 全屏 TUI 不走这里，由 Bubble Tea 的 tea.BackgroundColorMsg 给出真实背景。
func DetectDark() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("UCLI_THEME"))) {
	case "light":
		return false
	case "dark":
		return true
	}
	// COLORFGBG 形如 "15;0" 或 "0;15;7"，取最后一段作为背景色。
	parts := strings.Split(os.Getenv("COLORFGBG"), ";")
	if len(parts) > 0 {
		if bg, err := strconv.Atoi(strings.TrimSpace(parts[len(parts)-1])); err == nil {
			switch bg {
			case 0, 1, 2, 3, 4, 5, 6, 8:
				return true
			case 7, 15:
				return false
			}
		}
	}
	return true
}
