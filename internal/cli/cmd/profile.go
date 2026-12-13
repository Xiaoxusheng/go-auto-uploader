package cmd

import (
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"upload/internal/cli/theme"
)

func newProfileCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "profile",
		Aliases: []string{"prof"},
		Short:   "管理多服务器 Profile（不带子命令直接列出）",
		Long: "Profile 记住每台 uploader 的地址与登录令牌；凭据文件权限 0600，不保存密码。\n" +
			"任何命令都能用 -p / --profile 临时指向另一台服务器，例如：ucli -p tokyo ls",
		Args: noArgs,
		RunE: runProfileList,
	}
	cmd.AddCommand(newProfileListCmd(), newProfileAddCmd(), newProfileUseCmd(), newProfileRMCmd())
	return cmd
}

// newTopUseCmd 顶层短命令：ucli use [name]（等价 ucli profile use）。
func newTopUseCmd() *cobra.Command {
	c := newProfileUseCmd()
	c.Short = "切换当前服务器 Profile（等价 profile use，不传名称交互选择）"
	return c
}

// profileRow profile list 的一行，也是 --json 输出的结构。
type profileRow struct {
	Name   string `json:"name"`
	Server string `json:"server"`
	// Current 是否为不带 -p 时默认使用的 Profile。
	Current bool `json:"current"`
	// LoginState 登录状态：logged_in / expired / logged_out。
	LoginState  string `json:"login_state"`
	TokenExpiry string `json:"token_expiry,omitempty"`
}

// 登录状态取值。
const (
	loginLoggedIn  = "logged_in"
	loginExpired   = "expired"
	loginLoggedOut = "logged_out"
)

func profileRows() ([]profileRow, string) {
	store := env.Store
	current := ""
	if name, _, err := store.Current(); err == nil {
		current = name
	}
	rows := make([]profileRow, 0, len(store.Names()))
	for _, name := range store.Names() {
		p, _ := store.Get(name)
		row := profileRow{Name: name, Server: p.ServerURL, Current: name == current, TokenExpiry: formatExpiry(p.Expiry)}
		switch {
		case p.Token == "":
			row.LoginState = loginLoggedOut
		case p.Expiry > 0 && time.Now().UnixMilli() >= p.Expiry:
			row.LoginState = loginExpired
		default:
			row.LoginState = loginLoggedIn
		}
		rows = append(rows, row)
	}
	return rows, current
}

func newProfileListCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "列出全部 Profile",
		Args:    noArgs,
		RunE:    runProfileList,
	}
}

func runProfileList(_ *cobra.Command, _ []string) error {
	rows, _ := profileRows()
	if err := env.Out.JSONLine(rows); err != nil {
		return err
	}
	if len(rows) == 0 {
		env.Out.Info("还没有任何 Profile。添加第一个：ucli login -s <服务端地址> -u <账号>")
		return nil
	}
	env.Out.Table(profileTable(rows), "")
	return nil
}

func profileTable(rows []profileRow) theme.Table {
	th := env.Out.Theme()
	ic := th.Icons()
	// 选中标记占的列数：未选中的行补同样宽度的空格，保证名称列对齐。
	blank := theme.Pad("", theme.Width(ic.Cursor)+1)
	tb := theme.Table{Columns: []theme.Column{
		{Title: "名称", Max: 32},
		{Title: "服务端"},
		{Title: "登录状态"},
		{Title: "令牌有效期", Optional: true},
	}}
	for _, r := range rows {
		name := blank + r.Name
		if r.Current {
			name = th.PaintBold(th.Primary(), ic.Cursor+" "+r.Name)
		}
		var state string
		switch r.LoginState {
		case loginLoggedIn:
			state = th.PaintBold(th.Success(), ic.OK+" 已登录")
		case loginExpired:
			state = th.PaintBold(th.Warning(), ic.Warn+" 令牌已过期")
		default:
			state = th.Paint(th.Muted(), ic.Idle+" 未登录")
		}
		expiry := r.TokenExpiry
		if expiry == "" {
			expiry = "-"
		}
		tb.Rows = append(tb.Rows, []string{name, r.Server, state, expiry})
	}
	return tb
}

func newProfileAddCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "add [name] <服务端地址>",
		Short: "登记一台服务器（只存地址，登录请用 ucli login）",
		Long: "登记一台服务器。只写一个参数时把它当作服务端地址，Profile 名按主机名自动生成，例如：\n" +
			"  ucli profile add https://rec.example.com\n" +
			"  ucli profile add prod https://rec.example.com",
		Args: rangeArgs(1, 2, "[name] <服务端地址>"),
		RunE: func(cmd *cobra.Command, args []string) error {
			name, server := "", args[0]
			if len(args) == 2 {
				name, server = args[0], args[1]
			}
			saved, err := env.Store.Add(name, server)
			if err != nil {
				return err
			}
			p, _ := env.Store.Get(saved)
			_, current := profileRows()
			msg := fmt.Sprintf("已登记 Profile「%s」→ %s", saved, p.ServerURL)
			if current == "" {
				msg += "，当前没有其他 Profile，它将作为默认 Profile"
			}
			if p.Token == "" {
				msg += fmt.Sprintf("。登录：ucli -p %s login", saved)
			}
			env.Out.Done(msg, map[string]any{"profile": saved, "server": p.ServerURL})
			return nil
		},
	}
}

func newProfileUseCmd() *cobra.Command {
	return &cobra.Command{
		Use:               "use [name]",
		Short:             "切换当前 Profile（不传名称时交互选择）",
		Args:              rangeArgs(0, 1, "[name]"),
		ValidArgsFunction: completeProfiles,
		RunE: func(cmd *cobra.Command, args []string) error {
			var name string
			if len(args) == 1 {
				name = args[0]
			} else {
				picked, err := pickProfile("选择要切换的服务器 Profile")
				if err != nil {
					return err
				}
				name = picked
			}
			if err := env.Store.Use(name); err != nil {
				return err
			}
			p, _ := env.Store.Get(name)
			env.Out.Done(fmt.Sprintf("当前 Profile 已切换为「%s」（%s）", name, p.ServerURL),
				map[string]any{"profile": name, "server": p.ServerURL})
			return nil
		},
	}
}

func newProfileRMCmd() *cobra.Command {
	return &cobra.Command{
		Use:               "rm [name]",
		Short:             "删除 Profile（不影响服务端与录制）",
		Args:              rangeArgs(0, 1, "[name]"),
		ValidArgsFunction: completeProfiles,
		RunE: func(cmd *cobra.Command, args []string) error {
			var name string
			if len(args) == 1 {
				name = args[0]
			} else {
				picked, err := pickProfile("选择要删除的 Profile")
				if err != nil {
					return err
				}
				name = picked
			}
			p, ok := env.Store.Get(name)
			if !ok {
				return fmt.Errorf("Profile %q 不存在（可用: %s）", name, strings.Join(env.Store.Names(), ", "))
			}
			if err := env.Store.Remove(name); err != nil {
				return err
			}
			env.Out.Done(fmt.Sprintf("已删除 Profile「%s」", name), map[string]any{"profile": name})
			if p.Token != "" {
				env.Out.Warn("该 Profile 保存的令牌没有在服务端吊销，过期前仍然有效；介意的话请登录后执行 ucli logout")
			}
			return nil
		},
	}
}

func pickProfile(title string) (string, error) {
	if !env.Interactive {
		return "", fmt.Errorf("需要 1 个参数（<name>），请指定 Profile 名称")
	}
	rows, _ := profileRows()
	if len(rows) == 0 {
		return "", fmt.Errorf("还没有任何 Profile，请先执行 ucli login -s <服务端地址> -u <账号>")
	}
	items := make([]string, len(rows))
	for i, r := range rows {
		cur := ""
		if r.Current {
			cur = "（当前）"
		}
		items[i] = fmt.Sprintf("%s%s  ·  %s", r.Name, cur, r.Server)
	}
	idx, err := env.Select(title, items)
	if err != nil {
		return "", err
	}
	return rows[idx].Name, nil
}

// completeProfiles 给 <name> 参数补全 Profile 名，说明栏是服务端地址（当前 Profile 另加标注）。
func completeProfiles(_ *cobra.Command, _ []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	var out []string
	for _, name := range env.Store.Names() {
		if !strings.HasPrefix(name, toComplete) {
			continue
		}
		desc := ""
		if p, ok := env.Store.Get(name); ok {
			desc = p.ServerURL
		}
		if name == env.ProfileName {
			desc += "（当前）"
		}
		out = append(out, name+"\t"+desc)
	}
	return out, cobra.ShellCompDirectiveNoFileComp
}
