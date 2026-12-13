package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"upload/internal/cli/client"
	"upload/internal/cli/theme"
)

func newPoseCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "pose",
		Short: "姿态训练：不带子命令直接看训练总览，也可看实时入池与热力轴",
		Long: "查看姿态语义门训练管线进度、8s 窗特征热力时间轴，并应用重定标最优三阈值（不带子命令等价 pose summary）。\n" +
			"  ucli pose                          # 训练进度、门参数与重定标结果\n" +
			"  ucli pose live -w                  # 实时入池过程与队列（等价 pose watch）\n" +
			"  ucli pose clips -q 旺仔 -n 20      # 片池分页检索\n" +
			"  ucli pose clip <clip名>            # 8s 窗彩色热力时间轴与指标表\n" +
			"  ucli pose apply-best               # 展示 Diff 并一键应用最优三阈值\n" +
			"  ucli pose auto-apply on|off        # 开关自动应用",
		Args: noArgs,
		RunE: func(cmd *cobra.Command, args []string) error { return runPoseSummary(cmd.Context()) },
	}
	cmd.AddCommand(
		newPoseSummaryCmd(),
		newPoseLiveCmd(),
		newPoseWatchCmd(),
		newPoseClipsCmd(),
		newPoseClipCmd(),
		newPoseApplyBestCmd(),
		newPoseAutoApplyCmd(),
		newPoseThumbCmd(),
	)
	return cmd
}

func newPoseSummaryCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "summary",
		Short: "查看姿态训练总览、当前门参数与重定标最优结果",
		Args:  noArgs,
		RunE:  func(cmd *cobra.Command, args []string) error { return runPoseSummary(cmd.Context()) },
	}
}

func runPoseSummary(ctx context.Context) error {
	c, err := env.Client()
	if err != nil {
		return err
	}
	s, err := c.PoseSummary(ctx)
	if err != nil {
		return err
	}
	if err := env.Out.JSONLine(s); err != nil {
		return err
	}
	env.Out.Println(poseSummaryView(s, env.Out.Theme(), env.Out.Width()))
	return nil
}

func newPoseLiveCmd() *cobra.Command {
	var watch bool
	cmd := &cobra.Command{
		Use:   "live",
		Short: "查看姿态训练实时入池过程与待处理队列",
		Args:  noArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := env.Client()
			if err != nil {
				return err
			}
			if watch {
				return runWatch(cmd.Context(), c, poseWatchSpec(c))
			}
			l, err := c.PoseLive(cmd.Context())
			if err != nil {
				return err
			}
			if err := env.Out.JSONLine(l); err != nil {
				return err
			}
			env.Out.Println(poseLiveView(l, env.Out.Theme(), env.Out.Width(), 0))
			return nil
		},
	}
	cmd.Flags().BoolVarP(&watch, "watch", "w", false, "实时轮询刷新（q / Ctrl+C 退出）")
	return cmd
}

func newPoseWatchCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "watch",
		Short: "实时刷新姿态训练入池过程（等价于 ucli pose live -w）",
		Args:  noArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := env.Client()
			if err != nil {
				return err
			}
			return runWatch(cmd.Context(), c, poseWatchSpec(c))
		},
	}
}

func newPoseClipsCmd() *cobra.Command {
	var (
		query         string
		offset, limit int
	)
	cmd := &cobra.Command{
		Use:   "clips",
		Short: "分页检索姿态训练片池（新入池在前）",
		Args:  noArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if offset < 0 {
				return errors.New("--offset 不能为负数")
			}
			if limit < 1 || limit > 100 {
				return errors.New("--limit 需要落在 1 ~ 100 之间")
			}
			c, err := env.Client()
			if err != nil {
				return err
			}
			p, err := c.PoseClips(cmd.Context(), offset, limit, strings.TrimSpace(query))
			if err != nil {
				return err
			}
			if p.Items == nil {
				p.Items = []client.PoseClip{}
			}
			if err := env.Out.JSONLine(p); err != nil {
				return err
			}
			if len(p.Items) == 0 {
				env.Out.Info("片池里没有匹配的切片")
				return nil
			}
			env.Out.Table(poseClipsTable(p.Items, env.Out.Theme()), "")
			end := p.Offset + len(p.Items)
			foot := fmt.Sprintf("共 %d 片 · 当前 %d-%d", p.Total, p.Offset+1, end)
			if end < p.Total {
				foot += fmt.Sprintf(" · 下一页：--offset %d", end)
			}
			env.Out.Info(foot)
			return nil
		},
	}
	cmd.Flags().StringVarP(&query, "query", "q", "", "按片名子串搜索（不区分大小写）")
	cmd.Flags().IntVar(&offset, "offset", 0, "起始偏移（从 0 开始）")
	cmd.Flags().IntVarP(&limit, "limit", "n", 20, "返回条数（1 ~ 100）")
	return cmd
}

func newPoseClipCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "clip <clip>",
		Short: "查看单片 8s 窗彩色热力时间轴与姿态特征指标",
		Args:  exactArgs(1, "<clip>"),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := env.Client()
			if err != nil {
				return err
			}
			d, err := c.PoseClip(cmd.Context(), strings.TrimSpace(args[0]))
			if err != nil {
				return err
			}
			if err := env.Out.JSONLine(d); err != nil {
				return err
			}
			env.Out.Println(poseClipView(d, env.Out.Theme(), env.Out.Width()))
			return nil
		},
	}
}

// poseSweepJSON 解析 autogold_result.json 里展示与 Diff 需要的公共字段。
type poseSweepJSON struct {
	GeneratedAt string `json:"generated_at"`
	Best        *struct {
		Vis  float64 `json:"vis"`
		Face float64 `json:"face"`
		Det  float64 `json:"det"`
		P    float64 `json:"P"`
		R    float64 `json:"R"`
		F1   float64 `json:"F1"`
	} `json:"best"`
	Live *struct {
		Vis  float64 `json:"vis"`
		Face float64 `json:"face"`
		Det  float64 `json:"det"`
		P    float64 `json:"P"`
		R    float64 `json:"R"`
		F1   float64 `json:"F1"`
	} `json:"live"`
	Top []struct {
		Vis  float64 `json:"vis"`
		Face float64 `json:"face"`
		Det  float64 `json:"det"`
		P    float64 `json:"P"`
		R    float64 `json:"R"`
		F1   float64 `json:"F1"`
	} `json:"top"`
}

func parsePoseSweep(raw json.RawMessage) *poseSweepJSON {
	if len(raw) == 0 {
		return nil
	}
	var s poseSweepJSON
	if json.Unmarshal(raw, &s) != nil {
		return nil
	}
	return &s
}

func newPoseApplyBestCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "apply-best",
		Short: "对比当前门参数与重定标最优三阈值并一键应用（默认二次确认）",
		Args:  noArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := env.Client()
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			summary, err := c.PoseSummary(ctx)
			if err != nil {
				return err
			}
			sw := parsePoseSweep(summary.Sweep)
			if sw == nil || sw.Best == nil {
				return errors.New("服务端暂无重定标最优结果，无法应用")
			}
			if summary.Gate == nil || !summary.Gate.Enable {
				return errors.New("姿态语义门当前未启用，无生产门参数可写")
			}
			th := env.Out.Theme()
			if !env.Out.JSON() {
				g := summary.Gate
				b := sw.Best
				env.Out.Println(th.PaintBold(th.Primary(), "重定标参数对比（当前 → 最优）"))
				rows := [][2]string{
					{"vis_min", fmt.Sprintf("%.2f %s %s", g.VisMin, th.Icons().Arrow, th.PaintBold(th.Primary(), fmt.Sprintf("%.2f", b.Vis)))},
					{"face_max", fmt.Sprintf("%.2f %s %s", g.FaceMax, th.Icons().Arrow, th.PaintBold(th.Primary(), fmt.Sprintf("%.2f", b.Face)))},
					{"det_min", fmt.Sprintf("%.2f %s %s", g.DetMin, th.Icons().Arrow, th.PaintBold(th.Primary(), fmt.Sprintf("%.2f", b.Det)))},
					{"重定标 F1", th.PaintBold(th.Success(), fmt.Sprintf("%.3f", b.F1))},
				}
				env.Out.Println(th.KV(rows, 2))
			}
			if err := env.MustConfirm("确认将以上重定标最优三阈值写入生产姿态门配置？"); err != nil {
				return err
			}
			res, err := c.PoseApplyBest(ctx)
			if err != nil {
				return err
			}
			if err := env.Out.JSONLine(res); err != nil {
				return err
			}
			env.Out.OK("已应用重定标最优参数：" + res.Applied)
			return nil
		},
	}
}

func newPoseAutoApplyCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "auto-apply <on|off>",
		Short: "开关重定标最优参数的自动应用（连续 3 轮更优时自动写入）",
		Args:  oneOf([]string{"on", "off"}),
		ValidArgsFunction: func(_ *cobra.Command, args []string, _ string) ([]string, cobra.ShellCompDirective) {
			if len(args) > 0 {
				return nil, cobra.ShellCompDirectiveNoFileComp
			}
			return completions([2]string{"on", "开启自动应用"}, [2]string{"off", "关闭自动应用"})
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			enable := args[0] == "on"
			if enable {
				if err := env.MustConfirm("确认开启「自动应用重定标最优」？连续 3 轮更优时会自动改写生产姿态门参数。"); err != nil {
					return err
				}
			}
			c, err := env.Client()
			if err != nil {
				return err
			}
			st, err := c.PoseAutoApply(cmd.Context(), enable)
			if err != nil {
				return err
			}
			if err := env.Out.JSONLine(st); err != nil {
				return err
			}
			label := "已关闭自动应用重定标最优"
			if st.AutoApply {
				label = "已开启自动应用重定标最优"
			}
			env.Out.OK(label)
			return nil
		},
	}
}

func newPoseThumbCmd() *cobra.Command {
	var (
		idx     int
		outPath string
		openIt  bool
	)
	cmd := &cobra.Command{
		Use:   "thumb <clip>",
		Short: "下载姿态训练片帧缩略图（JPEG）",
		Args:  exactArgs(1, "<clip>"),
		RunE: func(cmd *cobra.Command, args []string) error {
			clip := strings.TrimSpace(args[0])
			var idxPtr *int
			if cmd.Flags().Changed("idx") {
				if idx < 0 {
					return errors.New("--idx 不能为负数")
				}
				v := idx
				idxPtr = &v
			}
			c, err := env.Client()
			if err != nil {
				return err
			}
			data, err := c.PoseThumb(cmd.Context(), clip, idxPtr)
			if err != nil {
				return client.FormatThumbError(err)
			}
			dst := strings.TrimSpace(outPath)
			if dst == "" {
				base := sanitizeOutName(clip)
				if idxPtr != nil {
					dst = fmt.Sprintf("%s_f%d.jpg", base, *idxPtr)
				} else {
					dst = base + ".jpg"
				}
			}
			if err := writeBinaryFile(dst, data); err != nil {
				return err
			}
			if openIt {
				if err := openWithDefaultApp(dst); err != nil {
					env.Out.Warn("已保存帧图，但打开失败：" + err.Error())
				}
			}
			env.Out.Done(fmt.Sprintf("已保存训练帧到 %s（%s）", dst, FormatBytes(int64(len(data)))),
				map[string]any{"clip": clip, "path": dst, "bytes": len(data)})
			return nil
		},
	}
	cmd.Flags().IntVar(&idx, "idx", -1, "0 基帧序号（不传默认取中间帧）")
	cmd.Flags().StringVar(&outPath, "out", "", "输出文件路径（默认 <clip>.jpg）")
	cmd.Flags().BoolVar(&openIt, "open", false, "保存后调用系统默认看图器打开")
	return cmd
}

func poseWatchSpec(c *client.Client) watchSpec {
	return watchSpec{
		Title:      "姿态训练",
		AlwaysPoll: true,
		Poll:       4 * time.Second,
		Fetch:      func(ctx context.Context) (any, error) { return c.PoseLive(ctx) },
		Render:     poseLiveView,
	}
}

