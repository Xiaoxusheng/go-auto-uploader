package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/spf13/cobra"

	"upload/internal/cli/client"
	"upload/internal/cli/theme"
)

func newLiveCmd() *cobra.Command {
	var (
		watch    bool
		status   string
		platform string
	)
	cmd := &cobra.Command{
		Use:   "live",
		Short: "内置直播任务：不带子命令直接查看列表，也可增删改控",
		Long: "内置录制引擎的直播任务（不带子命令等价 live ls / ucli ls）。\n" +
			"接受 [target] 的命令支持：主播名关键字 / 房间号 / 平台_房间号；交互终端不写目标时自动弹出模糊选择列表。",
		Args: noArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runLiveLs(cmd.Context(), status, platform, watch)
		},
	}
	cmd.Flags().StringVar(&status, "status", "", "按状态大类筛选：live / idle / transient / paused / skipped / error")
	cmd.Flags().StringVarP(&platform, "platform", "P", "", "按平台筛选：douyin / bilibili / kuaishou / twitch / soop")
	cmd.Flags().BoolVarP(&watch, "watch", "w", false, "实时刷新（WS 推送驱动，q / Ctrl+C 退出）")
	cmd.AddCommand(newLiveLsCmd(), newLiveAddCmd(), newLiveFlagsCmd(), newLiveConfigCmd(), newLiveStatsCmd())
	for _, a := range liveActions {
		cmd.AddCommand(newLiveActionCmd(a))
	}
	cmd.AddCommand(newLivePauseAllCmd(), newLiveResumeAllCmd())
	return cmd
}

// —— 查看 ——

// statusFilters --status 的取值 → 状态大类。中英文都认。
var statusFilters = map[string]theme.StatusClass{
	"live":      theme.ClassLive,
	"recording": theme.ClassLive,
	"录制中":       theme.ClassLive,
	"idle":      theme.ClassIdle,
	"monitor":   theme.ClassIdle,
	"监控中":       theme.ClassIdle,
	"transient": theme.ClassTransient,
	"过渡":        theme.ClassTransient,
	"paused":    theme.ClassPaused,
	"暂停":        theme.ClassPaused,
	"skipped":   theme.ClassSkipped,
	"跳过":        theme.ClassSkipped,
	"error":     theme.ClassError,
	"异常":        theme.ClassError,
}

// taskFilter live ls 的筛选条件；零值表示不过滤。
type taskFilter struct {
	// class 非 nil 时只保留该状态大类。
	class *theme.StatusClass
	// platform 平台英文名或别名的前缀。
	platform string
}

func (f taskFilter) apply(tasks []client.BuiltinTask) []client.BuiltinTask {
	if f.class == nil && f.platform == "" {
		return tasks
	}
	out := make([]client.BuiltinTask, 0, len(tasks))
	for _, t := range tasks {
		if f.class != nil && theme.ClassOf(t.Status) != *f.class {
			continue
		}
		if !matchPlatform(t.Platform, f.platform) {
			continue
		}
		out = append(out, t)
	}
	return out
}

func newLiveLsCmd() *cobra.Command {
	var (
		watch    bool
		status   string
		platform string
	)
	cmd := &cobra.Command{
		Use:     "ls",
		Aliases: []string{"list"},
		Short:   "查看全部直播任务（支持 -w 实时刷新、-P 按平台筛选）",
		Args:    noArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runLiveLs(cmd.Context(), status, platform, watch)
		},
	}
	cmd.Flags().StringVar(&status, "status", "", "按状态大类筛选：live / idle / transient / paused / skipped / error")
	cmd.Flags().StringVarP(&platform, "platform", "P", "", "按平台筛选：douyin / bilibili / kuaishou / twitch / soop")
	cmd.Flags().BoolVarP(&watch, "watch", "w", false, "实时刷新（WS 推送驱动，q / Ctrl+C 退出）")
	return cmd
}

