package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"image/color"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/spf13/cobra"

	"upload/internal/cli/client"
	"upload/internal/cli/theme"
)

// statusData 总览所需的全部数据。辅助部分（队列、趋势）拉取失败时保持零值，
// 视图里显示为 -，不让总览因为一个附属接口而整条失败。
type statusData struct {
	Status *client.SystemStatus `json:"status"`
	Queue  *client.QueueStatus  `json:"queue,omitempty"`
	Trend  *client.StatsTrend   `json:"trend,omitempty"`
	// Speed 当前总上传速度（字节/秒）。
	Speed int64     `json:"upload_speed"`
	At    time.Time `json:"at"`
}

// statusWideWidth 趋势与排行并排所需的最小终端宽度，再窄就上下堆叠。
const statusWideWidth = 96

func newStatusCmd() *cobra.Command {
	var watch bool
	cmd := &cobra.Command{
		Use:     "status",
		Aliases: []string{"st"},
		Short:   "工作台总览：运行状态、上传队列、监控目录、近 7 日趋势",
		Args:    noArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := env.Client()
			if err != nil {
				return err
			}
			if watch {
				return runWatch(cmd.Context(), c, statusWatchSpec(c))
			}
			data, err := fetchStatus(cmd.Context(), c, false)
			if err != nil {
				return err
			}
			return env.Out.Emit(data, func(th theme.Theme, w int) string {
				return statusView(data, th, w, 0)
			})
		},
	}
	cmd.Flags().BoolVarP(&watch, "watch", "w", false, "实时刷新（WS 推送驱动，q / Ctrl+C 退出）")
	return cmd
}

// fetchStatus 并发拉取总览数据。quick 为 true 时跳过近 7 日趋势：
// 实时视图里它会由 WS 推送补上，首屏不必等它（旧版服务端回退 WS 取首帧要等好几秒）。
func fetchStatus(ctx context.Context, c *client.Client, quick bool) (*statusData, error) {
	var (
		d  statusData
		wg sync.WaitGroup
	)
	wg.Add(2)
	go func() {
		defer wg.Done()
		d.Queue, _ = c.Queue(ctx)
	}()
	go func() {
		defer wg.Done()
		tasks, _ := c.LiveTasks(ctx)
		for _, t := range tasks {
			if t.Status == "uploading" {
				d.Speed += t.Speed
			}
		}
	}()
	if !quick {
		wg.Add(1)
		go func() {
			defer wg.Done()
			d.Trend, _ = c.StatsTrend(ctx)
		}()
	}
	var err error
	d.Status, err = c.Status(ctx)
	wg.Wait()
	if err != nil {
		return nil, err
	}
	d.At = time.Now()
	return &d, nil
}

// statusWatchSpec 总览的实时视图：状态、队列、趋势、速度各由一条推送更新。
func statusWatchSpec(c *client.Client) watchSpec {
	return watchSpec{
		Title: "总览",
		Fetch: func(ctx context.Context) (any, error) { return fetchStatus(ctx, c, true) },
		Apply: func(ev client.Event, snap any) (any, bool) {
			d, ok := snap.(*statusData)
			if !ok {
				return snap, false
			}
			next := *d
			var err error
			switch ev.Type {
			case "systemStatus":
				err = json.Unmarshal(ev.Payload, &next.Status)
			case "queueStatus":
				err = json.Unmarshal(ev.Payload, &next.Queue)
			case "statsTrend":
				err = json.Unmarshal(ev.Payload, &next.Trend)
			case "trafficMetrics":
				var m struct {
					Speed int64 `json:"speed"`
				}
				if err = json.Unmarshal(ev.Payload, &m); err == nil {
					next.Speed = m.Speed
				}
			default:
				return snap, false
			}
			if err != nil {
				return snap, false
			}
			next.At = time.Now()
			return &next, true
		},
		Render: statusView,
	}
}

