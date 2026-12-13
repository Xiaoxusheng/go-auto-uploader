package cmd

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"upload/internal/cli/client"
	"upload/internal/cli/theme"
)

func newExtCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "ext",
		Aliases: []string{"external"},
		Short:   "外部 Docker 引擎：不带子命令直接看容器状态，也可启停与管名单",
		Long: "管理外置 DouyinLiveRecorder Docker 容器与 URL_config.ini 主播名单（不带子命令等价 ext status）。\n" +
			"  ucli ext                             # 容器状态与当前活跃主播\n" +
			"  ucli ext start | stop | restart      # 启停或重启容器\n" +
			"  ucli ext logs                        # 查看容器尾部日志\n" +
			"  ucli ext streamers [ls|add|toggle|rm]",
		Args: noArgs,
		RunE: func(cmd *cobra.Command, args []string) error { return runExtStatus(cmd.Context()) },
	}
	cmd.AddCommand(
		newExtStatusCmd(),
		newExtControlCmd("start", "启动外置录制 Docker 容器", "已启动外置录制容器", ""),
		newExtControlCmd("stop", "停止外置录制 Docker 容器（默认二次确认）", "已停止外置录制容器", "确认停止外置录制 Docker 容器？正在进行的录制会立即中断。"),
		newExtControlCmd("restart", "重启外置录制 Docker 容器", "已重启外置录制容器", ""),
		newExtLogsCmd(),
		newExtStreamersCmd(),
	)
	return cmd
}

func newExtStatusCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "查看外置容器状态与活跃主播",
		Args:  noArgs,
		RunE:  func(cmd *cobra.Command, args []string) error { return runExtStatus(cmd.Context()) },
	}
}

func runExtStatus(ctx context.Context) error {
	c, err := env.Client()
	if err != nil {
		return err
	}
	st, err := c.ExtStatus(ctx)
	if err != nil {
		return err
	}
	active, _ := c.ActiveStreamers(ctx)
	if active == nil {
		active = []string{}
	}
	res := map[string]any{"status": st, "active_streamers": active}
	if err := env.Out.JSONLine(res); err != nil {
		return err
	}
	th := env.Out.Theme()
	line := th.PaintBold(th.Primary(), "外置 Docker 容器") + "   " + extStatusBadge(st, th)
	activeLine := muted(th, "当前无活跃写入主播")
	if len(active) > 0 {
		activeLine = th.PaintBold(th.Success(), strings.Join(active, "、"))
	}
	env.Out.Println(line + "\n" + muted(th, "活跃录制主播 ") + activeLine)
	return nil
}

func newExtControlCmd(action, short, doneMsg, confirmMsg string) *cobra.Command {
	return &cobra.Command{
		Use:   action,
		Short: short,
		Args:  noArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if confirmMsg != "" {
				if err := env.MustConfirm(confirmMsg); err != nil {
					return err
				}
			}
			c, err := env.Client()
			if err != nil {
				return err
			}
			if err := c.ExtControl(cmd.Context(), action); err != nil {
				return err
			}
			env.Out.Done(doneMsg, map[string]any{"action": action})
			return nil
		},
	}
}

func newExtLogsCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "logs",
		Short: "拉取外置 Docker 容器尾部日志",
		Args:  noArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := env.Client()
			if err != nil {
				return err
			}
			raw, err := c.ExtLogs(cmd.Context())
			if err != nil {
				return err
			}
			if err := env.Out.JSONLine(map[string]string{"logs": raw}); err != nil {
				return err
			}
			lines := strings.Split(strings.TrimRight(raw, "\r\n"), "\n")
			for i := range lines {
				lines[i] = strings.TrimRight(lines[i], " \t\r")
			}
			if strings.TrimSpace(raw) == "" {
				env.Out.Info("容器日志为空")
				return nil
			}
			env.Out.Println(strings.Join(lines, "\n"))
			return nil
		},
	}
}

func newExtStreamersCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "streamers",
		Aliases: []string{"st"},
		Short:   "管理外置引擎主播名单（URL_config.ini，不带子命令直接列出）",
		Args:    noArgs,
		RunE:    func(cmd *cobra.Command, args []string) error { return runExtStreamersLs(cmd.Context()) },
	}
	cmd.AddCommand(
		newExtStreamersLsCmd(),
		newExtStreamersAddCmd(),
		newExtStreamersToggleCmd(),
		newExtStreamersRmCmd(),
	)
	return cmd
}

func newExtStreamersLsCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "ls",
		Aliases: []string{"list"},
		Short:   "查看外置主播名单",
		Args:    noArgs,
		RunE:    func(cmd *cobra.Command, args []string) error { return runExtStreamersLs(cmd.Context()) },
	}
}

func runExtStreamersLs(ctx context.Context) error {
	c, err := env.Client()
	if err != nil {
		return err
	}
	list, err := c.Streamers(ctx)
	if err != nil {
		return err
	}
	if list == nil {
		list = []client.Streamer{}
	}
	if err := env.Out.JSONLine(list); err != nil {
		return err
	}
	if len(list) == 0 {
		env.Out.Info("外置名单为空")
		return nil
	}
	activeList, _ := c.ActiveStreamers(ctx)
	activeSet := map[string]bool{}
	for _, a := range activeList {
		activeSet[strings.ToLower(strings.TrimSpace(a))] = true
	}
	env.Out.Table(extStreamersTable(list, activeSet, env.Out.Theme()), "")
	enabled := 0
	for _, st := range list {
		if st.Active {
			enabled++
		}
	}
	env.Out.Info(fmt.Sprintf("共 %d 条 · 启用 %d · 禁用 %d", len(list), enabled, len(list)-enabled))
	return nil
}

func newExtStreamersAddCmd() *cobra.Command {
	var (
		name     string
		disabled bool
	)
	cmd := &cobra.Command{
		Use:   "add <url>",
		Short: "向外置名单添加一个直播间（自动保留原有名单）",
		Args:  exactArgs(1, "<url>"),
		RunE: func(cmd *cobra.Command, args []string) error {
			u := strings.TrimSpace(args[0])
			if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
				return fmt.Errorf("无效的地址 %q：需要以 http:// 或 https:// 开头", u)
			}
			c, err := env.Client()
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			list, err := c.Streamers(ctx)
			if err != nil {
				return err
			}
			for _, st := range list {
				if strings.EqualFold(strings.TrimSpace(st.URL), u) {
					return fmt.Errorf("外置名单里已经存在 %s", u)
				}
			}
			entry := client.Streamer{URL: u, Name: strings.TrimSpace(name), Active: !disabled}
			list = append(list, entry)
			if err := c.PutStreamers(ctx, list); err != nil {
				return err
			}
			env.Out.Done(fmt.Sprintf("已添加到外置名单：%s", streamerLabel(entry)),
				map[string]any{"url": entry.URL, "name": entry.Name, "active": entry.Active})
			return nil
		},
	}
	cmd.Flags().StringVar(&name, "name", "", "主播名备注")
	cmd.Flags().BoolVar(&disabled, "disabled", false, "以禁用状态（# 前缀）添加")
	return cmd
}

func newExtStreamersToggleCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "toggle [序号|主播名|地址]",
		Short: "切换外置名单条目的启用 / 禁用状态（不传参交互选择）",
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 && isInteractiveTTY() {
				return nil
			}
			return exactArgs(1, "<target>")(cmd, args)
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := env.Client()
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			list, err := c.Streamers(ctx)
			if err != nil {
				return err
			}
			var idx int
			if len(args) == 0 {
				idx, err = pickStreamerIndex(list, "选择要切换启用/禁用的外置主播")
			} else {
				idx, err = resolveStreamerIndex(list, args[0])
			}
			if err != nil {
				return err
			}
			list[idx].Active = !list[idx].Active
			if err := c.PutStreamers(ctx, list); err != nil {
				return err
			}
			state := "启用"
			if !list[idx].Active {
				state = "禁用"
			}
			env.Out.Done(fmt.Sprintf("已%s外置主播 %s", state, streamerLabel(list[idx])),
				map[string]any{"url": list[idx].URL, "name": list[idx].Name, "active": list[idx].Active})
			return nil
		},
	}
}

func newExtStreamersRmCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "rm [序号|主播名|地址]",
		Aliases: []string{"remove"},
		Short:   "从外置名单删除条目（不传参交互选择，默认二次确认）",
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 && isInteractiveTTY() {
				return nil
			}
			return exactArgs(1, "<target>")(cmd, args)
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := env.Client()
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			list, err := c.Streamers(ctx)
			if err != nil {
				return err
			}
			var idx int
			if len(args) == 0 {
				idx, err = pickStreamerIndex(list, "选择要删除的外置主播")
			} else {
				idx, err = resolveStreamerIndex(list, args[0])
			}
			if err != nil {
				return err
			}
			target := list[idx]
			if err := env.MustConfirm(fmt.Sprintf("确认从外置名单删除 %s？", streamerLabel(target))); err != nil {
				return err
			}
			next := append(list[:idx], list[idx+1:]...)
			if err := c.PutStreamers(ctx, next); err != nil {
				return err
			}
			env.Out.Done(fmt.Sprintf("已从外置名单删除 %s", streamerLabel(target)),
				map[string]any{"url": target.URL, "name": target.Name})
			return nil
		},
	}
}

func pickStreamerIndex(list []client.Streamer, title string) (int, error) {
	if len(list) == 0 {
		return -1, errors.New("外置名单为空")
	}
	items := make([]string, len(list))
	for i, st := range list {
		state := "禁用"
		if st.Active {
			state = "启用"
		}
		items[i] = fmt.Sprintf("#%d [%s] %s", i+1, state, streamerLabel(st))
	}
	return env.Select(title, items)
}

func extStatusBadge(status string, th theme.Theme) string {
	ic := th.Icons()
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "running":
		return th.PaintBold(th.Success(), ic.Rec+" 运行中")
	case "exited", "stopped", "paused":
		return th.Paint(th.Muted(), ic.Pause+" "+status)
	case "未配置", "":
		return th.Paint(th.Muted(), ic.Idle+" 未配置")
	default:
		if strings.Contains(status, "异常") || strings.Contains(status, "离线") {
			return th.PaintBold(th.Danger(), ic.Error+" "+status)
		}
		return th.PaintBold(th.Warning(), ic.Busy+" "+status)
	}
}

func extStreamersTable(list []client.Streamer, activeSet map[string]bool, th theme.Theme) theme.Table {
	tb := theme.Table{Columns: []theme.Column{
		{Title: "#", Right: true, Min: 2},
		{Title: "状态"},
		{Title: "主播名", Max: 22},
		{Title: "地址", Max: 64},
	}}
	ic := th.Icons()
	for i, st := range list {
		badge := th.Paint(th.Muted(), ic.Pause+" 禁用")
		if st.Active {
			if st.Name != "" && activeSet[strings.ToLower(strings.TrimSpace(st.Name))] {
				badge = th.PaintBold(th.Danger(), ic.Rec+" 录制中")
			} else {
				badge = th.PaintBold(th.Success(), ic.OK+" 启用")
			}
		}
		tb.Rows = append(tb.Rows, []string{
			muted(th, strconv.Itoa(i+1)),
			badge,
			dashIfEmpty(st.Name),
			st.URL,
		})
	}
	return tb
}

func streamerLabel(st client.Streamer) string {
	if st.Name != "" {
		return fmt.Sprintf("%s（%s）", st.Name, st.URL)
	}
	return st.URL
}

// resolveStreamerIndex 支持按 1 基序号、精确地址或主播名/地址子串定位外置名单条目。
func resolveStreamerIndex(list []client.Streamer, query string) (int, error) {
	if len(list) == 0 {
		return -1, errors.New("外置名单为空")
	}
	q := strings.TrimSpace(query)
	if n, err := strconv.Atoi(q); err == nil && n >= 1 && n <= len(list) {
		return n - 1, nil
	}
	low := strings.ToLower(q)
	var hits []int
	for i, st := range list {
		if strings.EqualFold(st.URL, q) || (st.Name != "" && strings.EqualFold(st.Name, q)) {
			return i, nil
		}
		if strings.Contains(strings.ToLower(st.Name), low) || strings.Contains(strings.ToLower(st.URL), low) {
			hits = append(hits, i)
		}
	}
	switch len(hits) {
	case 0:
		return -1, fmt.Errorf("外置名单中没有匹配 %q 的条目（可用 ucli ext streamers ls 查看序号）", q)
	case 1:
		return hits[0], nil
	default:
		labels := make([]string, len(hits))
		for i, idx := range hits {
			labels[i] = fmt.Sprintf("#%d %s", idx+1, streamerLabel(list[idx]))
		}
		choice, err := env.Select(fmt.Sprintf("匹配到 %d 条外置名单，请选择：", len(hits)), labels)
		if err != nil {
			return -1, err
		}
		return hits[choice], nil
	}
}