func runLiveLs(ctx context.Context, status, platform string, watch bool) error {
	var filter taskFilter
	if status = strings.TrimSpace(status); status != "" {
		cls, ok := statusFilters[strings.ToLower(status)]
		if !ok {
			return fmt.Errorf("未知的 --status 取值 %q（可用: live / idle / transient / paused / skipped / error）", status)
		}
		filter.class = &cls
	}
	filter.platform = platform

	c, err := env.Client()
	if err != nil {
		return err
	}
	if watch {
		return runWatch(ctx, c, liveWatchSpec(c, filter))
	}
	tasks, err := c.BuiltinTasks(ctx)
	if err != nil {
		return err
	}
	tasks = filter.apply(tasks)
	if err := env.Out.JSONLine(tasks); err != nil {
		return err
	}
	env.Out.Println(liveView(tasks, env.Out.Theme(), env.Out.Width(), 0))
	return nil
}

// liveWatchSpec 直播任务的实时视图：服务端每 2 秒推一次完整任务列表。
func liveWatchSpec(c *client.Client, filter taskFilter) watchSpec {
	// 服务端不管列表有没有变都会定时推送；记下上一帧的原文，内容没变就不触发重绘 / 重新输出。
	var last string
	return watchSpec{
		Title:       "直播任务",
		HeaderLines: 4, // 标题概况(1) + 空行(1) + 表头(1) + 分隔线(1) 滚屏时吸顶不动
		Fetch: func(ctx context.Context) (any, error) {
			tasks, err := c.BuiltinTasks(ctx)
			return filter.apply(tasks), err
		},
		Apply: func(ev client.Event, snap any) (any, bool) {
			if ev.Type != "builtinTasks" || string(ev.Payload) == last {
				return snap, false
			}
			var tasks []client.BuiltinTask
			if err := json.Unmarshal(ev.Payload, &tasks); err != nil {
				return snap, false
			}
			last = string(ev.Payload)
			return filter.apply(tasks), true
		},
		Render: func(snap any, th theme.Theme, w, h int) string {
			tasks, _ := snap.([]client.BuiltinTask)
			return liveView(tasks, th, w, h)
		},
	}
}

// liveView 标题概况行 + 直播任务表；按活跃优先级排序（录制中/异常置顶，已暂停沉底）。
func liveView(tasks []client.BuiltinTask, th theme.Theme, width, _ int) string {
	if len(tasks) == 0 {
		return th.Paint(th.Muted(), th.Icons().Idle+" 没有符合条件的直播任务")
	}
	ordered := sortTasksForDisplay(tasks)
	mark := "◆"
	if th.ASCII {
		mark = "*"
	}
	head := th.PaintBold(th.Primary(), mark+" 直播任务") + muted(th, "   ") + taskSummary(ordered, th)
	return head + "\n\n" + taskTable(ordered, th, env.Out.Wide()).Render(th, width)
}

// sortTasksForDisplay 按用户最关心的顺序稳定排列直播任务：
// 录制中 → 异常 → 过渡态（重连/花屏重录）→ 监控中/待播 → 策略跳过 → 已暂停。
func sortTasksForDisplay(tasks []client.BuiltinTask) []client.BuiltinTask {
	out := append([]client.BuiltinTask(nil), tasks...)
	prio := func(status string) int {
		switch theme.ClassOf(status) {
		case theme.ClassLive:
			return 0
		case theme.ClassError:
			return 1
		case theme.ClassTransient:
			return 2
		case theme.ClassIdle:
			return 3
		case theme.ClassSkipped:
			return 4
		case theme.ClassPaused:
			return 5
		}
		return 6
	}
	sort.SliceStable(out, func(i, j int) bool {
		return prio(out[i].Status) < prio(out[j].Status)
	})
	return out
}

