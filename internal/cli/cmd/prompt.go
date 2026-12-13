package cmd

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"charm.land/huh/v2"
	"github.com/charmbracelet/x/term"

	"upload/internal/cli/theme"
)

// errNotInteractive 当前不是交互终端，交互式操作无法进行。
var errNotInteractive = errors.New("当前不是交互终端")

// Confirm 危险操作确认。
//
// --yes 直接放行；交互终端里问一句 [y/N]；脚本/管道环境没法回答，直接报错并提示加 --yes。
func (e *Env) Confirm(prompt string) (bool, error) {
	if e.Yes {
		return true, nil
	}
	if !e.Interactive {
		return false, fmt.Errorf("%w，请加 --yes 显式确认后再执行", errNotInteractive)
	}
	o := e.Out
	th := o.Theme()
	_, _ = io.WriteString(o.stderr, th.PaintBold(th.Warning(), th.Icons().Warn+" "+prompt)+" [y/N]: ")
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && line == "" {
		return false, fmt.Errorf("未读到确认输入: %w", err)
	}
	answer := strings.ToLower(strings.TrimSpace(line))
	return answer == "y" || answer == "yes", nil
}

// MustConfirm 是 Confirm 的报错版：用户拒绝时返回一个会被静默处理的取消错误。
func (e *Env) MustConfirm(prompt string) error {
	ok, err := e.Confirm(prompt)
	if err != nil {
		return err
	}
	if !ok {
		return errAborted
	}
	return nil
}

// errAborted 用户主动取消。
var errAborted = errors.New("已取消")

// IsAborted 是否为用户主动取消。
func IsAborted(err error) bool { return errors.Is(err, errAborted) }

// runForm 跑一张交互表单。非交互终端里没法填表：报错并指回命令行参数的写法；
// 用户在表单里按 Ctrl+C / Esc 取消时返回会被静默处理的取消错误。
func runForm(form *huh.Form) error {
	if !env.Interactive {
		return fmt.Errorf("%w，无法打开交互表单（可在命令上直接用 --参数 修改，见 --help）", errNotInteractive)
	}
	if err := form.Run(); err != nil {
		if errors.Is(err, huh.ErrUserAborted) {
			return errAborted
		}
		return fmt.Errorf("打开交互表单失败: %w", err)
	}
	return nil
}

// Select 让用户从多个候选里选一个，返回下标。
//
// 交互终端里弹出方向键选择的表单；否则没法选，报错并列出全部候选让用户把关键词写得更具体。
func (e *Env) Select(title string, items []string) (int, error) {
	if !e.Interactive {
		return -1, fmt.Errorf("%w，匹配到多个结果，请把关键词写得更具体一些。候选：\n  %s",
			errNotInteractive, strings.Join(items, "\n  "))
	}
	choice := 0
	opts := make([]huh.Option[int], 0, len(items))
	for i, item := range items {
		opts = append(opts, huh.NewOption(item, i))
	}
	form := huh.NewForm(huh.NewGroup(
		huh.NewSelect[int]().
			Title(title).
			Description("输入关键字模糊过滤 · ↑/↓ 选择 · Enter 确认 · Esc 取消").
			Options(opts...).
			Filtering(true).
			Value(&choice).
			Height(min(max(len(items), 4), 12)),
	)).WithTheme(e.Out.Theme().HuhTheme()).WithShowHelp(false)
	if err := form.Run(); err != nil {
		if errors.Is(err, huh.ErrUserAborted) {
			return -1, errAborted
		}
		return -1, fmt.Errorf("打开选择列表失败: %w", err)
	}
	return choice, nil
}

// ReadLine 读入一行普通文本；stdin 是终端时直接读，空输入返回默认值 def。
func (e *Env) ReadLine(prompt, def string) (string, error) {
	o := e.Out
	th := o.Theme()
	hint := ""
	if def != "" {
		hint = th.Paint(th.Muted(), " ["+def+"]")
	}
	if !e.Interactive {
		// 管道输入：没有提示语可显示，读完即止。
		line, err := readStdinLine()
		if err != nil {
			return "", err
		}
		line = strings.TrimSpace(line)
		if line == "" {
			return def, nil
		}
		return line, nil
	}
	_, _ = io.WriteString(o.stderr, prompt+hint+": ")
	line, err := readStdinLine()
	if err != nil {
		return "", fmt.Errorf("未读到输入: %w", err)
	}
	line = strings.TrimSpace(line)
	if line == "" {
		return def, nil
	}
	return line, nil
}

// ReadSecret 无回显地读入一行（密码、Cookie）。
//
// 真终端下关闭回显；Git Bash / MSYS 这类伪终端关不掉回显，会先给出警告并建议改用
// --from-file 或换到 Windows Terminal / PowerShell；管道输入则原样读取，方便脚本。
func (e *Env) ReadSecret(prompt string) (string, error) {
	o := e.Out
	th := o.Theme()
	fd := os.Stdin.Fd()
	switch {
	case !theme.IsTerminal(os.Stdin):
		// 管道：不打提示语，直接读。
		line, err := readStdinLine()
		if err != nil {
			return "", fmt.Errorf("未读到%s：标准输入没有内容（非交互环境请用管道传入，例如 echo <密码> | ucli …）: %w", prompt, err)
		}
		return line, nil
	case term.IsTerminal(fd):
		_, _ = io.WriteString(o.stderr, th.Paint(th.Muted(), "（输入不回显）")+prompt+": ")
		raw, err := term.ReadPassword(fd)
		_, _ = io.WriteString(o.stderr, "\n")
		if err != nil {
			return "", fmt.Errorf("读取失败: %w", err)
		}
		return strings.TrimSpace(string(raw)), nil
	default:
		_, _ = io.WriteString(o.stderr, th.Paint(th.Warning(), th.Icons().Warn+" 当前终端无法关闭回显，输入内容会显示在屏幕上；"+
			"建议改用 --from-file，或换到 Windows Terminal / PowerShell。")+"\n"+prompt+": ")
		line, err := readStdinLine()
		if err != nil {
			return "", fmt.Errorf("读取失败: %w", err)
		}
		return strings.TrimSpace(line), nil
	}
}

func readStdinLine() (string, error) {
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && line == "" {
		return "", io.EOF
	}
	return strings.TrimRight(line, "\r\n"), nil
}
