package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"upload/internal/cli/client"
	"upload/internal/cli/theme"
	"upload/internal/config"
)

func newCookieCmd() *cobra.Command {
	var reveal bool
	cmd := &cobra.Command{
		Use:     "cookie",
		Aliases: []string{"ck", "cookies"},
		Short:   "引擎凭证：不带子命令直接脱敏查看多平台 Cookie 与健康巡检",
		Long: "管理内置录制引擎五平台 Cookie 与外置引擎 config.ini 凭证（不带子命令等价 cookie ls）。\n" +
			"  ucli ck                                # 查看内置五平台 Cookie（默认脱敏）与健康状态\n" +
			"  ucli ck health                         # 查看 Cookie 健康巡检结论\n" +
			"  ucli ck set [douyin]                   # 无回显交互录入（不写平台名自动弹出选择列表）\n" +
			"  ucli ck set bilibili --from-file ck.txt\n" +
			"  ucli ck ext-get / ext-set              # 外置 DouyinLiveRecorder 的 config.ini 凭证",
		Args: noArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runCookieLs(cmd.Context(), reveal)
		},
	}
	cmd.Flags().BoolVar(&reveal, "reveal", false, "显示 Cookie 明文（默认脱敏）")
	cmd.AddCommand(
		newCookieLsCmd(),
		newCookieHealthCmd(),
		newCookieSetCmd(),
		newCookieExtGetCmd(),
		newCookieExtSetCmd(),
	)
	return cmd
}

type cookieRowJSON struct {
	Platform string               `json:"platform"`
	Label    string               `json:"label"`
	Set      bool                 `json:"set"`
	Value    string               `json:"value"`
	Health   *client.CookieHealth `json:"health,omitempty"`
}

func newCookieLsCmd() *cobra.Command {
	var reveal bool
	cmd := &cobra.Command{
		Use:     "ls",
		Aliases: []string{"list", "get"},
		Short:   "查看内置五平台 Cookie（默认脱敏）及健康状态",
		Args:    noArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runCookieLs(cmd.Context(), reveal)
		},
	}
	cmd.Flags().BoolVar(&reveal, "reveal", false, "显示 Cookie 明文（默认脱敏）")
	return cmd
}

func runCookieLs(ctx context.Context, reveal bool) error {
	c, err := env.Client()
	if err != nil {
		return err
	}
	ck, err := c.BuiltinCookies(ctx)
	if err != nil {
		return err
	}
	health, _ := c.CookieHealth(ctx)
	rows := make([]cookieRowJSON, 0, len(client.CookiePlatforms))
	for _, p := range client.CookiePlatforms {
		raw := getBuiltinCookieField(ck, p)
		val := Mask(raw)
		if reveal {
			val = raw
		}
		var hp *client.CookieHealth
		if h, ok := lookupCookieHealth(health, p); ok {
			hc := h
			hp = &hc
		}
		rows = append(rows, cookieRowJSON{
			Platform: p,
			Label:    client.PlatformLabel(p),
			Set:      strings.TrimSpace(raw) != "",
			Value:    val,
			Health:   hp,
		})
	}
	if err := env.Out.JSONLine(rows); err != nil {
		return err
	}
	env.Out.Table(cookieTable(rows, env.Out.Theme(), reveal), "")
	return nil
}

func newCookieHealthCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "health",
		Short: "查看各平台 Cookie 健康巡检状态",
		Args:  noArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := env.Client()
			if err != nil {
				return err
			}
			health, err := c.CookieHealth(cmd.Context())
			if err != nil {
				return err
			}
			if health == nil {
				health = map[string]client.CookieHealth{}
			}
			if err := env.Out.JSONLine(health); err != nil {
				return err
			}
			if len(health) == 0 {
				env.Out.Info("尚未配置任何平台 Cookie，暂无健康检测记录")
				return nil
			}
			th := env.Out.Theme()
			tb := theme.Table{Columns: []theme.Column{
				{Title: "平台"},
				{Title: "健康状态"},
				{Title: "原因", Max: 44},
				{Title: "最近检测", Optional: true},
			}}
			for _, p := range client.CookiePlatforms {
				h, ok := lookupCookieHealth(health, p)
				if !ok {
					continue
				}
				tb.Rows = append(tb.Rows, []string{
					th.PaintBold(th.PlatformColor(titlePlatform(p)), client.PlatformLabel(p)),
					th.HealthBadge(h.State),
					dashIfEmpty(h.Reason),
					muted(th, dashIfEmpty(h.CheckedAt)),
				})
			}
			env.Out.Table(tb, "暂无健康检测记录")
			return nil
		},
	}
}

