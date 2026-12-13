package cmd

import (
	"fmt"
	"sort"
	"strings"

	"github.com/spf13/cobra"

	"upload/internal/cli/client"
	"upload/internal/cli/theme"
)

// statsTopN 主播占用排行显示前多少名。
const statsTopN = 10

func newLiveStatsCmd() *cobra.Command {
	return &cobra.Command{
		Use:               "stats",
		Short:             "录制体积与近 14 天录制量",
		Args:              noArgs,
		ValidArgsFunction: cobra.NoFileCompletions,
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := env.Client()
			if err != nil {
				return err
			}
			st, err := c.BuiltinStats(cmd.Context())
			if err != nil {
				return err
			}
			if err := env.Out.JSONLine(st); err != nil {
				return err
			}
			env.Out.Println(statsView(st, env.Out.Theme(), env.Out.Width()))
			return nil
		},
	}
}

// statsView 录制统计：总量一行 + 主播占用 Top N + 近 14 天柱图。
func statsView(st *client.RecorderStats, th theme.Theme, width int) string {
	if st == nil || st.TotalFiles == 0 {
		return th.Paint(th.Muted(), th.Icons().Idle+" 还没有录制数据")
	}
	mark := "◆"
	if th.ASCII {
		mark = "*"
	}
	total := th.PaintBold(th.Primary(), mark+" 录制占用") +
		muted(th, "   总量 ") + th.PaintBold(th.Primary(), st.TotalSize) +
		muted(th, " · ") + fmt.Sprintf("%d 个文件", st.TotalFiles) +
		muted(th, " · ") + fmt.Sprintf("%d 位主播", len(st.Anchors))
	if st.GeneratedAt != "" {
		total += muted(th, "   统计于 "+st.GeneratedAt)
	}
	sections := []string{total}
	if rank := anchorRank(st.Anchors, th, width); rank != "" {
		sections = append(sections, rank)
	}
	if daily := dailyBars(st.Daily, th); daily != "" {
		sections = append(sections, daily)
	}
	return strings.Join(sections, "\n\n")
}

// anchorRank 主播占用排行：按体积降序，柱条以第一名为基准。
func anchorRank(anchors []client.AnchorStat, th theme.Theme, width int) string {
	if len(anchors) == 0 {
		return ""
	}
	sorted := make([]client.AnchorStat, len(anchors))
	copy(sorted, anchors)
	// 服务端不保证顺序，这里按体积排一次。
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].SizeBytes != sorted[j].SizeBytes {
			return sorted[i].SizeBytes > sorted[j].SizeBytes
		}
		return sorted[i].Anchor < sorted[j].Anchor
	})
	top := min(len(sorted), statsTopN)
	nameW, barW := 0, 14
	for _, a := range sorted[:top] {
		nameW = max(nameW, theme.Width(th.Fit(strings.TrimSpace(theme.StripEmoji(a.Anchor)), rankNameMax)))
	}
	var b strings.Builder
	b.WriteString(th.PaintBold(th.Primary(), fmt.Sprintf("主播占用 Top%d", top)))
	if len(sorted) > top {
		b.WriteString(muted(th, fmt.Sprintf("（共 %d 位）", len(sorted))))
	}
	b.WriteString("\n")
	for i, a := range sorted[:top] {
		bar := ""
		if a.SizeBytes > 0 {
			bar = th.Bar(float64(a.SizeBytes)/float64(sorted[0].SizeBytes), barW, th.Primary())
		}
		anchor := strings.TrimSpace(theme.StripEmoji(a.Anchor))
		if anchor == "" {
			anchor = "-"
		}
		name := theme.Pad(th.Fit(anchor, rankNameMax), nameW)
		line := muted(th, fmt.Sprintf("%2d. ", i+1)) + name + "  " + theme.Pad(bar, barW) +
			"  " + th.PaintBold(th.Primary(), fmt.Sprintf("%8s", a.Size))
		if width <= 0 || width >= 80 {
			line += muted(th, fmt.Sprintf("   %d 个文件", a.Files))
			if a.Days > 0 {
				line += muted(th, fmt.Sprintf(" · %d 天", a.Days))
			}
			if a.LastRecord != "" {
				line += muted(th, " · 最近录制 "+a.LastRecord)
			}
		}
		b.WriteString(strings.TrimRight(line, " ") + "\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

// dailyBars 近 14 天录制量柱图，按日期升序；一点数据都没有时返回空串。
func dailyBars(daily []client.DailyStat, th theme.Theme) string {
	if len(daily) == 0 {
		return ""
	}
	sorted := make([]client.DailyStat, len(daily))
	copy(sorted, daily)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Date < sorted[j].Date })
	var top int64
	for _, d := range sorted {
		top = max(top, d.Bytes)
	}
	title := th.PaintBold(th.Primary(), fmt.Sprintf("近 %d 天录制量", len(sorted)))
	if top == 0 {
		return title + "  " + muted(th, "没有可统计的录像")
	}
	dateW := 0
	for _, d := range sorted {
		dateW = max(dateW, theme.Width(d.Date))
	}
	var b strings.Builder
	b.WriteString(title + "\n")
	for _, d := range sorted {
		b.WriteString(th.Paint(th.Muted(), theme.Pad(d.Date, dateW)) + "  " +
			th.Bar(float64(d.Bytes)/float64(top), 14, th.Accent()) +
			"  " + th.PaintBold(th.Accent(), fmt.Sprintf("%8s", FormatBytes(d.Bytes))))
		if d.Files > 0 {
			b.WriteString(muted(th, fmt.Sprintf("  %d 个", d.Files)))
		}
		b.WriteString("\n")
	}
	return strings.TrimRight(b.String(), "\n")
}
