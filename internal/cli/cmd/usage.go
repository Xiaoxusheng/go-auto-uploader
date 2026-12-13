package cmd

import (
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/spf13/cobra"
)

// usageTemplate 中文用法模板。Cobra 自带模板的各段标题是英文，与其余输出不搭。
// 子命令没有单独设置模板时沿用父命令的，所以只需设在根命令上。
// 结构与 Cobra 默认模板一致（本工具用不到命令分组，这部分省掉了）。
const usageTemplate = `用法:{{if .Runnable}}
  {{.UseLine}}{{end}}{{if .HasAvailableSubCommands}}
  {{.CommandPath}} [命令]{{end}}{{if gt (len .Aliases) 0}}

别名:
  {{.NameAndAliases}}{{end}}{{if .HasExample}}

示例:
{{.Example}}{{end}}{{if .HasAvailableSubCommands}}

可用命令:{{range .Commands}}{{if (or .IsAvailableCommand (eq .Name "help"))}}
  {{rpad .Name .NamePadding }} {{.Short}}{{end}}{{end}}{{end}}{{if .HasAvailableLocalFlags}}

参数:
{{.LocalFlags.FlagUsages | trimTrailingWhitespaces}}{{end}}{{if .HasAvailableInheritedFlags}}

全局参数:
{{.InheritedFlags.FlagUsages | trimTrailingWhitespaces}}{{end}}{{if .HasHelpSubCommands}}

其他主题:{{range .Commands}}{{if .IsAdditionalHelpTopicCommand}}
  {{rpad .CommandPath .CommandPathPadding}} {{.Short}}{{end}}{{end}}{{end}}{{if .HasAvailableSubCommands}}

用 "{{.CommandPath}} [命令] --help" 查看某个命令的详细用法。{{end}}
`

// localizeHelp 把 Cobra 自动生成的英文说明换成中文：各命令的 --help 参数说明与 help 命令简介。
func localizeHelp(cmd *cobra.Command) {
	cmd.InitDefaultHelpFlag()
	if f := cmd.Flags().Lookup("help"); f != nil {
		f.Usage = "查看这个命令的用法"
	}
	if cmd.Name() == "help" {
		cmd.Short = "查看任意命令的用法"
	}
	for _, sub := range cmd.Commands() {
		localizeHelp(sub)
	}
}

// —— 参数个数校验 ——
//
// Cobra 自带的校验器报错是英文，这里换成中文并说清楚需要什么。

func noArgs(cmd *cobra.Command, args []string) error {
	if len(args) > 0 {
		return unknownSubcommand(cmd, args[0])
	}
	return nil
}

// exactArgs 恰好 n 个参数；what 用来说明参数是什么，如「<name>」。
func exactArgs(n int, what string) cobra.PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		if len(args) != n {
			return fmt.Errorf("需要 %d 个参数（%s），实际 %d 个", n, what, len(args))
		}
		return nil
	}
}

// minArgs 至少 n 个参数。
func minArgs(n int, what string) cobra.PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		if len(args) < n {
			return fmt.Errorf("至少需要 %d 个参数（%s），实际 %d 个", n, what, len(args))
		}
		return nil
	}
}

// rangeArgs 参数个数在 [lo, hi] 之间。
func rangeArgs(lo, hi int, what string) cobra.PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		if len(args) < lo || len(args) > hi {
			return fmt.Errorf("需要 %d~%d 个参数（%s），实际 %d 个", lo, hi, what, len(args))
		}
		return nil
	}
}

// oneOf 恰好一个参数，且必须取自 values。
func oneOf(values []string) cobra.PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		if err := exactArgs(1, "<"+strings.Join(values, "|")+">")(cmd, args); err != nil {
			return err
		}
		for _, v := range values {
			if v == args[0] {
				return nil
			}
		}
		return fmt.Errorf("未知的指令 %q（可用: %s）", args[0], strings.Join(values, " / "))
	}
}

// unknownSubcommand 「子命令不存在」的报错，顺带给出拼写相近的建议。
func unknownSubcommand(cmd *cobra.Command, name string) error {
	err := fmt.Errorf("未知的子命令 %q（%s）", name, cmd.CommandPath())
	if suggestions := cmd.SuggestionsFor(name); len(suggestions) > 0 {
		err = fmt.Errorf("%w\n\n是否想输入:\n  %s", err, strings.Join(suggestions, "\n  "))
	}
	return err
}