// statusView 总览视图：精致无框 CLI 排版（高对比、好读、好复制、零杂乱框线）。
func statusView(snap any, th theme.Theme, width, _ int) string {
	d, ok := snap.(*statusData)
	if !ok || d.Status == nil {
		return ""
	}
	st := d.Status
	mark := "◆"
	if th.ASCII {
		mark = "*"
	}
	header := th.PaintBold(th.Primary(), mark+" 工作台总览") + muted(th, "   ") + statusRunLine(d, th)
	summary := "  " + statusResourceLine(d, th) + "\n  " + remoteAuthLine(st.TokenValid, th)

	sections := []string{header + "\n" + summary}
	if d.Queue != nil {
		sections = append(sections, queueLine(d.Queue, th))
	}
	sections = append(sections,
		titledBlock(th, "监控目录", dirsTable(st.Dirs, th).Render(th, width), "暂无监控目录"),
	)
	trend, rank := trendBlock(d.Trend, th), rankBlock(d.Trend, th)
	switch {
	case trend == "" && rank == "":
		// 一点数据都没有就整个小节不显示。
	case width >= statusWideWidth && trend != "" && rank != "":
		sections = append(sections, theme.SideBySide(4, trend, rank))
	default:
		sections = append(sections, strings.Join(nonEmpty(trend, rank), "\n\n"))
	}
	return strings.Join(sections, "\n\n")
}

// titledBlock 小节：标题 + 正文；正文为空时换成空态说明，不留一个孤零零的标题。
func titledBlock(th theme.Theme, title, body, empty string) string {
	if body == "" {
		body = muted(th, empty)
	}
	return th.PaintBold(th.Primary(), title) + "\n" + body
}

// statusRunLine 第一行：运行状态、已运行时长、并发数、下次扫描。
func statusRunLine(d *statusData, th theme.Theme) string {
	st := d.Status
	ic := th.Icons()
	dot := muted(th, " · ")
	state := th.PaintBold(th.Warning(), ic.Pause+" 已暂停")
	if st.Running {
		state = th.PaintBold(th.Success(), ic.Rec+" 运行中")
	}
	scan := "未排期"
	switch {
	case !st.Running:
		scan = "已暂停"
	default:
		scan = FormatScanCountdown(st.NextScanTime, d.At)
	}
	return state +
		dot + muted(th, "已运行 ") + th.PaintBold(th.Primary(), FormatDurationSec(st.Uptime)) +
		dot + muted(th, "并发 ") + strconv.Itoa(st.Workers) +
		dot + muted(th, "下次扫描 ") + th.PaintBold(th.Primary(), scan)
}

// statusResourceLine 第二行：限速、当前上传速度、磁盘剩余、FFmpeg 内存。
// 磁盘偏低时换成警示色——这是最容易拖垮录制的资源。
func statusResourceLine(d *statusData, th theme.Theme) string {
	st := d.Status
	dot := muted(th, " · ")
	rate := FormatMBPerSec(st.Rate)
	if st.DayRate > 0 || st.NightRate > 0 {
		rate += muted(th, "（白天 ") + FormatMBPerSec(st.DayRate) + muted(th, " / 夜间 ") + FormatMBPerSec(st.NightRate) + muted(th, "）")
	}
	disk := FormatBytes(st.DiskFree)
	switch {
	case st.DiskFree < 5<<30:
		disk = th.PaintBold(th.Danger(), disk)
	case st.DiskFree < 20<<30:
		disk = th.PaintBold(th.Warning(), disk)
	}
	return muted(th, "限速 ") + th.PaintBold(th.Primary(), rate) +
		dot + muted(th, "当前上传 ") + FormatSpeed(d.Speed) +
		dot + muted(th, "磁盘剩余 ") + disk +
		dot + muted(th, "FFmpeg 内存 ") + FormatBytes(st.FFmpegMem)
}

// remoteAuthLine OpenList 远端授权状态。
func remoteAuthLine(valid bool, th theme.Theme) string {
	ic := th.Icons()
	state := th.PaintBold(th.Danger(), ic.Error+" 未授权")
	if valid {
		state = th.PaintBold(th.Success(), ic.OK+" 已授权")
	}
	return muted(th, "OpenList ") + state
}

// muted 次文本色：时间戳、标签、分隔符。
func muted(th theme.Theme, s string) string { return th.Paint(th.Muted(), s) }

// queueLine 上传队列五维计数。数量只有确实非零才着色，避免满屏彩色数字。
func queueLine(q *client.QueueStatus, th theme.Theme) string {
	count := func(label string, n int64, c color.Color) string {
		v := strconv.FormatInt(n, 10)
		if n == 0 {
			v = th.Paint(th.Muted(), v)
		} else {
			v = th.PaintBold(c, v)
		}
		return th.Paint(th.Muted(), label+" ") + v
	}
	mark := "◆"
	if th.ASCII {
		mark = "*"
	}
	return th.PaintBold(th.Primary(), mark+" 上传队列") + "   " + strings.Join([]string{
		count("等待", q.Waiting, th.Primary()),
		count("上传中", q.Uploading, th.Primary()),
		count("重试中", q.Retrying, th.Warning()),
		count("成功", q.Success, th.Success()),
		count("失败", q.Failed, th.Danger()),
	}, th.Paint(th.Muted(), "  ·  "))
}