// taskTable 直播任务表。
//
// 核心列（平台、主播、状态、时长、体积）始终保留；房间号、码率、开关、标题是次要列，
// 终端变窄时先收窄、再从右往左丢弃（见 theme.Table）。-o wide 下全部保留并放宽截断。
func taskTable(tasks []client.BuiltinTask, th theme.Theme, wide bool) theme.Table {
	nameMax, titleMax := 20, 24
	if wide {
		nameMax, titleMax = 40, 60
	}
	tb := theme.Table{Columns: []theme.Column{
		{Title: "平台"},
		{Title: "主播", Max: nameMax},
		{Title: "房间号", Optional: true, Max: 22},
		{Title: "状态"},
		{Title: "码率", Optional: true, Right: true, Max: 12},
		{Title: "时长"},
		{Title: "体积", Right: true},
		{Title: "开关", Optional: true, Max: 14},
		{Title: "标题 / 错误", Optional: true, Max: titleMax},
	}}
	if wide {
		for i := range tb.Columns {
			tb.Columns[i].Optional = false
		}
	}
	for _, t := range tasks {
		tb.Rows = append(tb.Rows, taskRow(t, th))
	}
	return tb
}

// taskRow 单个任务的一行。
func taskRow(t client.BuiltinTask, th theme.Theme) []string {
	name := strings.TrimSpace(theme.StripEmoji(t.AnchorName))
	if name == "" {
		name = t.RoomID
	}
	if theme.ClassOf(t.Status) == theme.ClassLive {
		name = th.PaintBold(th.Primary(), name)
	}

	// 最后一列：异常与过渡态优先显示最近一次错误，其余显示直播标题。
	note := strings.TrimSpace(theme.StripEmoji(t.LiveTitle))
	switch theme.ClassOf(t.Status) {
	case theme.ClassError:
		note = th.PaintBold(th.Danger(), strings.TrimSpace(theme.StripEmoji(t.LastError)))
	case theme.ClassTransient:
		note = th.Paint(th.Warning(), strings.TrimSpace(theme.StripEmoji(t.LastError)))
	}
	if t.FlawCount > 0 {
		note = strings.TrimSpace(note + " " + th.Paint(th.Warning(), fmt.Sprintf("花屏#%d", t.FlawCount)))
	}

	return []string{
		th.PaintBold(th.PlatformColor(t.Platform), platformLabel(t.Platform)),
		name,
		t.RoomID,
		th.StatusBadge(t.Status),
		dashIfEmpty(t.Bitrate),
		dashIfEmpty(t.Duration),
		dashIfEmpty(t.FileSize),
		switchMarks(t, th),
		dashIfEmpty(note),
	}
}

// switchMarks 单主播开关标记，只显示显式设置过的项，默认任务这里是「-」：
//
//	录 / 截      布尔开关，开着才显示（亮色）
//	水 高 只高 弹  三态：亮色 = 强制开，暗色 = 强制关，不显示 = 跟随全局
//
// 依次是 录（录制） 截（截屏） 水（水印） 高（高光） 只高（只传高光） 弹（弹幕）。
func switchMarks(t client.BuiltinTask, th theme.Theme) string {
	var marks []string
	on := func(label string) string { return th.PaintBold(th.Primary(), label) }
	if t.Record {
		marks = append(marks, on("录"))
	}
	if t.Screenshot {
		marks = append(marks, on("截"))
	}
	for _, m := range []struct {
		label string
		state int // 三态：0 跟随全局，1 开，2 关
	}{{"水", t.Watermark}, {"高", t.Highlight}, {"只高", t.HighlightOnly}, {"弹", t.Danmaku}} {
		switch m.state {
		case 1:
			marks = append(marks, on(m.label))
		case 2:
			marks = append(marks, th.Paint(th.Muted(), m.label))
		}
	}
	if len(marks) == 0 {
		return "-"
	}
	return strings.Join(marks, " ")
}

// taskSummary 概况行：总数与各状态大类的数量，只列非零的。
func taskSummary(tasks []client.BuiltinTask, th theme.Theme) string {
	counts := map[theme.StatusClass]int{}
	for _, t := range tasks {
		counts[theme.ClassOf(t.Status)]++
	}
	parts := []string{muted(th, fmt.Sprintf("共 %d 个主播", len(tasks)))}
	for _, cls := range []theme.StatusClass{
		theme.ClassLive, theme.ClassIdle, theme.ClassTransient,
		theme.ClassPaused, theme.ClassSkipped, theme.ClassError,
	} {
		if counts[cls] == 0 {
			continue
		}
		st := th.ClassStyle(cls)
		parts = append(parts, th.PaintBold(st.Color, fmt.Sprintf("%s %s %d", st.Icon, cls, counts[cls])))
	}
	if n := counts[theme.ClassUnknown]; n > 0 {
		parts = append(parts, muted(th, fmt.Sprintf("其他 %d", n)))
	}
	return strings.Join(parts, muted(th, " · "))
}

