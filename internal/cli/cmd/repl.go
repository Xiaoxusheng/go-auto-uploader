package cmd

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/charmbracelet/x/term"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"upload/internal/cli/profile"
	"upload/internal/cli/theme"
)

const replHistoryMax = 500

// runREPL 启动不占全屏的原生彩色交互式命令提示符（类似 redis-cli / claude）。
//
// 所有输出直接落盘在原生终端滚动缓冲区里，可随时鼠标划选复制与回滚历史；
// 读取输入时临时进 Raw Mode 支持中文行内编辑、↑/↓ 历史与 Tab 补全，执行命令前立刻恢复终端模式。
func runREPL(ctx context.Context, root *cobra.Command) error {
	// 非交互终端（脚本/管道）：不进入 REPL，打印简洁概览与帮助后正常退出。
	if !env.Interactive {
		_, _ = fmt.Fprint(stdout, root.UsageString())
		return nil
	}

	out := env.Out
	th := out.Theme()
	printREPLBanner(ctx, out)

	histPath := replHistoryPath()
	history := loadREPLHistory(histPath)

	// 在伪终端（如 Git Bash / mintty）下回退为标准行读取，避免 Raw Mode 不可用。
	rawCapable := term.IsTerminal(os.Stdin.Fd()) && term.IsTerminal(os.Stdout.Fd())
	var fallbackReader *bufio.Reader
	if !rawCapable {
		fallbackReader = bufio.NewReader(os.Stdin)
	}

	for {
		// 每轮重新刷新当前生效的 Profile（用户可能在 REPL 里刚执行了 login / profile use）。
		refreshREPLEnv()
		promptStr, promptW := buildREPLPrompt(out.Theme())

		var (
			line string
			err  error
		)
		if rawCapable {
			line, err = readLineRaw(promptStr, promptW, history, completeREPL)
		} else {
			_, _ = io.WriteString(out.sink, promptStr)
			line, err = fallbackReader.ReadString('\n')
			if err == nil || line != "" {
				line = strings.TrimRight(line, "\r\n")
				err = nil
			}
		}

		if errors.Is(err, errREPLInterrupt) {
			continue
		}
		if errors.Is(err, io.EOF) {
			out.Println(th.Paint(th.Muted(), "再见。"))
			return nil
		}
		if err != nil {
			return err
		}

		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		history = appendREPLHistory(history, trimmed)
		saveREPLHistory(histPath, history)

		args, err := splitCommandLine(trimmed)
		if err != nil {
			out.Fail(err.Error())
			continue
		}
		if len(args) == 0 {
			continue
		}
		// 兼容用户习惯性在 REPL 里多敲一层 "ucli"。
		if args[0] == "ucli" {
			args = args[1:]
			if len(args) == 0 {
				printREPLHelp(out)
				continue
			}
		}

		switch strings.ToLower(args[0]) {
		case "exit", "quit", "q", ":q":
			out.Println(th.Paint(th.Muted(), "再见。"))
			return nil
		case "clear", "cls":
			// 只清当前视口，不进 AltScreen，仍保留终端滚屏历史。
			_, _ = io.WriteString(out.sink, "\x1b[2J\x1b[H")
			continue
		case "help", "?":
			if len(args) == 1 {
				printREPLHelp(out)
				continue
			}
		}

		// 每条子命令各自监听一次独立的 Ctrl+C，中断 -f / -w 时只停当前命令、安全回到提示符。
		cmdCtx, stopSig := signal.NotifyContext(ctx, os.Interrupt)
		runREPLCommand(cmdCtx, args)
		stopSig()
		// 输出后留 1 行呼吸空白，连续敲命令时每条结果一目了然。
		out.Print("\n")
	}
}

// runREPLCommand 在当前 REPL 会话内执行一条子命令，继承启动时的全局视觉参数（-p/-s/--no-color/--ascii）。
func runREPLCommand(ctx context.Context, args []string) {
	saved := flags
	baseArgs := inheritGlobalFlags(saved, args)
	_ = executeInSession(ctx, baseArgs)
	// 恢复 REPL 外层的默认全局参数（但 Profile 切换通过磁盘持久化自动生效）。
	flags = saved
}