func newCookieSetCmd() *cobra.Command {
	var (
		fromFile string
		clearVal bool
	)
	cmd := &cobra.Command{
		Use:   "set [platform]",
		Short: "更新单个平台的内置 Cookie（不传平台名交互选择，自动保留其余平台）",
		Long: "更新单个平台的内置 Cookie。为防凭据落入 Shell 历史，不通过位置参数传明文：\n" +
			"  ucli ck set                                  # 交互选择平台并无回显录入\n" +
			"  ucli ck set douyin                           # 交互无回显录入 / 管道传入\n" +
			"  ucli ck set bilibili --from-file ck.txt      # 从文件读取\n" +
			"  ucli ck set twitch --clear                   # 清空该平台 Cookie\n" +
			"可用平台：douyin / kuaishou / soop / bilibili / twitch（也认中文与缩写）。",
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 && isInteractiveTTY() {
				return nil
			}
			return exactArgs(1, "<platform>")(cmd, args)
		},
		ValidArgsFunction: completeCookiePlatforms,
		RunE: func(cmd *cobra.Command, args []string) error {
			var plat string
			if len(args) == 0 {
				items := make([]string, len(client.CookiePlatforms))
				for i, p := range client.CookiePlatforms {
					items[i] = fmt.Sprintf("%-10s %s", p, client.PlatformLabel(p))
				}
				idx, err := env.Select("选择要更新 Cookie 的平台", items)
				if err != nil {
					return err
				}
				plat = client.CookiePlatforms[idx]
			} else {
				var ok bool
				if plat, ok = normalizeCookiePlatform(args[0]); !ok {
					return fmt.Errorf("无法识别平台 %q（可用: %s）", args[0], strings.Join(client.CookiePlatforms, " / "))
				}
			}
			if fromFile != "" && clearVal {
				return errors.New("--from-file 与 --clear 不能同时使用")
			}
			label := client.PlatformLabel(plat)
			var val string
			switch {
			case clearVal:
				if err := env.MustConfirm(fmt.Sprintf("确认清空 %s 的内置 Cookie？清空后该平台录制画质或防爬能力可能受影响。", label)); err != nil {
					return err
				}
			case fromFile != "":
				raw, err := readSecretFile(fromFile)
				if err != nil {
					return err
				}
				val = raw
			default:
				s, err := env.ReadSecret(label + " Cookie")
				if err != nil {
					return err
				}
				val = strings.TrimSpace(s)
				if val == "" {
					return errors.New("Cookie 内容为空；若要清空请使用 --clear")
				}
			}

			c, err := env.Client()
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			// 服务端整体替换五个平台：先拉取再只改目标平台。
			cur, err := c.BuiltinCookies(ctx)
			if err != nil {
				return err
			}
			setBuiltinCookieField(&cur, plat, val)
			if err := c.PutBuiltinCookies(ctx, cur); err != nil {
				return err
			}
			if clearVal {
				env.Out.Done(fmt.Sprintf("已清空 %s 的内置 Cookie", label),
					map[string]any{"platform": plat, "set": false, "length": 0})
			} else {
				env.Out.Done(fmt.Sprintf("已更新 %s 的内置 Cookie（%s）", label, Mask(val)),
					map[string]any{"platform": plat, "set": true, "length": len([]rune(val))})
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&fromFile, "from-file", "", "从文件读取 Cookie 内容（自动去除首尾换行）")
	cmd.Flags().BoolVar(&clearVal, "clear", false, "清空该平台的 Cookie（默认二次确认）")
	return cmd
}

func newCookieExtGetCmd() *cobra.Command {
	var reveal bool
	cmd := &cobra.Command{
		Use:   "ext-get",
		Short: "查看外置引擎 config.ini 中的 Cookie 与录制路径",
		Args:  noArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := env.Client()
			if err != nil {
				return err
			}
			m, err := c.ExtCookies(cmd.Context())
			if err != nil {
				return err
			}
			out := make(map[string]string, len(client.ExtCookieKeys))
			for _, k := range client.ExtCookieKeys {
				v := m[k]
				if k != "liveSavePath" && !reveal {
					v = Mask(v)
				}
				out[k] = v
			}
			if err := env.Out.JSONLine(out); err != nil {
				return err
			}
			th := env.Out.Theme()
			rows := [][2]string{
				{"抖音 Cookie", extValueLabel(out["douyin"], th)},
				{"快手 Cookie", extValueLabel(out["kuaishou"], th)},
				{"SOOP Cookie", extValueLabel(out["sooplive"], th)},
				{"录制保存路径", extValueLabel(out["liveSavePath"], th)},
			}
			env.Out.Println(th.PaintBold(th.Primary(), "外置引擎凭证（config.ini）") + "\n" + th.KV(rows, 2))
			return nil
		},
	}
	cmd.Flags().BoolVar(&reveal, "reveal", false, "显示 Cookie 明文（默认脱敏）")
	return cmd
}

