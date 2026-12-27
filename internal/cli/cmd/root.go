// Package cmd 是 ucli 的 Cobra 子命令层：每个子命令同时提供人类可读的彩色视图与 --json 机器可读输出。
package cmd

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"upload/internal/cli/client"
	"upload/internal/cli/profile"
	"upload/internal/cli/theme"
)

// 版本信息由 cmd/ucli/main.go 通过 -ldflags 注入。
var (
	Version   = "dev"
	BuildTime = "unknown"
)

// 退出码约定，方便外部脚本按类捕获：
//
//	0 成功    1 业务 / 参数错误    2 网络 / 连接失败    3 未认证 / Token 过期
const (
	ExitOK      = 0
	ExitFailure = 1
	ExitNetwork = 2
	ExitAuth    = 3
)

// flagValues 全局 Flag 的落点。
type flagValues struct {
	profile string
	server  string
	json    bool
	noColor bool
	ascii   bool
	output  string
	yes     bool
	timeout time.Duration
}

// flags 当前这次执行解析到的全局 Flag；Execute 每次开始时重置成默认值。
var flags flagValues

// env 当前命令的运行环境，由 root 的 PersistentPreRunE 组装。
var env = &Env{}

// preRunReached 本次执行是否已进入命令自己的运行阶段。参数解析与个数校验都在它之前，
// 所以「没走到这里就出错」说明是用法错误，应当附上用法说明。
var preRunReached bool

// stdout / stderr 进程的输出流。做成变量是为了让测试换成内存缓冲。
var (
	stdout io.Writer = os.Stdout
	stderr io.Writer = os.Stderr
)

// Env 一条命令的运行环境：Profile、输出流与交互能力。
type Env struct {
	Store *profile.Store
	// ProfileName 当前生效的 Profile 名；用 -s 临时指定了一台没登记过的服务端时为空。
	ProfileName string
	// Prof 当前生效的 Profile；ProfileName 为空时为零值。
	Prof profile.Profile
	// Server 最终生效的服务端地址；空表示尚未配置。
	Server string
	Out    *Out
	Yes    bool
	// Interactive stdin 与 stdout 是否都是可交互的终端。
	Interactive bool
}

// newClient 创建指向 server 的客户端，套用全局超时与 User-Agent。
func newClient(server string) *client.Client {
	c := client.New(server)
	c.UserAgent = "ucli/" + Version
	if flags.timeout > 0 {
		c.HTTP = &http.Client{Timeout: flags.timeout}
	}
	return c
}

// Client 按当前 Profile 组装通信客户端。
func (e *Env) Client() (*client.Client, error) {
	if e.Server == "" {
		return nil, profile.ErrNoProfile
	}
	c := newClient(e.Server)
	c.SetToken(e.Prof.Token)
	return c, nil
}

// ProfileLabel 当前 Profile 的展示名。
func (e *Env) ProfileLabel() string {
	if e.ProfileName != "" {
		return e.ProfileName
	}
	return e.Server
}

// ExitCode 把错误映射成退出码。
func ExitCode(err error) int {
	switch {
	case err == nil, IsAborted(err):
		return ExitOK
	case client.IsUnauthenticated(err):
		return ExitAuth
	case client.IsNetwork(err):
		return ExitNetwork
	}
	return ExitFailure
}

