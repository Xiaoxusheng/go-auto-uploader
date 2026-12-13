package cmd

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"upload/internal/cli/theme"
)

// Out 命令输出。统一处理三件事：
//   - --json：结构化结果以 JSON 写到 stdout，提示类信息改走 stderr，保证 stdout 可以直接接 jq
//   - 去色：--no-color、输出被重定向（管道 / 文件）时自动剥离全部 ANSI 转义
//   - 宽度：表格按终端列宽自动收窄
type Out struct {
	sink   io.Writer // 人类可读输出（经过色彩降级）
	raw    io.Writer // JSON 输出（不经过任何转义处理）
	stderr io.Writer
	json   bool
	wide   bool
	th     theme.Theme
	width  int
}

// NewOut 创建命令输出。stdout / stderr 可以是任意 io.Writer；
// 不是 *os.File 时（内存缓冲、管道）按重定向处理：去色、不限宽。
func NewOut(jsonOut, wide, noColor, ascii bool, stdout, stderr io.Writer) *Out {
	if jsonOut {
		wide = false
	}
	width := 0
	if f, ok := stdout.(*os.File); ok {
		width = theme.TerminalWidth(f)
	}
	th := theme.New(theme.DetectDark()).WithASCII(ascii)
	return &Out{
		sink:   theme.NewSink(stdout, theme.SinkOptions{NoColor: noColor}),
		raw:    stdout,
		stderr: theme.NewSink(stderr, theme.SinkOptions{NoColor: noColor}),
		json:   jsonOut,
		wide:   wide,
		th:     th,
		width:  width,
	}
}

// Theme 当前主题。
func (o *Out) Theme() theme.Theme { return o.th }

// Width 终端列宽；0 表示不限宽（输出被重定向时）。
func (o *Out) Width() int { return o.width }

// Wide 是否输出扩展列（-o wide）。
func (o *Out) Wide() bool { return o.wide }

// JSON 是否为机器可读输出模式。
func (o *Out) JSON() bool { return o.json }

// Print 输出一段人类可读文本；JSON 模式下丢弃。
func (o *Out) Print(s string) {
	if o.json {
		return
	}
	_, _ = io.WriteString(o.sink, s)
}

// Println 输出一行人类可读文本；JSON 模式下丢弃。
func (o *Out) Println(s string) { o.Print(s + "\n") }

// Printf 格式化输出；格式串以换行结尾时才补换行。
func (o *Out) Printf(format string, a ...any) {
	s := fmt.Sprintf(format, a...)
	if !strings.HasSuffix(s, "\n") {
		s += "\n"
	}
	o.Print(s)
}

// Info 提示信息：始终输出，JSON 模式下走 stderr 以免污染 stdout。
func (o *Out) Info(msg string) {
	o.info(o.th.Icons().Bullet + " " + o.th.Paint(o.th.Muted(), msg))
}

// OK 成功提示。
func (o *Out) OK(msg string) {
	ic := o.th.Icons()
	o.info(ic.OK + " " + o.th.PaintBold(o.th.Success(), msg))
}

// Warn 警告提示。
func (o *Out) Warn(msg string) {
	ic := o.th.Icons()
	o.info(ic.Warn + " " + o.th.PaintBold(o.th.Warning(), msg))
}

// Fail 错误行：始终写到 stderr——JSON 模式下 stdout 只能是结构化结果。
func (o *Out) Fail(msg string) {
	ic := o.th.Icons()
	paint := func(line string) string { return o.th.PaintBold(o.th.Danger(), line) }
	_, _ = io.WriteString(o.stderr, ic.Error+" "+o.PaintLines(paint, msg)+"\n")
}

// PaintLines 逐行着色后再用换行拼回。
//
// lipgloss 渲染多行文本时会把短行补空格对齐到最长行，终端里就会多出一串行尾空格；
// 逐行渲染就没有这个问题。
func (o *Out) PaintLines(paint func(string) string, s string) string {
	if !strings.Contains(s, "\n") {
		return paint(s)
	}
	lines := strings.Split(s, "\n")
	for i := range lines {
		lines[i] = paint(lines[i])
	}
	return strings.Join(lines, "\n")
}

func (o *Out) info(line string) {
	w := o.sink
	if o.json {
		w = o.stderr
	}
	_, _ = io.WriteString(w, line+"\n")
}

// Emit 输出一份结构化结果：JSON 模式输出缩进 JSON，否则用 render 渲染成人类可读视图。
func (o *Out) Emit(v any, render func(th theme.Theme, w int) string) error {
	if o.json {
		enc := json.NewEncoder(o.raw)
		enc.SetIndent("", "  ")
		enc.SetEscapeHTML(false)
		if err := enc.Encode(v); err != nil {
			return fmt.Errorf("序列化 JSON 输出失败: %w", err)
		}
		return nil
	}
	o.Println(render(o.th, o.width))
	return nil
}

// JSONLine 输出一行紧凑 JSON（实时模式逐帧输出用）；非 JSON 模式下什么都不输出。
func (o *Out) JSONLine(v any) error {
	if !o.json {
		return nil
	}
	enc := json.NewEncoder(o.raw)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return fmt.Errorf("序列化 JSON 输出失败: %w", err)
	}
	return nil
}

// Done 输出一条操作成功结果：JSON 模式输出 {"ok":true, …extra}，否则输出带 ✔ 的提示。
// extra 里不要放令牌、密码这类敏感值——stdout 常被重定向进日志。
func (o *Out) Done(msg string, extra map[string]any) {
	if o.json {
		res := make(map[string]any, len(extra)+1)
		for k, v := range extra {
			res[k] = v
		}
		res["ok"] = true
		_ = o.JSONLine(res)
		return
	}
	o.OK(msg)
}

// Table 输出表格；没有数据行时输出空态提示。
func (o *Out) Table(tb theme.Table, empty string) {
	if s := tb.Render(o.th, o.width); s != "" {
		o.Println(s)
		return
	}
	if empty != "" {
		o.Info(empty)
	}
}