func dashIfEmpty(s string) string {
	if strings.TrimSpace(s) == "" {
		return "-"
	}
	return s
}

// —— 添加 ——

func newLiveAddCmd() *cobra.Command {
	var (
		name     string
		file     string
		platform string
	)
	cmd := &cobra.Command{
		Use:   "add <直播间地址>... | -f <文件>",
		Short: "添加直播间（添加后立即开始监控开播）",
		Long: "添加直播间，服务端自动识别平台并解析抖音 / B 站短链。添加成功的主播立即开始监控。\n" +
			"  ucli live add https://live.douyin.com/728394812 --name 旺仔\n" +
			"  ucli live add -f urls.txt        # 每行一个地址，可带「,主播:名称」后缀\n" +
			"地址全部已在列表里时服务端会拒绝；只有一部分重复时只添加新的。认不出平台的地址会被跳过，可用 -P 指定。",
		Args:              cobra.ArbitraryArgs,
		ValidArgsFunction: cobra.NoFileCompletions,
		RunE: func(cmd *cobra.Command, args []string) error {
			lines, err := readAddLines(args, file)
			if err != nil {
				return err
			}
			// 交互终端下不传参数时直接行内引导输入地址与别名，不用死记格式。
			if len(lines) == 0 && env.Interactive {
				u, rerr := env.ReadLine("直播间地址 (http/https)", "")
				if rerr != nil {
					return rerr
				}
				u = strings.TrimSpace(u)
				if u == "" {
					return errAborted
				}
				if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
					return fmt.Errorf("无效的直播间地址 %q：需要以 http:// 或 https:// 开头", u)
				}
				if name == "" && !strings.Contains(u, ",主播:") {
					alias, _ := env.ReadLine("主播别名（直接回车自动识别）", "")
					name = strings.TrimSpace(alias)
				}
				lines = []string{u}
			}
			if len(lines) == 0 {
				return errors.New("没有可添加的直播间地址")
			}
			if name != "" {
				if len(lines) != 1 {
					return errors.New("--name 只能在添加一个直播间地址时使用")
				}
				if strings.Contains(lines[0], ",主播:") {
					return errors.New("该地址已经带了「,主播:名称」后缀，不能再指定 --name")
				}
				lines[0] += ",主播:" + name
			}
			plat := ""
			if platform != "" {
				var ok bool
				if plat, ok = canonicalPlatform(platform); !ok {
					return fmt.Errorf("无法识别平台 %q（可用: douyin / bilibili / kuaishou / twitch / soop）", platform)
				}
			}

			c, err := env.Client()
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			before, err := c.BuiltinTasks(ctx)
			if err != nil {
				return err
			}
			if err := c.BuiltinAdd(ctx, plat, lines); err != nil {
				return err
			}
			// 服务端对认不出平台或已在列表里的地址是静默跳过的，回执里看不出来。
			// 用任务数的前后差核实到底新增了几个，不能凭提交了几行就说「已添加」。
			after, err := c.BuiltinTasks(ctx)
			if err != nil {
				return err
			}
			added := max(len(after)-len(before), 0)
			switch n := len(lines); {
			case added == n:
				env.Out.Done(fmt.Sprintf("已添加 %d 个直播间，服务端已开始监控开播", added),
					map[string]any{"added": added, "submitted": n})
			case added > 0:
				env.Out.Done(fmt.Sprintf("已添加 %d 个直播间（共提交 %d 个地址，其余已在列表里或认不出平台）", added, n),
					map[string]any{"added": added, "submitted": n})
			default:
				env.Out.Warn(fmt.Sprintf("没有新增任务：%d 个地址都已在列表里，或服务端认不出平台（可用 -P 指定）", n))
				env.Out.JSONLine(map[string]any{"ok": true, "added": 0, "submitted": n})
			}
			env.Out.Info("查看任务：ucli live ls")
			return nil
		},
	}
	cmd.Flags().StringVarP(&file, "file", "f", "", "从文件批量导入：每行一个直播间地址，可带「,主播:名称」后缀")
	cmd.Flags().StringVar(&name, "name", "", "主播别名（只添加一个地址时可用）")
	cmd.Flags().StringVarP(&platform, "platform", "P", "", "平台兜底：地址里认不出平台时使用")
	return cmd
}