// localizeRootUnknownCommand 根命令下的未知子命令（ucli nope）在参数校验之前就由 Cobra
// 自己报出来了（英文）。换成与其余命令一致的中文报错；不是这种错误时原样返回。
func localizeRootUnknownCommand(root *cobra.Command, err error) error {
	rest, ok := strings.CutPrefix(err.Error(), `unknown command "`)
	if !ok {
		return err
	}
	name, _, _ := strings.Cut(rest, `"`)
	return unknownSubcommand(root, name)
}

// translateFlagError 把参数解析最常见的几种英文报错换成中文；其余原样返回。
func translateFlagError(err error) error {
	msg := err.Error()
	const hint = "（用 --help 查看全部参数）"
	switch {
	case strings.HasPrefix(msg, "unknown flag: "):
		return errors.New("未知的参数 " + strings.TrimPrefix(msg, "unknown flag: ") + hint)
	case strings.HasPrefix(msg, "unknown shorthand flag: "):
		// 形如 unknown shorthand flag: 'z' in -abz
		if _, flag, ok := strings.Cut(msg, " in "); ok {
			return errors.New("未知的短参数 " + flag + hint)
		}
	case strings.HasPrefix(msg, "invalid argument "):
		// 形如 invalid argument "abc" for "--record" flag: strconv.ParseBool: parsing "abc": invalid syntax
		value, rest, ok := strings.Cut(strings.TrimPrefix(msg, "invalid argument "), " for ")
		flag, _, _ := strings.Cut(rest, " flag")
		if ok {
			return errors.New("参数 " + flag + " 的取值无效：" + value + hint)
		}
	}
	return err
}

// completions 带说明的补全候选：值与说明用 Tab 分隔，Shell 会把说明显示在候选旁边。
func completions(pairs ...[2]string) ([]string, cobra.ShellCompDirective) {
	out := make([]string, len(pairs))
	for i, p := range pairs {
		out[i] = p[0] + "\t" + p[1]
	}
	return out, cobra.ShellCompDirectiveNoFileComp
}

// —— Shell 补全 ——

// completionGenerators 各 Shell 的补全脚本生成器，参数是根命令。
var completionGenerators = map[string]func(*cobra.Command, io.Writer) error{
	"bash":       func(r *cobra.Command, w io.Writer) error { return r.GenBashCompletionV2(w, true) },
	"zsh":        func(r *cobra.Command, w io.Writer) error { return r.GenZshCompletion(w) },
	"fish":       func(r *cobra.Command, w io.Writer) error { return r.GenFishCompletion(w, true) },
	"powershell": func(r *cobra.Command, w io.Writer) error { return r.GenPowerShellCompletionWithDesc(w) },
}

func newCompletionCmd() *cobra.Command {
	shells := make([]string, 0, len(completionGenerators))
	for shell := range completionGenerators {
		shells = append(shells, shell)
	}
	sort.Strings(shells)
	cmd := &cobra.Command{
		Use:   "completion <" + strings.Join(shells, "|") + ">",
		Short: "生成 Shell 自动补全脚本",
		Long: "生成 Shell 自动补全脚本。装好之后，子命令、Profile 名、主播名与房间号都能用 Tab 补全。\n" +
			"  PowerShell:  ucli completion powershell | Out-String | Invoke-Expression\n" +
			"  Bash:        source <(ucli completion bash)\n" +
			"  Zsh:         ucli completion zsh > \"${fpath[1]}/_ucli\"\n" +
			"  Fish:        ucli completion fish | source\n" +
			"想每次开终端都生效，把对应那行加进 Shell 的配置文件即可。",
		Args:              noArgs,
		ValidArgs:         shells,
		ValidArgsFunction: cobra.FixedCompletions(shells, cobra.ShellCompDirectiveNoFileComp),
		RunE:              func(cmd *cobra.Command, args []string) error { return cmd.Help() },
	}
	for _, shell := range shells {
		generate := completionGenerators[shell]
		cmd.AddCommand(&cobra.Command{
			Use:               shell,
			Short:             "生成 " + shell + " 的自动补全脚本",
			Args:              noArgs,
			ValidArgsFunction: cobra.NoFileCompletions,
			RunE: func(cmd *cobra.Command, args []string) error {
				// 脚本直接写到进程的标准输出，不经 env.Out：它必须是没有任何修饰的纯文本。
				return generate(cmd.Root(), stdout)
			},
		})
	}
	return cmd
}