func inheritGlobalFlags(base flagValues, args []string) []string {
	hasFlag := func(names ...string) bool {
		for _, a := range args {
			for _, n := range names {
				if a == n || strings.HasPrefix(a, n+"=") {
					return true
				}
			}
		}
		return false
	}
	var prefix []string
	if base.noColor && !hasFlag("--no-color") {
		prefix = append(prefix, "--no-color")
	}
	if base.ascii && !hasFlag("--ascii") {
		prefix = append(prefix, "--ascii")
	}
	if base.server != "" && !hasFlag("-s", "--server", "-p", "--profile") {
		prefix = append(prefix, "-s", base.server)
	} else if base.profile != "" && !hasFlag("-p", "--profile", "-s", "--server") {
		prefix = append(prefix, "-p", base.profile)
	}
	if len(prefix) == 0 {
		return args
	}
	return append(prefix, args...)
}

func refreshREPLEnv() {
	store, err := profile.Open()
	if err != nil {
		return
	}
	env.Store = store
	if flags.server != "" {
		return
	}
	if flags.profile != "" {
		if n, p, err := store.Resolve(flags.profile); err == nil {
			env.ProfileName, env.Prof, env.Server = n, p, p.ServerURL
		}
		return
	}
	if n, p, err := store.Current(); err == nil {
		env.ProfileName, env.Prof, env.Server = n, p, p.ServerURL
	} else {
		env.ProfileName, env.Prof, env.Server = "", profile.Profile{}, ""
	}
}

func buildREPLPrompt(th theme.Theme) (rendered string, width int) {
	arrow := "❯ "
	if th.ASCII {
		arrow = "> "
	}
	label := env.ProfileName
	if label == "" && env.Server != "" {
		label = env.Server
	}
	if label == "" {
		plain := "ucli (未登录) " + arrow
		return th.PaintBold(th.Primary(), "ucli") + " " +
			th.Paint(th.Warning(), "(未登录)") + " " +
			th.PaintBold(th.Primary(), arrow), theme.Width(plain)
	}
	plain := "ucli (" + label + ") " + arrow
	return th.PaintBold(th.Primary(), "ucli") + " " +
		th.Paint(th.Muted(), "("+label+")") + " " +
		th.PaintBold(th.Primary(), arrow), theme.Width(plain)
}

func printREPLBanner(ctx context.Context, out *Out) {
	th := out.Theme()
	ic := th.Icons()
	mark := "◆"
	if th.ASCII {
		mark = "*"
	}
	head := th.PaintBold(th.Primary(), mark+" ucli") + " " + th.Paint(th.Muted(), Version)
	if env.Server != "" {
		head += th.Paint(th.Muted(), "  ·  ") + th.PaintBold(th.Text(), env.ProfileLabel()) +
			th.Paint(th.Muted(), " ("+env.Server+")")
	}
	out.Println(head)

	// 快速探活（最多 2 秒），在抬头里给一行活状态，不卡启动。
	if env.Server == "" {
		out.Println("  " + th.Paint(th.Warning(), ic.Warn+" 尚未登录，输入 ") +
			th.PaintBold(th.Primary(), "login -s http://127.0.0.1:8888 -u admin") +
			th.Paint(th.Warning(), " 完成登录"))
	} else if c, err := env.Client(); err == nil {
		pctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		if d, err := fetchStatus(pctx, c, true); err == nil && d.Status != nil {
			tasks, _ := c.BuiltinTasks(pctx)
			liveCnt := 0
			for _, t := range tasks {
				if theme.ClassOf(t.Status) == theme.ClassLive {
					liveCnt++
				}
			}
			state := th.PaintBold(th.Warning(), ic.Pause+" 已暂停")
			if d.Status.Running {
				state = th.PaintBold(th.Success(), ic.Rec+" 运行中")
			}
			parts := []string{
				state,
				th.Paint(th.Muted(), "录制 ") + th.PaintBold(th.Text(), fmt.Sprintf("%d/%d", liveCnt, len(tasks))),
			}
			if d.Queue != nil {
				qPart := th.Paint(th.Muted(), "上传 ") + th.PaintBold(th.Primary(), fmt.Sprintf("%d", d.Queue.Uploading)) +
					th.Paint(th.Muted(), fmt.Sprintf("/等%d", d.Queue.Waiting))
				if d.Queue.Failed > 0 {
					qPart += th.PaintBold(th.Danger(), fmt.Sprintf("/败%d", d.Queue.Failed))
				}
				parts = append(parts, qPart)
			}
			diskCol := th.Text()
			if d.Status.DiskFree < 5<<30 {
				diskCol = th.Danger()
			} else if d.Status.DiskFree < 20<<30 {
				diskCol = th.Warning()
			}
			parts = append(parts, th.Paint(th.Muted(), "余 ")+th.PaintBold(diskCol, FormatBytes(d.Status.DiskFree)))
			out.Println("  " + strings.Join(parts, th.Paint(th.Muted(), " · ")))
		}
	}
	out.Println("  " + th.Paint(th.Muted(), "常用命令: st(总览) · ls(直播) · up(上传) · hl(高光) · log(日志) · ck(凭证) · cfg(配置) · help(全部) · Tab补全 · exit退出"))
	out.Print("\n")
}