// dirsTable 监控目录表。路径保留尾部中文目录名，避免多个目录被截成相同前缀。
func dirsTable(dirs []client.DirStatus, th theme.Theme) theme.Table {
	tb := theme.Table{Columns: []theme.Column{
		{Title: "目录路径", Max: 38},
		{Title: "进度", Optional: true},
		{Title: "已传 / 总量", Right: true},
		{Title: "待传文件", Right: true, Min: 6},
		{Title: "上次扫描", Optional: true},
	}}
	for _, dir := range dirs {
		progress, sizes, pending, scanned := "-", "-", "-", "-"
		if dir.TotalSize > 0 || dir.TotalFiles > 0 {
			ratio := dirProgress(dir)
			progress = th.Bar(ratio, 12, th.Success()) + th.Paint(th.Muted(), " "+FormatPct(ratio))
			sizes = fmt.Sprintf("%s / %s", FormatBytes(dir.UploadedSize), FormatBytes(dir.TotalSize))
			pending = strconv.Itoa(dir.PendingFiles)
			scanned = FormatAgo(dir.LastScanTime)
		}
		if dir.TotalFiles > 0 && dir.PendingFiles > 0 {
			pending = th.PaintBold(th.Warning(), pending)
		}
		tb.Rows = append(tb.Rows, []string{th.FitTail(dir.Path, 38), progress, sizes, pending, scanned})
	}
	return tb
}

// dirProgress 目录的上传完成比例：有总量按体积算，否则按文件数算。
func dirProgress(dir client.DirStatus) float64 {
	switch {
	case dir.TotalSize > 0:
		return theme.Clamp(float64(dir.UploadedSize) / float64(dir.TotalSize))
	case dir.TotalFiles > 0:
		return theme.Clamp(float64(dir.UploadedFiles) / float64(dir.TotalFiles))
	}
	return 0
}