// readAddLines 汇出待添加的行：命令行参数与 -f 文件里的地址。
// 命令行参数必须是 http(s) 地址；文件行原样交给服务端（允许带「,主播:名称」后缀）。
func readAddLines(args []string, file string) ([]string, error) {
	var lines []string
	for _, a := range args {
		a = strings.Trim(strings.TrimSpace(a), `"'`)
		if a == "" {
			continue
		}
		if !strings.HasPrefix(a, "http://") && !strings.HasPrefix(a, "https://") {
			return nil, fmt.Errorf("无效的直播间地址 %q：需要以 http:// 或 https:// 开头", a)
		}
		lines = append(lines, a)
	}
	if file == "" {
		return lines, nil
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		return nil, fmt.Errorf("读取文件失败: %w", err)
	}
	for _, line := range strings.Split(strings.TrimPrefix(string(raw), "\ufeff"), "\n") {
		// 与服务端一致：空行与 // 开头的注释行跳过。
		if line = strings.TrimSpace(line); line == "" || strings.HasPrefix(line, "//") {
			continue
		}
		lines = append(lines, line)
	}
	return lines, nil
}

// —— 单主播动作 ——

// liveAction 单主播动作的定义。
type liveAction struct {
	// use 子命令名；alias 为空表示没有别名。
	use, alias string
	short      string
	// action 服务端 builtin_recorder/control 的 action。
	action string
	// done 成功提示，如「已暂停」。
	done string
	// confirm 非 nil 时返回二次确认的问句；-y 跳过。
	confirm func(t client.BuiltinTask) string
	// skip 非 nil 时判断任务当前是否无需执行，返回原因；空串表示照常执行。
	skip func(t client.BuiltinTask) string
}

// liveActions 全部单主播动作，顺序即 ucli live --help 里的展示顺序。
var liveActions = []liveAction{
	{use: "pause", short: "暂停某个主播的监控（不再检测开播）", action: "pause", done: "已暂停",
		skip: func(t client.BuiltinTask) string {
			if t.IsPaused || t.Status == "已暂停" {
				return "已是暂停状态"
			}
			return ""
		}},
	{use: "resume", short: "恢复某个主播的监控", action: "resume", done: "已恢复监控",
		skip: func(t client.BuiltinTask) string {
			if !t.IsPaused && t.Status != "已暂停" {
				return "未处于暂停状态"
			}
			return ""
		}},
	{use: "probe", short: "立即探测是否开播", action: "probe_now", done: "已触发立即探测"},
	{use: "cut", short: "录制中手动无缝切段", action: "cut_now", done: "已手动切段"},
	{use: "rm", alias: "remove", short: "删除直播任务（默认二次确认）", action: "delete", done: "已删除",
		confirm: func(t client.BuiltinTask) string {
			msg := fmt.Sprintf("确认删除直播任务 %s？", targetLabel(t))
			if theme.ClassOf(t.Status) == theme.ClassLive {
				msg += "该主播正在录制，删除会立即停止本次录制；"
			}
			return msg + "删除后不再监控该直播间（已录制的文件不受影响），需要时得重新添加。"
		}},
}

// actionResult 一个目标的执行结果，也是 --json 输出里的一项。
type actionResult struct {
	Target string `json:"target"`
	OK     bool   `json:"ok"`
	// Reason 跳过或失败的原因；成功时为空。
	Reason string `json:"reason,omitempty"`
}