// printREPLHelp 输出清爽的双列彩色命令速查表（无杂乱框线，好读好复制）。
func printREPLHelp(out *Out) {
	th := out.Theme()
	sec := func(title string, items [][2]string) {
		out.Println(th.PaintBold(th.Primary(), title))
		for _, it := range items {
			out.Println("  " + th.PaintBold(th.Text(), theme.Pad(it[0], 24)) + th.Paint(th.Muted(), it[1]))
		}
		out.Print("\n")
	}
	sec("高频速查（短命令直达）", [][2]string{
		{"st [-w]", "工作台总览（状态 / 队列 / 目录 / 7 日趋势，-w 实时刷新）"},
		{"ls [-w] [-P 平台]", "直播任务列表（--status live/idle/paused/error 筛选）"},
		{"add [url]", "添加直播间（不填参数交互录入，-f 批量导入）"},
		{"pause / resume [主播]", "暂停或恢复主播监控（不写主播名自动弹出模糊搜索列表）"},
		{"probe / cut / rm [主播]", "立即探测开播 / 手动无缝切段 / 删除任务"},
		{"flags [主播]", "查看或交互编辑单个主播的 12 项录制参数"},
		{"stats", "累计录制体积、主播 Top10 与近 14 天趋势"},
	})
	sec("上传 · 高光 · 日志 · 姿态", [][2]string{
		{"up [-w] | up retry-fail", "查看上传队列与进度条 / 重试失败 / clear-fail"},
		{"hist [--status failed]", "分页检索上传历史记录"},
		{"hl [-w] | hl thumb <片>", "高光分析队列三阶段管线与缩略图导出"},
		{"log [-f] [--level err]", "查看或实时跟踪日志（log export 导出并自动解密）"},
		{"pose [live|clips|clip]", "姿态训练总览 / 片池 / 8s 热力时间轴 / apply-best"},
	})
	sec("凭证 · 外置 · 配置 · 会话", [][2]string{
		{"ck | ck health | ck set", "多平台 Cookie 脱敏查看 / 巡检 / 无回显更新"},
		{"ext [start|stop|logs]", "外置 Docker 容器控制与 streamers 名单管理"},
		{"cfg | cfg set | cfg edit", "系统全局配置（RMW 防覆盖）与 cfg check-remote 预检"},
		{"live config [get|set|edit]", "内置录制引擎全局设置（画质 / 水印 / 花屏 / 高光 / 弹幕）"},
		{"ctl [start|pause|rescan]", "启停扫描上传 / 深度重扫 / 刷新 OpenList 授权"},
		{"use [name] | profile", "切换或管理多台服务器 Profile（login / logout / whoami）"},
		{"clear | help <命令> | exit", "清屏 / 查任意命令详细参数 / 退出提示符（Ctrl+D）"},
	})
}

// —— 纯 Go 轻量 Raw Mode 行编辑器（完美支持 UTF-8 中文、历史记录与 Tab 补全）——

var errREPLInterrupt = errors.New("repl interrupted")

type replCompleter func(line string) (prefix string, candidates [][2]string)

