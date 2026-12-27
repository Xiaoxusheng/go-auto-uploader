package cmd

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"upload/internal/cli/forms"
)

func newConfigCmd() *cobra.Command {
	var reveal bool
	cmd := &cobra.Command{
		Use:     "config",
		Aliases: []string{"cfg"},
		Short:   "系统配置：不带子命令直接脱敏查看，支持修改与 OpenList 预检",
		Long: "管理 uploader 全局配置（config.json，不带子命令等价 config get）。写回一律先 GET 全量再局部合并（RMW），不会清空未改项。\n" +
			"  ucli cfg                                     # 脱敏查看全部系统配置\n" +
			"  ucli cfg get workers                         # 查看单个字段\n" +
			"  ucli cfg set workers 5                       # 修改单个字段（位置参数）\n" +
			"  ucli cfg set --workers 5 --day-rate 30       # 同时修改多个字段（参数形式）\n" +
			"  ucli cfg edit                                # 行内交互表单编辑\n" +
			"  ucli cfg check-remote --remote-base /网盘    # 预检 OpenList 连通性与挂载根目录",
		Args: noArgs,
		RunE: func(cmd *cobra.Command, args []string) error { return runConfigGet(cmd.Context(), nil, reveal) },
	}
	cmd.Flags().BoolVar(&reveal, "reveal", false, "显示密钥与 Cookie 明文（默认脱敏）")
	cmd.AddCommand(
		newConfigGetCmd(),
		newConfigSetCmd(),
		newConfigEditCmd(),
		newConfigCheckRemoteCmd(),
	)
	return cmd
}

func newConfigGetCmd() *cobra.Command {
	var reveal bool
	cmd := &cobra.Command{
		Use:   "get [key]",
		Short: "查看系统配置（默认脱敏所有密钥与 Cookie，含 --json）",
		Args:  rangeArgs(0, 1, "[key]"),
		ValidArgsFunction: func(_ *cobra.Command, args []string, _ string) ([]string, cobra.ShellCompDirective) {
			if len(args) > 0 {
				return nil, cobra.ShellCompDirectiveNoFileComp
			}
			return completeConfigKeys(true)
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			return runConfigGet(cmd.Context(), args, reveal)
		},
	}
	cmd.Flags().BoolVar(&reveal, "reveal", false, "显示密钥与 Cookie 明文（默认脱敏）")
	return cmd
}

func runConfigGet(ctx context.Context, args []string, reveal bool) error {
	c, err := env.Client()
	if err != nil {
		return err
	}
	raw, err := c.Config(ctx)
	if err != nil {
		return err
	}
	shown := raw
	if !reveal {
		shown = maskRawConfig(raw)
	}
	if len(args) == 1 {
		return printSingleConfigKey(shown, args[0], reveal)
	}
	if err := env.Out.JSONLine(shown); err != nil {
		return err
	}
	th := env.Out.Theme()
	revealFn := func(forms.Field) bool { return reveal }
	env.Out.Println(sectionsKV(forms.ConfigSections, dotAccessor, raw, revealFn, th))
	if !reveal {
		env.Out.Info("密钥字段已脱敏；需要看原文请加 --reveal。内置引擎详细参数见：ucli live config get")
	}
	return nil
}

func printSingleConfigKey(shown map[string]any, key string, reveal bool) error {
	th := env.Out.Theme()
	if f, ok := forms.LookupConfig(key); ok {
		v := dotAccessor.get(shown, f.Key)
		if err := env.Out.JSONLine(map[string]any{"key": f.Key, "label": f.Label, "value": v}); err != nil {
			return err
		}
		text := forms.Display(v)
		if text == "" {
			text = muted(th, "（空）")
		} else if f.Unit != "" && (!f.Secret || reveal) {
			text += " " + f.Unit
		}
		env.Out.Println(th.KV([][2]string{{f.Label + "（" + f.Key + "）", text}}, 2))
		return nil
	}
	v := dotAccessor.get(shown, strings.TrimSpace(key))
	if v == nil {
		return unknownSetting(forms.ConfigSections, key)
	}
	if err := env.Out.JSONLine(map[string]any{"key": key, "value": v}); err != nil {
		return err
	}
	env.Out.Println(th.KV([][2]string{{key, forms.Display(v)}}, 2))
	return nil
}

