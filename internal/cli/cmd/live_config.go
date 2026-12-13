package cmd

import (
	"fmt"

	"github.com/spf13/cobra"

	"upload/internal/cli/forms"
)

func newLiveConfigCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "config",
		Short: "内置引擎全局设置：查看、单项修改、交互编辑",
		Long: "内置录制引擎的全局设置。单主播的覆盖值用 ucli live flags 改。\n" +
			"  ucli live config get                                     # 查看\n" +
			"  ucli live config set --quality uhd --segment-time 60     # 只改写了的项\n" +
			"  ucli live config edit                                    # 交互表单\n" +
			"提交前会先读取当前设置再合并，没写的项保持不变；提交后再读一次核对实际生效值。",
		Args: noArgs,
		// 显式可运行：子命令拼错时要报错，不能静默打印帮助就算成功。
		RunE: func(cmd *cobra.Command, args []string) error { return cmd.Help() },
	}
	cmd.AddCommand(newLiveConfigGetCmd(), newLiveConfigSetCmd(), newLiveConfigEditCmd())
	return cmd
}

// builtinConfirmMsg 改「视频烧录水印」会让服务端重开所有正在进行的录制，提交前必须确认。
const builtinConfirmMsg = "切换「视频烧录水印」会让服务端无缝重开当前所有正在进行的录制会话。继续？"

func newLiveConfigGetCmd() *cobra.Command {
	return &cobra.Command{
		Use:               "get",
		Short:             "查看内置引擎全局设置",
		Args:              noArgs,
		ValidArgsFunction: cobra.NoFileCompletions,
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := env.Client()
			if err != nil {
				return err
			}
			cur, err := c.BuiltinConfig(cmd.Context())
			if err != nil {
				return err
			}
			if err := env.Out.JSONLine(cur); err != nil {
				return err
			}
			env.Out.Println(sectionsKV(forms.BuiltinSections, flatAccessor, cur, nil, env.Out.Theme()))
			return nil
		},
	}
}

func newLiveConfigSetCmd() *cobra.Command {
	// values 各字段在命令行上的原文；布尔也用字符串收，这样 --danmaku-enable true 与 =false 都认。
	values := map[string]*string{}
	cmd := &cobra.Command{
		Use:               "set [--参数 值]...",
		Short:             "修改内置引擎全局设置（只改写了的项）",
		Args:              noArgs,
		ValidArgsFunction: cobra.NoFileCompletions,
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := env.Client()
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			cur, err := c.BuiltinConfig(ctx)
			if err != nil {
				return err
			}
			edits := map[string]any{}
			for _, f := range forms.AllFields(forms.BuiltinSections) {
				if f.Flag != "" && cmd.Flags().Changed(f.Flag) {
					if err := forms.Set(edits, forms.BuiltinSections, f.Key, *values[f.Key]); err != nil {
						return err
					}
				}
			}
			plan, err := planSettings(forms.BuiltinSections, flatAccessor, cur, edits)
			if err != nil {
				return err
			}
			if plan == nil {
				if err := env.Out.JSONLine(settingsJSON{OK: true, Changed: []settingJSON{}, Rejected: []settingJSON{}}); err != nil {
					return err
				}
				env.Out.Info("要改的项已经是目标值，未做修改")
				return nil
			}
			if plan.RestartAll {
				if err := env.MustConfirm(builtinConfirmMsg); err != nil {
					return err
				}
			}
			outcomes, err := submitSettings(ctx, plan, flatAccessor, c.PutBuiltinConfig, c.BuiltinConfig)
			if err != nil {
				return err
			}
			res := settingsResult(outcomes, plan.RestartAll)
			if err := env.Out.JSONLine(res); err != nil {
				return err
			}
			reportSettings(outcomes, env.Out.Theme())
			return finishSettings(res, "已无缝重开所有正在进行的录制", "ucli live config get")
		},
	}
	registerSettingFlags(cmd, forms.BuiltinSections, values)
	return cmd
}

// finishSettings 修改设置成功后的收尾提示；有项被拒绝时返回错误（退出码 1）。
func finishSettings(res settingsJSON, restarted, view string) error {
	if !res.OK {
		return fmt.Errorf("%d 项设置未被服务端接受", len(res.Rejected))
	}
	if len(res.Changed) == 0 {
		return nil
	}
	if res.RestartAll {
		env.Out.Info(restarted)
	}
	env.Out.Info("查看全部设置：" + view)
	return nil
}

// registerSettingFlags 按字段目录登记命令行参数，并给枚举项补上取值补全。
func registerSettingFlags(cmd *cobra.Command, sections []forms.Section, values map[string]*string) {
	f := cmd.Flags()
	for _, field := range forms.AllFields(sections) {
		if field.ReadOnly || field.Flag == "" {
			continue
		}
		p := new(string)
		values[field.Key] = p
		usage := field.Label
		if field.Unit != "" {
			usage += "（" + field.Unit + "）"
		}
		if field.Hint != "" {
			usage += "：" + field.Hint
		}
		f.StringVar(p, field.Flag, "", usage)
		if len(field.Enum) > 0 {
			pairs := make([][2]string, len(field.Enum))
			for i, e := range field.Enum {
				pairs[i] = [2]string{e, field.Label}
			}
			_ = cmd.RegisterFlagCompletionFunc(field.Flag, func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
				return completions(pairs...)
			})
		}
	}
}

func newLiveConfigEditCmd() *cobra.Command {
	return &cobra.Command{
		Use:               "edit",
		Short:             "交互表单编辑内置引擎全局设置",
		Args:              noArgs,
		ValidArgsFunction: cobra.NoFileCompletions,
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := env.Client()
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			cur, err := c.BuiltinConfig(ctx)
			if err != nil {
				return err
			}
			draft := forms.NewDraft(cur, forms.BuiltinSections)
			if err := runForm(draft.Form(forms.BuiltinSections, env.Out.Theme().HuhTheme(), env.Out.Width())); err != nil {
				return err
			}
			edits, err := draft.Values(forms.BuiltinSections)
			if err != nil {
				return err
			}
			plan, err := planSettings(forms.BuiltinSections, flatAccessor, cur, edits)
			if err != nil {
				return err
			}
			if plan == nil {
				env.Out.Info("没有改动任何设置")
				return nil
			}
			if plan.RestartAll {
				if err := env.MustConfirm(builtinConfirmMsg); err != nil {
					return err
				}
			}
			outcomes, err := submitSettings(ctx, plan, flatAccessor, c.PutBuiltinConfig, c.BuiltinConfig)
			if err != nil {
				return err
			}
			reportSettings(outcomes, env.Out.Theme())
			return finishSettings(settingsResult(outcomes, plan.RestartAll), "已无缝重开所有正在进行的录制", "ucli live config get")
		},
	}
}