func readLineRaw(prompt string, promptW int, history []string, complete replCompleter) (string, error) {
	fd := os.Stdin.Fd()
	oldState, err := term.MakeRaw(fd)
	if err != nil {
		return "", err
	}
	defer func() { _ = term.Restore(fd, oldState) }()

	var (
		buf     []rune
		cursor  int
		histIdx = len(history)
		draft   []rune
		lastTab bool
	)

	redraw := func() {
		// \r 回行首 → 打印提示符 + 当前缓冲 → 清除行尾残余 → 光标移回编辑点。
		text := string(buf)
		_, _ = io.WriteString(os.Stdout, "\r"+prompt+text+"\x1b[K")
		tailW := theme.Width(string(buf[cursor:]))
		if tailW > 0 {
			_, _ = fmt.Fprintf(os.Stdout, "\x1b[%dD", tailW)
		}
	}

	redraw()
	rd := bufio.NewReader(os.Stdin)

	for {
		b, err := rd.ReadByte()
		if err != nil {
			return "", io.EOF
		}

		if b != '\t' {
			lastTab = false
		}

		switch b {
		case '\r', '\n':
			_, _ = io.WriteString(os.Stdout, "\r\n")
			return string(buf), nil

		case 3: // Ctrl+C
			_, _ = io.WriteString(os.Stdout, "^C\r\n")
			return "", errREPLInterrupt

		case 4: // Ctrl+D
			if len(buf) == 0 {
				_, _ = io.WriteString(os.Stdout, "\r\n")
				return "", io.EOF
			}
			// 非空行时等价 Delete 键
			if cursor < len(buf) {
				buf = append(buf[:cursor], buf[cursor+1:]...)
				redraw()
			}

		case 1: // Ctrl+A (Home)
			cursor = 0
			redraw()

		case 5: // Ctrl+E (End)
			cursor = len(buf)
			redraw()

		case 11: // Ctrl+K（删到行尾）
			buf = buf[:cursor]
			redraw()

		case 21: // Ctrl+U（删到行首）
			buf = buf[cursor:]
			cursor = 0
			redraw()

		case 23: // Ctrl+W（删前一个词）
			if cursor > 0 {
				i := cursor
				for i > 0 && buf[i-1] == ' ' {
					i--
				}
				for i > 0 && buf[i-1] != ' ' {
					i--
				}
				buf = append(buf[:i], buf[cursor:]...)
				cursor = i
				redraw()
			}

		case 12: // Ctrl+L（清屏重绘）
			_, _ = io.WriteString(os.Stdout, "\x1b[2J\x1b[H")
			redraw()

		case 16: // Ctrl+P（上一条历史）
			if histIdx > 0 {
				if histIdx == len(history) {
					draft = append([]rune(nil), buf...)
				}
				histIdx--
				buf = []rune(history[histIdx])
				cursor = len(buf)
				redraw()
			}

		case 14: // Ctrl+N（下一条历史）
			if histIdx < len(history) {
				histIdx++
				if histIdx == len(history) {
					buf = append([]rune(nil), draft...)
				} else {
					buf = []rune(history[histIdx])
				}
				cursor = len(buf)
				redraw()
			}

		case 127, 8: // Backspace
			if cursor > 0 {
				buf = append(buf[:cursor-1], buf[cursor:]...)
				cursor--
				redraw()
			}

		case '\t': // Tab 补全
			if complete == nil {
				continue
			}
			head := string(buf[:cursor])
			prefix, cands := complete(head)
			if len(cands) == 0 {
				continue
			}
			if len(cands) == 1 {
				ins := cands[0][0]
				if len(buf) == cursor {
					ins += " "
				}
				replacePrefix(&buf, &cursor, prefix, ins)
				redraw()
				continue
			}
			// 多候选：先补全最长公共前缀；若已无公共前缀可补（或连按两次 Tab），在下方列出彩色候选。
			names := make([]string, len(cands))
			for i, c := range cands {
				names[i] = c[0]
			}
			lcp := commonPrefix(names)
			if len(lcp) > len(prefix) {
				replacePrefix(&buf, &cursor, prefix, lcp)
				redraw()
				lastTab = true
				continue
			}
			if lastTab || len(cands) <= 16 {
				printCandidates(cands, env.Out.Theme())
				redraw()
			}
			lastTab = true

		case 0x1b: // ESC 序列（方向键 / Home / End / Delete）
			handleEscapeSeq(rd, &buf, &cursor, &histIdx, &draft, history)
			redraw()

		default:
			if b < 0x20 {
				continue
			}
			// 读取完整的 UTF-8 字符（兼容中文输入法）
			r := readUTF8Rune(b, rd)
			if r == utf8.RuneError {
				continue
			}
			buf = append(buf, 0)
			copy(buf[cursor+1:], buf[cursor:])
			buf[cursor] = r
			cursor++
			redraw()
		}
	}
}

func readUTF8Rune(first byte, rd *bufio.Reader) rune {
	if first < 0x80 {
		return rune(first)
	}
	var seq [4]byte
	seq[0] = first
	need := 2
	switch {
	case first&0xE0 == 0xC0:
		need = 2
	case first&0xF0 == 0xE0:
		need = 3
	case first&0xF8 == 0xF0:
		need = 4
	default:
		return utf8.RuneError
	}
	for i := 1; i < need; i++ {
		nb, err := rd.ReadByte()
		if err != nil {
			return utf8.RuneError
		}
		seq[i] = nb
	}
	r, _ := utf8.DecodeRune(seq[:need])
	return r
}