func newCookieExtSetCmd() *cobra.Command {
	var (
		douyinFile, kuaishouFile, soopFile    string
		clearDouyin, clearKuaishou, clearSoop bool
		savePath                              string
		promptPlat                            string
	)
	cmd := &cobra.Command{
		Use:   "ext-set",
		Short: "更新外置引擎 config.ini 中的 Cookie 或录制保存路径（自动保留未改项）",
		Long: "局部更新外置 DouyinLiveRecorder 的 config.ini 凭证，未指定的键自动从服务端读取保留。\n" +
			"  ucli cookie ext-set --douyin-file dy.ck --save-path /data/live\n" +
			"  ucli cookie ext-set --prompt douyin         # 交互无回显录入或管道传入",
		Args: noArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			edits := map[string]string{}
			applyFile := func(key, path string, clearFlag bool) error {
				if path != "" && clearFlag {
					return fmt.Errorf("%s 不能同时指定文件与清空", key)
				}
				if clearFlag {
					edits[key] = ""
					return nil
				}
				if path != "" {
					v, err := readSecretFile(path)
					if err != nil {
						return err
					}
					edits[key] = v
				}
				return nil
			}
			if err := applyFile("douyin", douyinFile, clearDouyin); err != nil {
				return err
			}
			if err := applyFile("kuaishou", kuaishouFile, clearKuaishou); err != nil {
				return err
			}
			if err := applyFile("sooplive", soopFile, clearSoop); err != nil {
				return err
			}
			if cmd.Flags().Changed("save-path") {
				edits["liveSavePath"] = strings.TrimSpace(savePath)
			}
			if strings.TrimSpace(promptPlat) != "" {
				key, ok := normalizeExtCookieKey(promptPlat)
				if !ok {
					return fmt.Errorf("--prompt 只支持 douyin / kuaishou / sooplive，实际为 %q", promptPlat)
				}
				v, err := env.ReadSecret("外置 " + key + " Cookie")
				if err != nil {
					return err
				}
				edits[key] = strings.TrimSpace(v)
			}
			if len(edits) == 0 {
				return errors.New("请至少指定一项要修改的内容（如 --douyin-file / --save-path / --prompt，见 --help）")
			}

			c, err := env.Client()
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			cur, err := c.ExtCookies(ctx)
			if err != nil {
				return err
			}
			merged := make(map[string]string, len(client.ExtCookieKeys))
			for _, k := range client.ExtCookieKeys {
				merged[k] = cur[k]
			}
			changed := make([]string, 0, len(edits))
			for k, v := range edits {
				merged[k] = v
				changed = append(changed, k)
			}
			if err := c.PutExtCookies(ctx, merged); err != nil {
				return err
			}
			env.Out.Done(fmt.Sprintf("已更新外置引擎凭证（%d 项：%s）", len(changed), strings.Join(changed, "、")),
				map[string]any{"changed": changed})
			return nil
		},
	}
	cmd.Flags().StringVar(&douyinFile, "douyin-file", "", "从文件读取抖音 Cookie")
	cmd.Flags().StringVar(&kuaishouFile, "kuaishou-file", "", "从文件读取快手 Cookie")
	cmd.Flags().StringVar(&soopFile, "sooplive-file", "", "从文件读取 SOOP Cookie")
	cmd.Flags().BoolVar(&clearDouyin, "clear-douyin", false, "清空外置抖音 Cookie")
	cmd.Flags().BoolVar(&clearKuaishou, "clear-kuaishou", false, "清空外置快手 Cookie")
	cmd.Flags().BoolVar(&clearSoop, "clear-sooplive", false, "清空外置 SOOP Cookie")
	cmd.Flags().StringVar(&savePath, "save-path", "", "外置录制保存路径（live_path）")
	cmd.Flags().StringVar(&promptPlat, "prompt", "", "交互无回显录入指定平台 Cookie：douyin / kuaishou / sooplive")
	return cmd
}