// trendBlock 近 7 日上传量柱条。没有数据时返回空串，调用方据此省略整个小节；
// 有数据点但全是 0 时不画 7 行空柱，只给一行结论。
func trendBlock(tr *client.StatsTrend, th theme.Theme) string {
	if tr == nil || len(tr.Trend) == 0 {
		return ""
	}
	title := th.PaintBold(th.Primary(), "近 7 日上传")
	top := maxTrend(tr.Trend)
	if top == 0 {
		return title + "  " + muted(th, "近 7 日暂无上传")
	}
	var b strings.Builder
	b.WriteString(title + "\n")
	// 服务端固定给 7 个点，缺失的日子补 0；这里按实际返回的点数画，不写死 7。
	for _, p := range tr.Trend {
		b.WriteString(th.Paint(th.Muted(), p.Date) + "  " + th.Bar(p.Size/top, 12, th.Accent()))
		b.WriteString("  " + th.PaintBold(th.Accent(), fmt.Sprintf("%.1f GB", p.Size)))
		if p.Count > 0 {
			b.WriteString(th.Paint(th.Muted(), fmt.Sprintf("  %d 个", p.Count)))
		}
		b.WriteString("\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

// maxTrend 趋势里的最大值，作为柱条的归一化基准。
func maxTrend(points []client.TrendPoint) float64 {
	max := 0.0
	for _, p := range points {
		max = math.Max(max, p.Size)
	}
	return max
}

// rankBlock 主播上传排行。没有数据时返回空串。
func rankBlock(tr *client.StatsTrend, th theme.Theme) string {
	if tr == nil || len(tr.Rank) == 0 {
		return ""
	}
	clean := func(s string) string {
		s = strings.TrimSpace(theme.StripEmoji(s))
		if s == "" {
			return "-"
		}
		return s
	}
	nameW, top := 0, 0.0
	for _, r := range tr.Rank {
		nameW = max(nameW, theme.Width(th.Fit(clean(r.Name), rankNameMax)))
		top = math.Max(top, r.Size)
	}
	var b strings.Builder
	b.WriteString(th.PaintBold(th.Primary(), fmt.Sprintf("主播 Top%d", len(tr.Rank))) + "\n")
	for i, r := range tr.Rank {
		name := theme.Pad(th.Fit(clean(r.Name), rankNameMax), nameW)
		b.WriteString(th.Paint(th.Muted(), fmt.Sprintf("%d. ", i+1)) + name + "  " +
			th.Bar(r.Size/top, 12, th.Primary()) + "  " + th.PaintBold(th.Primary(), fmt.Sprintf("%.1f GB", r.Size)) + "\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

// rankNameMax 排行里主播名的最大显示宽度。
const rankNameMax = 16

// nonEmpty 去掉空串。
func nonEmpty(items ...string) []string {
	var out []string
	for _, s := range items {
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

func newDirsCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "dirs",
		Short: "监控目录扫描状态明细",
		Args:  noArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := env.Client()
			if err != nil {
				return err
			}
			dirs, err := c.Dirs(cmd.Context())
			if err != nil {
				return err
			}
			if err := env.Out.JSONLine(dirs); err != nil {
				return err
			}
			env.Out.Table(dirsTable(dirs, env.Out.Theme()), "没有监控目录")

			var total, pending, size int64
			for _, d := range dirs {
				total += int64(d.TotalFiles)
				pending += int64(d.PendingFiles)
				size += d.TotalSize
			}
			if total > 0 {
				env.Out.Info(fmt.Sprintf("共 %d 个目录 · %d 个文件 · 待传 %d · 总量 %s",
					len(dirs), total, pending, FormatBytes(size)))
			}
			return nil
		},
	}
}

// ctlAction 系统控制指令：名称与成功后的说明。
type ctlAction struct {
	name string
	done string
}

// ctlActions 全部系统控制指令，顺序即帮助与补全里的展示顺序。
var ctlActions = []ctlAction{
	{name: "start", done: "已启动：恢复目录扫描与上传"},
	{name: "pause", done: "已暂停目录扫描与上传（录制不受影响）"},
	{name: "stop", done: "已停止目录扫描与上传（录制不受影响）"},
	{name: "rescan", done: "已触发深度重新扫描"},
	{name: "relogin", done: "OpenList 远端授权已刷新"},
}

func newControlCmd() *cobra.Command {
	names := make([]string, len(ctlActions))
	done := make(map[string]string, len(ctlActions))
	described := make([][2]string, len(ctlActions))
	for i, a := range ctlActions {
		names[i], done[a.name], described[i] = a.name, a.done, [2]string{a.name, a.done}
	}
	cmd := &cobra.Command{
		Use:   "ctl [" + strings.Join(names, "|") + "]",
		Short: "系统控制：启停扫描上传、重新扫描、刷新远端授权（不传参交互选择）",
		Long: "系统控制只影响「目录扫描与上传」，内置引擎的直播录制不受影响。\n" +
			"  start    恢复扫描与上传，并立即触发一次扫描\n" +
			"  pause    暂停扫描与上传\n" +
			"  stop     停止扫描与上传（与 pause 是同一个开关，只是推送的通知文案不同）\n" +
			"  rescan   立即深度重新扫描监控目录\n" +
			"  relogin  重新登录 OpenList，刷新远端授权",
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 && isInteractiveTTY() {
				return nil
			}
			return oneOf(names)(cmd, args)
		},
		// 补全候选带上说明，选的时候能看出每个指令做什么。
		ValidArgsFunction: func(cmd *cobra.Command, args []string, _ string) ([]string, cobra.ShellCompDirective) {
			if len(args) > 0 {
				return nil, cobra.ShellCompDirectiveNoFileComp
			}
			return completions(described...)
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			var action string
			if len(args) == 1 {
				action = args[0]
			} else {
				items := make([]string, len(ctlActions))
				for i, a := range ctlActions {
					items[i] = fmt.Sprintf("%-8s %s", a.name, a.done)
				}
				idx, err := env.Select("选择系统控制指令", items)
				if err != nil {
					return err
				}
				action = ctlActions[idx].name
			}
			c, err := env.Client()
			if err != nil {
				return err
			}
			if err := c.Control(cmd.Context(), action); err != nil {
				return err
			}
			env.Out.Done(done[action], map[string]any{"action": action})
			return nil
		},
	}
	return cmd
}