func handleEscapeSeq(rd *bufio.Reader, buf *[]rune, cursor, histIdx *int, draft *[]rune, history []string) {
	b1, err := rd.ReadByte()
	if err != nil {
		return
	}
	if b1 != '[' && b1 != 'O' {
		return
	}
	b2, err := rd.ReadByte()
	if err != nil {
		return
	}
	switch b2 {
	case 'A': // Up
		if *histIdx > 0 {
			if *histIdx == len(history) {
				*draft = append([]rune(nil), (*buf)...)
			}
			*histIdx--
			*buf = []rune(history[*histIdx])
			*cursor = len(*buf)
		}
	case 'B': // Down
		if *histIdx < len(history) {
			*histIdx++
			if *histIdx == len(history) {
				*buf = append([]rune(nil), (*draft)...)
			} else {
				*buf = []rune(history[*histIdx])
			}
			*cursor = len(*buf)
		}
	case 'C': // Right
		if *cursor < len(*buf) {
			*cursor++
		}
	case 'D': // Left
		if *cursor > 0 {
			*cursor--
		}
	case 'H': // Home
		*cursor = 0
	case 'F': // End
		*cursor = len(*buf)
	case '1', '3', '4', '7', '8':
		// 消费尾随的 '~'
		b3, _ := rd.ReadByte()
		if b3 == '~' {
			switch b2 {
			case '1', '7':
				*cursor = 0
			case '4', '8':
				*cursor = len(*buf)
			case '3': // Delete
				if *cursor < len(*buf) {
					*buf = append((*buf)[:*cursor], (*buf)[*cursor+1:]...)
				}
			}
		}
	}
}

func replacePrefix(buf *[]rune, cursor *int, prefix, replacement string) {
	pLen := len([]rune(prefix))
	start := max(*cursor-pLen, 0)
	rep := []rune(replacement)
	next := make([]rune, 0, len(*buf)-pLen+len(rep))
	next = append(next, (*buf)[:start]...)
	next = append(next, rep...)
	next = append(next, (*buf)[*cursor:]...)
	*buf = next
	*cursor = start + len(rep)
}

func commonPrefix(items []string) string {
	if len(items) == 0 {
		return ""
	}
	res := items[0]
	for _, s := range items[1:] {
		i := 0
		for i < len(res) && i < len(s) && res[i] == s[i] {
			i++
		}
		res = res[:i]
		if res == "" {
			return ""
		}
	}
	return res
}

func printCandidates(cands [][2]string, th theme.Theme) {
	_, _ = io.WriteString(os.Stdout, "\r\n")
	limit := min(len(cands), 14)
	for _, c := range cands[:limit] {
		name := theme.Pad(c[0], 20)
		line := "  " + th.PaintBold(th.Primary(), name)
		if c[1] != "" {
			line += " " + th.Paint(th.Muted(), c[1])
		}
		_, _ = io.WriteString(os.Stdout, line+"\r\n")
	}
	if len(cands) > limit {
		_, _ = io.WriteString(os.Stdout, "  "+th.Paint(th.Muted(), fmt.Sprintf("… 还有 %d 个候选", len(cands)-limit))+"\r\n")
	}
}

// —— Tab 补全：复用整棵 Cobra 命令树（子命令、短别名、Flag 与动态参数）——