func cookieTable(rows []cookieRowJSON, th theme.Theme, reveal bool) theme.Table {
	valMax := 36
	if reveal {
		valMax = 0
	}
	tb := theme.Table{Columns: []theme.Column{
		{Title: "平台"},
		{Title: "状态"},
		{Title: "健康巡检"},
		{Title: "凭据", Max: valMax},
		{Title: "原因", Optional: true, Max: 32},
	}}
	ic := th.Icons()
	for _, r := range rows {
		st := muted(th, ic.Idle+" 未配置")
		if r.Set {
			st = th.PaintBold(th.Success(), ic.OK+" 已配置")
		}
		healthCell := muted(th, "-")
		reason := "-"
		if r.Health != nil {
			healthCell = th.HealthBadge(r.Health.State)
			reason = dashIfEmpty(r.Health.Reason)
		}
		valCell := muted(th, "（未设置）")
		if r.Set {
			valCell = r.Value
		}
		tb.Rows = append(tb.Rows, []string{
			th.PaintBold(th.PlatformColor(titlePlatform(r.Platform)), r.Label),
			st,
			healthCell,
			valCell,
			reason,
		})
	}
	return tb
}

func extValueLabel(v string, th theme.Theme) string {
	if strings.TrimSpace(v) == "" {
		return muted(th, "（未设置）")
	}
	return v
}

func normalizeCookiePlatform(s string) (string, bool) {
	if p, ok := canonicalPlatform(s); ok {
		return strings.ToLower(p), true
	}
	low := strings.ToLower(strings.TrimSpace(s))
	if client.ValidCookiePlatform(low) {
		return low, true
	}
	return "", false
}

func normalizeExtCookieKey(s string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "douyin", "dy", "抖音":
		return "douyin", true
	case "kuaishou", "ks", "快手":
		return "kuaishou", true
	case "soop", "sooplive":
		return "sooplive", true
	}
	return "", false
}

func titlePlatform(low string) string {
	switch low {
	case "douyin":
		return "Douyin"
	case "kuaishou":
		return "Kuaishou"
	case "soop":
		return "Soop"
	case "bilibili":
		return "Bilibili"
	case "twitch":
		return "Twitch"
	}
	return low
}

func lookupCookieHealth(m map[string]client.CookieHealth, low string) (client.CookieHealth, bool) {
	if len(m) == 0 {
		return client.CookieHealth{}, false
	}
	if h, ok := m[titlePlatform(low)]; ok {
		return h, true
	}
	if h, ok := m[low]; ok {
		return h, true
	}
	return client.CookieHealth{}, false
}

func getBuiltinCookieField(ck config.BuiltinCookies, plat string) string {
	switch plat {
	case "douyin":
		return ck.Douyin
	case "kuaishou":
		return ck.Kuaishou
	case "soop":
		return ck.Soop
	case "bilibili":
		return ck.Bilibili
	case "twitch":
		return ck.Twitch
	}
	return ""
}

func setBuiltinCookieField(ck *config.BuiltinCookies, plat, val string) {
	switch plat {
	case "douyin":
		ck.Douyin = val
	case "kuaishou":
		ck.Kuaishou = val
	case "soop":
		ck.Soop = val
	case "bilibili":
		ck.Bilibili = val
	case "twitch":
		ck.Twitch = val
	}
}

func readSecretFile(path string) (string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("读取文件 %s 失败: %w", path, err)
	}
	return strings.TrimSpace(strings.TrimPrefix(string(raw), "\ufeff")), nil
}

func completeCookiePlatforms(_ *cobra.Command, args []string, _ string) ([]string, cobra.ShellCompDirective) {
	if len(args) > 0 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	pairs := make([][2]string, len(client.CookiePlatforms))
	for i, p := range client.CookiePlatforms {
		pairs[i] = [2]string{p, client.PlatformLabel(p)}
	}
	return completions(pairs...)
}