func newConfigSetCmd() *cobra.Command {
	values := map[string]*string{}
	cmd := &cobra.Command{
		Use:   "set [key value] [--参数 值]...",
		Short: "修改系统配置（raw map Read-Modify-Write，自动保留所有未改项）",
		Long: "支持两种写法，可任选其一：\n" +
			"  ucli config set workers 5\n" +
			"  ucli config set remoteBasePath /百度网盘\n" +
			"  ucli config set --workers 5 --enable-upload true\n" +
			"提交前会先拉取全量配置并保留未改字段（含 dirs、remotePass、bilibili、姿态门与内置引擎全部设置）。",
		Args: func(_ *cobra.Command, args []string) error {
			if len(args) != 0 && len(args) != 2 {
				return fmt.Errorf("位置参数需要成对提供 <key> <value>（或改用 --参数 形式），实际收到 %d 个", len(args))
			}
			return nil
		},
		ValidArgsFunction: func(_ *cobra.Command, args []string, _ string) ([]string, cobra.ShellCompDirective) {
			if len(args) == 0 {
				return completeConfigKeys(false)
			}
			return nil, cobra.ShellCompDirectiveNoFileComp
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			edits := map[string]any{}
			if len(args) == 2 {
				f, ok := forms.LookupConfig(args[0])
				if !ok {
					return unknownSetting(forms.ConfigSections, args[0])
				}
				if f.ReadOnly {
					return fmt.Errorf("%s（%s）不能通过控制台 API 修改，请直接编辑服务端 config.json", f.Label, f.Key)
				}
				v, err := f.Parse(args[1])
				if err != nil {
					return err
				}
				edits[f.Key] = v
			}
			for _, f := range forms.AllFields(forms.ConfigSections) {
				if f.Flag != "" && cmd.Flags().Changed(f.Flag) {
					if err := forms.Set(edits, forms.ConfigSections, f.Key, *values[f.Key]); err != nil {
						return err
					}
				}
			}
			if len(edits) == 0 {
				return errors.New("请指定要修改的配置项（如 ucli config set workers 5，见 --help）")
			}

			c, err := env.Client()
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			cur, err := c.Config(ctx)
			if err != nil {
				return err
			}
			plan, err := planSettings(forms.ConfigSections, dotAccessor, cur, edits)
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
			outcomes, err := submitSettings(ctx, plan, dotAccessor, c.PutConfig, c.Config)
			if err != nil {
				return err
			}
			res := settingsResult(outcomes, false)
			if err := env.Out.JSONLine(res); err != nil {
				return err
			}
			reportSettings(outcomes, env.Out.Theme())
			return finishSettings(res, "", "ucli config get")
		},
	}
	registerSettingFlags(cmd, forms.ConfigSections, values)
	return cmd
}

func newConfigEditCmd() *cobra.Command {
	return &cobra.Command{
		Use:               "edit",
		Short:             "交互表单编辑系统配置",
		Args:              noArgs,
		ValidArgsFunction: cobra.NoFileCompletions,
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := env.Client()
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			cur, err := c.Config(ctx)
			if err != nil {
				return err
			}
			// NewDraft 按 Field.Key 平铺查表，把嵌套点路径压平一份传给 Draft。
			flatCur := flattenForSections(forms.ConfigSections, cur)
			draft := forms.NewDraft(flatCur, forms.ConfigSections)
			if err := runForm(draft.Form(forms.ConfigSections, env.Out.Theme().HuhTheme(), env.Out.Width())); err != nil {
				return err
			}
			edits, err := draft.Values(forms.ConfigSections)
			if err != nil {
				return err
			}
			plan, err := planSettings(forms.ConfigSections, dotAccessor, cur, edits)
			if err != nil {
				return err
			}
			if plan == nil {
				env.Out.Info("没有改动任何配置")
				return nil
			}
			outcomes, err := submitSettings(ctx, plan, dotAccessor, c.PutConfig, c.Config)
			if err != nil {
				return err
			}
			reportSettings(outcomes, env.Out.Theme())
			return finishSettings(settingsResult(outcomes, false), "", "ucli config get")
		},
	}
}