// NewRoot 组装整棵命令树。
func NewRoot() *cobra.Command {
	root := &cobra.Command{
		Use:   "ucli",
		Short: "Go Auto Uploader 的彩色命令行与交互式提示符客户端",
		Long: "ucli 通过 uploader 的 REST 接口与 /ws/live 控制后台的录制与上传守护进程。\n" +
			"纯 CLI 体验（不占全屏，输出留在终端流里可自由滚动与复制），支持多服务器 Profile 与短命令直达。\n" +
			"不带子命令时进入交互式命令提示符（ucli ❯），支持 Tab 补全与 ↑/↓ 历史记录。",
		SilenceErrors: true,
		SilenceUsage:  true, // 用法说明只在用法层面的错误时由 Execute 附上，运行期报错不刷整屏用法
		// 补全脚本命令自己写（中文说明）；隐藏的 __complete 仍由 Cobra 提供。
		CompletionOptions: cobra.CompletionOptions{DisableDefaultCmd: true},
		PersistentPreRunE: setupEnv,
		RunE:              func(cmd *cobra.Command, args []string) error { return runREPL(cmd.Context(), cmd) },
	}
	pf := root.PersistentFlags()
	pf.StringVarP(&flags.profile, "profile", "p", "", "使用指定的服务器 Profile")
	pf.StringVarP(&flags.server, "server", "s", "", "临时指定服务端地址（如 http://127.0.0.1:8888）")
	pf.StringVarP(&flags.output, "output", "o", "table", "输出格式：table（默认）/ wide（扩展列）/ json")
	pf.BoolVar(&flags.json, "json", false, "以 JSON 输出，等价于 -o json")
	pf.BoolVar(&flags.noColor, "no-color", false, "关闭彩色与所有终端转义")
	pf.BoolVar(&flags.ascii, "ascii", false, "图标降级为纯 ASCII（字体缺字或表格对不齐时使用）")
	pf.BoolVarP(&flags.yes, "yes", "y", false, "跳过危险操作的交互确认")
	pf.DurationVar(&flags.timeout, "timeout", 30*time.Second, "单次请求超时")

	root.AddCommand(
		// 核心工作台与直达短命令
		newStatusCmd(), newDirsCmd(), newControlCmd(),
		newLiveLsCmd(), newLiveAddCmd(), newLiveFlagsCmd(), newLiveStatsCmd(),
		newLiveCmd(),
		newUploadCmd(), newHistoryCmd(), newHighlightCmd(),
		newLogsCmd(),
		newCookieCmd(), newExtCmd(),
		newPoseCmd(), newConfigCmd(),
		// 鉴权与多服务器
		newLoginCmd(), newLogoutCmd(), newWhoamiCmd(),
		newProfileCmd(), newTopUseCmd(),
		// AI 接口与 MCP 桥接
		newAICmd(), newMCPCmd(),
		// 工具
		newVersionCmd(), newCompletionCmd(),
	)
	// 单主播高频动作顶层直达：pause / resume / probe / cut / rm（等价 live <action>）
	for _, a := range liveActions {
		root.AddCommand(newLiveActionCmd(a))
	}
	root.InitDefaultHelpCmd()
	root.SetUsageTemplate(usageTemplate)
	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error { return translateFlagError(err) })
	localizeHelp(root)
	return root
}

// setupEnv 解析全局 Flag，定出「这次命令跟哪台服务端说话、以什么格式输出」。
func setupEnv(cmd *cobra.Command, _ []string) error {
	preRunReached = true
	// 生成补全脚本与 help 不需要运行环境；尤其不能因为凭据文件损坏就让 shell 补全也挂掉。
	// （隐藏的 __complete 不在此列：动态补全要靠它拿到 Profile 与服务端。）
	for c := cmd; c != nil; c = c.Parent() {
		if name := c.Name(); name == "completion" || name == "help" {
			return nil
		}
	}
	if flags.output != "table" && flags.output != "wide" && flags.output != "json" {
		return fmt.Errorf("--output 只支持 table / wide / json，实际为 %q", flags.output)
	}
	flags.timeout = max(flags.timeout, time.Second)
	env.Yes = flags.yes
	env.Interactive = theme.IsTerminal(os.Stdin) && isTerminalWriter(stdout)
	env.Out = NewOut(flags.json || flags.output == "json", flags.output == "wide", flags.noColor, flags.ascii, stdout, stderr)

	store, err := profile.Open()
	if err != nil {
		return err
	}
	env.Store = store

	server := strings.TrimSpace(flags.server)
	switch {
	case server != "":
		server, err = profile.NormalizeURL(server)
		if err != nil {
			return err
		}
		// 令牌只对签发它的那台服务有效：只有指定的 Profile 恰好指向这台服务端时才复用。
		if name, p, err := store.Resolve(flags.profile); err == nil && p.ServerURL == server {
			env.ProfileName, env.Prof = name, p
		}
		env.Server = server
	case flags.profile != "":
		if env.ProfileName, env.Prof, err = store.Resolve(flags.profile); err != nil {
			return err
		}
		env.Server = env.Prof.ServerURL
	default:
		// 一个 Profile 都没有时不在这里报错：login / profile add 用不上服务端，
		// 其余命令在真正需要客户端时再给出带操作指引的提示。
		if name, p, err := store.Current(); err == nil {
			env.ProfileName, env.Prof, env.Server = name, p, p.ServerURL
		}
	}
	return nil
}