func poseSummaryView(s *client.PoseSummary, th theme.Theme, width int) string {
	if s == nil {
		return ""
	}
	ic := th.Icons()
	dot := muted(th, " · ")

	ready := muted(th, ic.Idle+" 未就绪（本机无训练数据）")
	if s.TrainReady {
		ready = th.PaintBold(th.Success(), ic.OK+" 已就绪")
	}
	head := th.PaintBold(th.Primary(), "姿态训练总览") + "   " + ready +
		dot + muted(th, "片池 ") + th.PaintBold(th.Primary(), fmt.Sprintf("%d", s.Pool)) +
		dot + muted(th, "特征 ") + th.PaintBold(th.Primary(), fmt.Sprintf("%d", s.Features)) +
		dot + muted(th, "金标 ") + th.PaintBold(th.Accent(), fmt.Sprintf("%d", s.GoldClips)) +
		dot + muted(th, fmt.Sprintf("磁盘剩 %.1f GB", s.DiskFreeGB))

	sections := []string{head}

	if s.Gate != nil && s.Gate.Enable {
		g := s.Gate
		gateRows := [][2]string{
			{"状态", th.PaintBold(th.Success(), ic.OK+" 已启用")},
			{"三阈值", fmt.Sprintf("det_min %.2f / vis_min %.2f / face_max %.2f", g.DetMin, g.VisMin, g.FaceMax)},
			{"保留与帧率", fmt.Sprintf("keep_ratio %.2f · %d fps", g.KeepRatio, g.FPS)},
		}
		if g.HeadFilterEnable {
			gateRows = append(gateRows, [2]string{"学习型门头", th.PaintBold(th.Accent(), fmt.Sprintf("开启（head_frac %.2f）", g.HeadFrac))})
		}
		sections = append(sections, titledBlock(th, "生产姿态门参数", th.KV(gateRows, 2), ""))
	} else {
		sections = append(sections, titledBlock(th, "生产姿态门参数", muted(th, "未启用（纯 Go 构建或配置关闭）"), ""))
	}

	if sw := parsePoseSweep(s.Sweep); sw != nil && (sw.Best != nil || len(sw.Top) > 0) {
		var sb strings.Builder
		if sw.GeneratedAt != "" {
			sb.WriteString(muted(th, "生成于 "+sw.GeneratedAt) + "\n")
		}
		if sw.Best != nil {
			sb.WriteString(fmt.Sprintf("最优参数: %s  (F1 %s · P %.3f · R %.3f)\n",
				th.PaintBold(th.Primary(), fmt.Sprintf("vis %.2f / face %.2f / det %.2f", sw.Best.Vis, sw.Best.Face, sw.Best.Det)),
				th.PaintBold(th.Success(), fmt.Sprintf("%.3f", sw.Best.F1)), sw.Best.P, sw.Best.R))
		}
		if sw.Live != nil {
			sb.WriteString(muted(th, fmt.Sprintf("现值基线: F1 %.3f · P %.3f · R %.3f\n", sw.Live.F1, sw.Live.P, sw.Live.R)))
		}
		if len(sw.Top) > 0 {
			tb := theme.Table{Columns: []theme.Column{
				{Title: "#", Right: true, Min: 2},
				{Title: "vis", Right: true},
				{Title: "face", Right: true},
				{Title: "det", Right: true},
				{Title: "P", Right: true},
				{Title: "R", Right: true},
				{Title: "F1", Right: true},
			}}
			for i, row := range sw.Top[:min(len(sw.Top), 10)] {
				tb.Rows = append(tb.Rows, []string{
					muted(th, fmt.Sprintf("%d", i+1)),
					fmt.Sprintf("%.2f", row.Vis),
					fmt.Sprintf("%.2f", row.Face),
					fmt.Sprintf("%.2f", row.Det),
					fmt.Sprintf("%.3f", row.P),
					fmt.Sprintf("%.3f", row.R),
					th.PaintBold(th.Success(), fmt.Sprintf("%.3f", row.F1)),
				})
			}
			sb.WriteString(tb.Render(th, width))
		}
		sections = append(sections, titledBlock(th, "重定标结果", strings.TrimRight(sb.String(), "\n"), ""))
	}

	if len(s.Logs) > 0 {
		tail := s.Logs
		if len(tail) > 10 {
			tail = tail[len(tail)-10:]
		}
		cleaned := make([]string, len(tail))
		for i, line := range tail {
			cleaned[i] = strings.TrimRight(line, " \t\r")
		}
		sections = append(sections, titledBlock(th, "最近训练活动", strings.Join(cleaned, "\n"), ""))
	}
	return strings.Join(sections, "\n\n")
}