func newConfigCheckRemoteCmd() *cobra.Command {
	var (
		remoteServer   string
		remoteUser     string
		remotePassFile string
		remoteBasePath string
	)
	cmd := &cobra.Command{
		Use:   "check-remote",
		Short: "预检 OpenList 登录连通性与远端挂载根目录",
		Long: "在保存或调整 OpenList 远端配置前，实时校验登录凭据与挂载根目录是否存在。\n" +
			"仅目标地址与当前配置一致时自动沿用旧凭据；切换其他服务地址须提供新账号与密码文件。\n" +
			"  ucli config check-remote\n" +
			"  ucli config check-remote --remote-base /百度网盘",
		Args: noArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			body := map[string]string{}
			if strings.TrimSpace(remoteServer) != "" {
				body["remoteServer"] = strings.TrimSpace(remoteServer)
			}
			if strings.TrimSpace(remoteUser) != "" {
				body["remoteUser"] = strings.TrimSpace(remoteUser)
			}
			if strings.TrimSpace(remotePassFile) != "" {
				pass, err := readSecretFile(remotePassFile)
				if err != nil {
					return err
				}
				body["remotePass"] = pass
			}
			if strings.TrimSpace(remoteBasePath) != "" {
				body["remoteBasePath"] = strings.TrimSpace(remoteBasePath)
			}

			c, err := env.Client()
			if err != nil {
				return err
			}
			res, err := c.CheckRemotePath(cmd.Context(), body)
			if err != nil {
				return err
			}
			if err := env.Out.JSONLine(res); err != nil {
				return err
			}
			th := env.Out.Theme()
			ic := th.Icons()
			status := th.PaintBold(th.Danger(), ic.Error+" 校验未通过")
			if res.OK {
				status = th.PaintBold(th.Success(), ic.OK+" 校验通过")
			}
			boolBadge := func(b bool) string {
				if b {
					return th.PaintBold(th.Success(), ic.OK+" 是")
				}
				return th.Paint(th.Muted(), ic.Idle+" 否")
			}
			rows := [][2]string{
				{"预检结果", status},
				{"远端根目录", dashIfEmpty(res.ResolvedBase)},
				{"上传安全前缀", dashIfEmpty(res.ResolvedSafeBase)},
				{"目录已存在", boolBadge(res.Exists)},
				{"挂载点正常", boolBadge(res.MountOK)},
				{"详细说明", dashIfEmpty(res.Message)},
			}
			env.Out.Println(th.PaintBold(th.Primary(), "OpenList 远端路径预检") + "\n" + th.KV(rows, 2))
			if !res.OK {
				return errors.New("OpenList 远端路径预检未通过：" + res.Message)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&remoteServer, "remote-server", "", "临时指定 OpenList 地址（留空用当前配置）")
	cmd.Flags().StringVar(&remoteUser, "remote-user", "", "临时指定 OpenList 账号（留空用当前配置）")
	cmd.Flags().StringVar(&remotePassFile, "remote-pass-file", "", "从文件读取临时 OpenList 密码")
	cmd.Flags().StringVar(&remoteBasePath, "remote-base", "", "待检测的远端挂载根目录（如 /百度网盘）")
	return cmd
}

// maskRawConfig 深拷贝原始系统配置并把全部敏感点路径脱敏（包含 --json 输出）。
func maskRawConfig(raw map[string]any) map[string]any {
	cp := deepCloneMap(raw)
	for _, p := range forms.ConfigSecretPaths {
		if s, ok := dotAccessor.get(cp, p).(string); ok && strings.TrimSpace(s) != "" {
			dotAccessor.set(cp, p, Mask(s))
		}
	}
	return cp
}

// flattenForSections 按字段目录把嵌套配置拍平成 map[Field.Key]any，供 forms.NewDraft 使用。
func flattenForSections(sections []forms.Section, raw map[string]any) map[string]any {
	out := make(map[string]any)
	for _, f := range forms.AllFields(sections) {
		out[f.Key] = dotAccessor.get(raw, f.Key)
	}
	return out
}

func completeConfigKeys(includeReadOnly bool) ([]string, cobra.ShellCompDirective) {
	var pairs [][2]string
	for _, f := range forms.AllFields(forms.ConfigSections) {
		if f.ReadOnly && !includeReadOnly {
			continue
		}
		pairs = append(pairs, [2]string{f.Key, f.Label})
	}
	return completions(pairs...)
}