func completeREPL(line string) (prefix string, candidates [][2]string) {
	endsWithSpace := strings.HasSuffix(line, " ")
	tokens, err := splitCommandLine(line)
	if err != nil {
		return "", nil
	}
	if len(tokens) > 0 && tokens[0] == "ucli" {
		tokens = tokens[1:]
	}
	var toComplete string
	var prev []string
	if endsWithSpace {
		prev = tokens
		toComplete = ""
	} else if len(tokens) > 0 {
		prev = tokens[:len(tokens)-1]
		toComplete = tokens[len(tokens)-1]
	}

	root := NewRoot()
	// 沿已输入的命令一路向下定位当前子命令
	cur := root
	var posArgs []string
	for _, tok := range prev {
		if strings.HasPrefix(tok, "-") {
			continue
		}
		if sub := findSubcommand(cur, tok); sub != nil {
			cur = sub
		} else {
			posArgs = append(posArgs, tok)
		}
	}

	// 1. 补全 Flag（以 - 开头）
	if strings.HasPrefix(toComplete, "-") {
		var out [][2]string
		collectFlags := func(fs *pflag.FlagSet) {
			fs.VisitAll(func(f *pflag.Flag) {
				if f.Hidden {
					return
				}
				name := "--" + f.Name
				if strings.HasPrefix(name, toComplete) {
					out = append(out, [2]string{name, f.Usage})
				}
			})
		}
		collectFlags(cur.Flags())
		collectFlags(cur.InheritedFlags())
		sort.Slice(out, func(i, j int) bool { return out[i][0] < out[j][0] })
		return toComplete, out
	}

	// 2. 补全子命令（含 REPL 内置命令）
	var out [][2]string
	seen := map[string]bool{}
	if len(posArgs) == 0 {
		for _, sub := range cur.Commands() {
			if sub.Hidden || !sub.IsAvailableCommand() {
				continue
			}
			if strings.HasPrefix(sub.Name(), toComplete) && !seen[sub.Name()] {
				seen[sub.Name()] = true
				out = append(out, [2]string{sub.Name(), sub.Short})
			}
		}
		if cur == root {
			for _, bi := range [][2]string{
				{"clear", "清屏"},
				{"exit", "退出交互提示符"},
				{"help", "查看命令速查表"},
			} {
				if strings.HasPrefix(bi[0], toComplete) && !seen[bi[0]] {
					seen[bi[0]] = true
					out = append(out, bi)
				}
			}
		}
	}

	// 3. 动态参数补全（主播名、Profile、配置键、平台等）
	if cur.ValidArgsFunction != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		cur.SetContext(ctx)
		if items, _ := cur.ValidArgsFunction(cur, posArgs, toComplete); len(items) > 0 {
			for _, it := range items {
				name, desc, _ := strings.Cut(it, "\t")
				if !seen[name] {
					seen[name] = true
					out = append(out, [2]string{name, desc})
				}
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i][0] < out[j][0] })
	return toComplete, out
}

func findSubcommand(parent *cobra.Command, name string) *cobra.Command {
	for _, sub := range parent.Commands() {
		if sub.Name() == name {
			return sub
		}
		for _, al := range sub.Aliases {
			if al == name {
				return sub
			}
		}
	}
	return nil
}

// —— 命令行引号分词与历史记录持久化 ——

// splitCommandLine 把用户输入的一行按空白与单/双引号切分成参数切片。
func splitCommandLine(s string) ([]string, error) {
	var (
		args    []string
		cur     strings.Builder
		inToken bool
		quote   rune
	)
	runes := []rune(s)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			} else if r == '\\' && quote == '"' && i+1 < len(runes) && (runes[i+1] == '"' || runes[i+1] == '\\') {
				i++
				cur.WriteRune(runes[i])
			} else {
				cur.WriteRune(r)
			}
		case r == '\'' || r == '"':
			quote = r
			inToken = true
		case r == ' ' || r == '\t':
			if inToken {
				args = append(args, cur.String())
				cur.Reset()
				inToken = false
			}
		default:
			cur.WriteRune(r)
			inToken = true
		}
	}
	if quote != 0 {
		return nil, fmt.Errorf("引号未闭合：%c", quote)
	}
	if inToken {
		args = append(args, cur.String())
	}
	return args, nil
}

func replHistoryPath() string {
	dir, err := profile.Dir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "history")
}

func loadREPLHistory(path string) []string {
	if path == "" {
		return nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var out []string
	for _, line := range strings.Split(string(raw), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			out = append(out, line)
		}
	}
	if len(out) > replHistoryMax {
		out = out[len(out)-replHistoryMax:]
	}
	return out
}

func appendREPLHistory(hist []string, line string) []string {
	if line == "" {
		return hist
	}
	if len(hist) > 0 && hist[len(hist)-1] == line {
		return hist
	}
	hist = append(hist, line)
	if len(hist) > replHistoryMax {
		hist = hist[len(hist)-replHistoryMax:]
	}
	return hist
}

func saveREPLHistory(path string, hist []string) {
	if path == "" {
		return
	}
	_ = os.MkdirAll(filepath.Dir(path), 0o700)
	_ = os.WriteFile(path, []byte(strings.Join(hist, "\n")+"\n"), 0o600)
}