// Execute 解析参数并执行，返回进程退出码。可重复调用（测试用），每次都从默认状态开始。
func Execute(ctx context.Context, args []string) int {
	// 无参进入交互 REPL 时，Ctrl+C 由 REPL 内部与各子命令分别处理，避免直接杀掉整个会话。
	if len(args) > 0 {
		var stop context.CancelFunc
		ctx, stop = signal.NotifyContext(ctx, os.Interrupt)
		defer stop()
	}
	return executeInSession(ctx, args)
}

// executeInSession 在已有信号上下文中执行一次命令（CLI 单次执行与 REPL 内部共用）。
func executeInSession(ctx context.Context, args []string) int {
	flags, env, preRunReached = flagValues{}, &Env{}, false
	root := NewRoot()
	root.SetArgs(args)
	root.SetOut(stdout)
	root.SetErr(stderr)
	cmd, err := root.ExecuteContextC(ctx)
	if err == nil {
		return ExitOK
	}
	if !preRunReached && cmd == root {
		err = localizeRootUnknownCommand(root, err)
	}
	out := env.Out
	if out == nil {
		out = NewOut(false, false, flags.noColor, flags.ascii, stdout, stderr)
	}
	if IsAborted(err) {
		out.Info(err.Error())
		return ExitOK
	}
	printError(out, err)
	if !preRunReached {
		// 还没进入命令自己的运行阶段就失败，是用法层面的错误（未知子命令、参数个数不对）：附上用法。
		_, _ = fmt.Fprint(out.stderr, "\n"+cmd.UsageString())
	}
	return ExitCode(err)
}

// isTerminalWriter 输出流是否为交互终端（含 MSYS 伪终端）。
func isTerminalWriter(w io.Writer) bool {
	f, ok := w.(*os.File)
	return ok && theme.IsTerminal(f)
}

// isInteractiveTTY 独立于 setupEnv 判断当前是否为可交互终端（供 Cobra Args 阶段决定是否放行缺参交互选择）。
func isInteractiveTTY() bool {
	return theme.IsTerminal(os.Stdin) && isTerminalWriter(stdout)
}

// consoleFile 输出流背后的真实文件句柄；被重定向或换成内存缓冲时为 false。
// 全屏 / 行内界面（Bubble Tea）只能跑在真实终端上。
func consoleFile() (*os.File, bool) {
	f, ok := stdout.(*os.File)
	return f, ok
}

// printError 把错误写到 stderr：首行带 ✖，后面每行一条「接下来该怎么做」的建议。
func printError(out *Out, err error) {
	th := out.Theme()
	msg, hints := errHint(err)
	out.Fail(msg)
	for _, hint := range hints {
		_, _ = fmt.Fprintln(out.stderr, "  "+th.Paint(th.Muted(), th.Icons().Arrow+" "+hint))
	}
}

// errHint 把错误拆成正文与「接下来该怎么做」的建议。
func errHint(err error) (msg string, hints []string) {
	msg = err.Error()
	switch {
	case client.IsUnauthenticated(err):
		hints = []string{"重新登录：ucli login"}
	case client.IsNetwork(err):
		hints = []string{"确认 uploader 正在运行，或用 -s 指定正确的服务端地址"}
	}
	return msg, hints
}

func newVersionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "打印版本信息",
		Args:  cobra.NoArgs,
		Run: func(cmd *cobra.Command, args []string) {
			if env.Out != nil {
				env.Out.Printf("ucli %s (built %s)", Version, BuildTime)
				return
			}
			fmt.Printf("ucli %s (built %s)\n", Version, BuildTime)
		},
	}
}