func poseLiveView(snap any, th theme.Theme, _, _ int) string {
	l, ok := snap.(*client.PoseLive)
	if !ok || l == nil {
		return ""
	}
	ic := th.Icons()
	dot := muted(th, " · ")

	state := muted(th, ic.Idle+" 待机")
	if l.Running {
		state = th.PaintBold(th.Success(), ic.Rec+" 运行中（"+dashIfEmpty(l.Stage)+"）")
	} else if l.LastActivity != "" {
		state += muted(th, "（上次活动 "+l.LastActivity+"）")
	}
	head := th.PaintBold(th.Primary(), "姿态训练实时过程") + "   " + state +
		dot + muted(th, "片池 ") + fmt.Sprintf("%d", l.Pool) +
		dot + muted(th, "特征 ") + fmt.Sprintf("%d", l.Features) +
		dot + muted(th, "待入池 ") + th.PaintBold(th.Warning(), fmt.Sprintf("%d", l.QueueRemaining)) +
		dot + muted(th, fmt.Sprintf("磁盘剩 %.1f GB", l.DiskFreeGB))

	autoLabel := muted(th, "关")
	if l.ApplyState.AutoApply {
		autoLabel = th.PaintBold(th.Success(), fmt.Sprintf("开（连续更优 %d/3）", l.ApplyState.Streak))
	}
	applyLine := muted(th, "自动应用 ") + autoLabel
	if l.ApplyState.LastApplied != "" {
		applyLine += dot + muted(th, "最近应用 "+l.ApplyState.LastApplied)
	}

	sections := []string{head + "\n" + applyLine}

	if clip, _ := l.Current["clip"].(string); clip != "" {
		streamer, _ := l.Current["streamer"].(string)
		frames := intFromAny(l.Current["frames"])
		ageSec := intFromAny(l.Current["age_sec"])
		name := clip
		if streamer != "" {
			name = streamer + " / " + clip
		}
		sections = append(sections, titledBlock(th, "当前处理片",
			fmt.Sprintf("%s %s   %s", th.PaintBold(th.Accent(), ic.Cursor), name,
				muted(th, fmt.Sprintf("已抽 %d 帧 · 更新于 %ds 前", frames, ageSec))), ""))
	}

	if len(l.QueueHead) > 0 {
		lines := make([]string, 0, len(l.QueueHead))
		for _, item := range l.QueueHead {
			clip, _ := item["clip"].(string)
			streamer, _ := item["streamer"].(string)
			if streamer != "" {
				lines = append(lines, muted(th, ic.Bullet)+" "+streamer+" / "+clip)
			} else {
				lines = append(lines, muted(th, ic.Bullet)+" "+clip)
			}
		}
		sections = append(sections, titledBlock(th, fmt.Sprintf("待入池队头（共 %d 片）", l.QueueRemaining), strings.Join(lines, "\n"), ""))
	}

	if len(l.RecentDone) > 0 {
		lines := make([]string, 0, len(l.RecentDone))
		for _, item := range l.RecentDone {
			clip, _ := item["clip"].(string)
			detail, _ := item["detail"].(string)
			lines = append(lines, th.PaintBold(th.Success(), ic.OK)+" "+clip+muted(th, "  "+detail))
		}
		sections = append(sections, titledBlock(th, "最近入池完成", strings.Join(lines, "\n"), ""))
	}

	if len(l.Logs) > 0 {
		tail := l.Logs
		if len(tail) > 8 {
			tail = tail[len(tail)-8:]
		}
		cleaned := make([]string, len(tail))
		for i, line := range tail {
			cleaned[i] = strings.TrimRight(line, " \t\r")
		}
		sections = append(sections, titledBlock(th, "实时日志尾", strings.Join(cleaned, "\n"), ""))
	}
	return strings.Join(sections, "\n\n")
}

func poseClipsTable(items []client.PoseClip, th theme.Theme) theme.Table {
	tb := theme.Table{Columns: []theme.Column{
		{Title: "切片名", Max: 38},
		{Title: "先验", Optional: true, Max: 10},
		{Title: "总时长", Right: true},
		{Title: "舞蹈", Right: true},
		{Title: "近景", Right: true},
		{Title: "无人", Right: true},
		{Title: "帧图", Optional: true},
	}}
	ic := th.Icons()
	for _, c := range items {
		thumb := muted(th, "-")
		if c.Thumb {
			thumb = th.PaintBold(th.Success(), ic.OK)
		}
		tb.Rows = append(tb.Rows, []string{
			c.Clip,
			dashIfEmpty(c.Prior),
			fmt.Sprintf("%ds", c.Seconds),
			th.PaintBold(th.Success(), fmt.Sprintf("%ds", c.Dance)),
			th.Paint(th.Warning(), fmt.Sprintf("%ds", c.Closeup)),
			muted(th, fmt.Sprintf("%ds", c.None)),
			thumb,
		})
	}
	return tb
}