func newLiveActionCmd(a liveAction) *cobra.Command {
	cmd := &cobra.Command{
		Use:   a.use + " [target]...",
		Short: a.short + "（不传参交互选择）",
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 && isInteractiveTTY() {
				return nil
			}
			return minArgs(1, "<target>…")(cmd, args)
		},
		ValidArgsFunction: completeTargets,
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := env.Client()
			if err != nil {
				return err
			}
			if len(args) == 0 {
				t, err := env.PickTarget(cmd.Context(), c, "选择要「"+a.use+"」的主播")
				if err != nil {
					return err
				}
				args = []string{t.Key()}
			}
			return runLiveAction(cmd.Context(), c, a, args)
		},
	}
	if a.alias != "" {
		cmd.Aliases = []string{a.alias}
	}
	return cmd
}

// runLiveAction 对每个目标解析、确认并下发动作。单个目标失败不影响其余目标，
// 全部执行完后只要有失败就返回错误（退出码 1）。
func runLiveAction(ctx context.Context, c *client.Client, a liveAction, targets []string) error {
	human := !env.Out.JSON()
	results := make([]actionResult, 0, len(targets))
	failed := 0
	for _, target := range targets {
		task, err := env.ResolveTarget(ctx, c, target)
		if err != nil {
			if IsAborted(err) {
				// 用户在选择列表里取消了，后续目标也不再执行。
				return err
			}
			results = append(results, actionResult{Target: target, Reason: err.Error()})
			env.Out.Fail(target + "：" + err.Error())
			failed++
			continue
		}
		label := targetLabel(task)
		if a.skip != nil {
			if reason := a.skip(task); reason != "" {
				results = append(results, actionResult{Target: task.Key(), Reason: reason})
				if human {
					env.Out.Info(label + "：" + reason + "，已跳过")
				}
				continue
			}
		}
		if a.confirm != nil {
			ok, err := env.Confirm(a.confirm(task))
			if err != nil {
				return err
			}
			if !ok {
				results = append(results, actionResult{Target: task.Key(), Reason: "用户取消"})
				if human {
					env.Out.Info(label + "：已取消")
				}
				continue
			}
		}
		err = c.BuiltinControl(ctx, client.BuiltinControl{Action: a.action, Platform: task.Platform, RoomID: task.RoomID})
		if err != nil {
			results = append(results, actionResult{Target: task.Key(), Reason: err.Error()})
			env.Out.Fail(label + "：" + err.Error())
			failed++
			continue
		}
		results = append(results, actionResult{Target: task.Key(), OK: true})
		if human {
			env.Out.OK(a.done + " " + label)
		}
	}

	res := map[string]any{"ok": failed == 0, "action": a.action, "results": results}
	if err := env.Out.JSONLine(res); err != nil {
		return err
	}
	if failed > 0 {
		return fmt.Errorf("%d 个目标执行「%s」失败", failed, a.use)
	}
	return nil
}

// —— 全局动作 ——

func newLivePauseAllCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "pause-all",
		Short: "暂停全部主播的监控（默认二次确认）",
		Args:  noArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := env.MustConfirm("确认暂停全部主播的监控？正在录制的主播会被立即停止录制，暂停期间不会检测开播。"); err != nil {
				return err
			}
			return liveAll(cmd.Context(), "pause_all", "已暂停全部主播的监控")
		},
	}
}

func newLiveResumeAllCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "resume-all",
		Short: "恢复全部主播的监控",
		Args:  noArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return liveAll(cmd.Context(), "resume_all", "已恢复全部主播的监控")
		},
	}
}

func liveAll(ctx context.Context, action, done string) error {
	c, err := env.Client()
	if err != nil {
		return err
	}
	if err := c.BuiltinControlAll(ctx, action); err != nil {
		return err
	}
	env.Out.Done(done, map[string]any{"action": action})
	return nil
}

// canonicalPlatform 把用户输入的平台名归一成服务端使用的规范名；空串或认不出时返回 false。
func canonicalPlatform(s string) (string, bool) {
	if strings.TrimSpace(s) == "" {
		return "", false
	}
	for _, p := range []string{"Douyin", "Bilibili", "Kuaishou", "Twitch", "Soop"} {
		if matchPlatform(p, s) {
			return p, true
		}
	}
	return "", false
}