// poseClipView 渲染单片详情：标题头 + 彩色 8s 窗热力时间轴 + 特征窗口明细表。
func poseClipView(d *client.PoseClipDetail, th theme.Theme, width int) string {
	if d == nil {
		return ""
	}
	dot := muted(th, " · ")
	title := th.PaintBold(th.Primary(), d.Clip)
	if d.Streamer != "" {
		title = th.PaintBold(th.Primary(), d.Streamer) + muted(th, " / ") + d.Clip
	}
	meta := muted(th, fmt.Sprintf("帧数 %d", d.Frames))
	if d.FPS > 0 {
		meta += dot + muted(th, fmt.Sprintf("采样 %d fps", d.FPS))
	}
	meta += dot + muted(th, fmt.Sprintf("8s 窗 %d 个", len(d.Windows)))

	sections := []string{title + "\n" + meta}

	if len(d.Windows) > 0 {
		sections = append(sections, titledBlock(th, "8s 窗彩色热力时间轴", poseHeatmap(d.Windows, th, width), ""))
		tb := theme.Table{Columns: []theme.Column{
			{Title: "时间段"},
			{Title: "判定"},
			{Title: "det", Right: true},
			{Title: "vis", Right: true},
			{Title: "face", Right: true},
			{Title: "ext", Right: true, Optional: true},
		}}
		for _, w := range d.Windows {
			tb.Rows = append(tb.Rows, []string{
				muted(th, fmt.Sprintf("%3ds-%3ds", w.S, w.S+8)),
				poseLabelBadge(w.Label, th),
				fmt.Sprintf("%.2f", w.Det),
				fmt.Sprintf("%.2f", w.Vis),
				fmt.Sprintf("%.2f", w.Face),
				fmt.Sprintf("%.2f", w.Ext),
			})
		}
		sections = append(sections, titledBlock(th, "逐窗特征明细", tb.Render(th, width), ""))
	} else {
		sections = append(sections, muted(th, "该切片暂无 8s 窗特征数据"))
	}
	return strings.Join(sections, "\n\n")
}

// poseHeatmap 把 8s 窗序列画成带图例与秒数标尺的彩色热力条。
func poseHeatmap(wins []client.PoseWindow, th theme.Theme, width int) string {
	legend := th.Heat("dance") + " 舞蹈(dance)  " +
		th.Heat("closeup") + " 近景(closeup)  " +
		th.Heat("none") + " 无人(none)  " +
		th.Heat("other") + " 其他(other)"
	perRow := 60
	if width > 24 && width-20 < perRow {
		perRow = max(width-20, 16)
	}
	var lines []string
	lines = append(lines, legend)
	for start := 0; start < len(wins); start += perRow {
		end := min(start+perRow, len(wins))
		var bar strings.Builder
		for _, w := range wins[start:end] {
			bar.WriteString(th.Heat(w.Label))
		}
		s0 := wins[start].S
		s1 := wins[end-1].S + 8
		lines = append(lines, fmt.Sprintf("%s %s %s",
			muted(th, fmt.Sprintf("%4ds", s0)),
			bar.String(),
			muted(th, fmt.Sprintf("%ds", s1))))
	}
	return strings.Join(lines, "\n")
}

func poseLabelBadge(label string, th theme.Theme) string {
	switch label {
	case "dance":
		return th.PaintBold(th.Success(), "dance")
	case "closeup":
		return th.PaintBold(th.Warning(), "closeup")
	case "other":
		return th.PaintBold(th.Primary(), "other")
	}
	return muted(th, dashIfEmpty(label))
}

func intFromAny(v any) int {
	switch n := v.(type) {
	case float64:
		return int(n)
	case int:
		return n
	case int64:
		return int(n)
	}
	return 0
}
