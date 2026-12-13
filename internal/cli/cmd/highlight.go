package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"upload/internal/cli/client"
	"upload/internal/cli/theme"
)

func newHighlightCmd() *cobra.Command {
	var watch bool
	cmd := &cobra.Command{
		Use:     "highlight",
		Aliases: []string{"hl"},
		Short:   "高光判定：不带子命令直接查看实时队列（支持 -w 轮询刷新）",
		Long: "查看高光切片离线分析队列、三阶段管线进度与今日判定统计（不带子命令等价 highlight live）。\n" +
			"  ucli hl                      # 查看队列与最近判定\n" +
			"  ucli hl -w                   # 实时刷新（等价于 ucli hl watch）\n" +
			"  ucli hl thumb <clip> --out thumb.jpg",
		Args: noArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runHighlightLive(cmd.Context(), watch)
		},
	}
	cmd.Flags().BoolVarP(&watch, "watch", "w", false, "实时轮询刷新（q / Ctrl+C 退出）")
	cmd.AddCommand(newHighlightLiveCmd(), newHighlightWatchCmd(), newHighlightThumbCmd())
	return cmd
}

func newHighlightLiveCmd() *cobra.Command {
	var watch bool
	cmd := &cobra.Command{
		Use:   "live",
		Short: "查看高光判定实时队列与今日统计",
		Args:  noArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runHighlightLive(cmd.Context(), watch)
		},
	}
	cmd.Flags().BoolVarP(&watch, "watch", "w", false, "实时轮询刷新（q / Ctrl+C 退出）")
	return cmd
}

func runHighlightLive(ctx context.Context, watch bool) error {
	c, err := env.Client()
	if err != nil {
		return err
	}
	if watch {
		return runWatch(ctx, c, highlightWatchSpec(c))
	}
	snap, err := c.HighlightLive(ctx)
	if err != nil {
		return err
	}
	if err := env.Out.JSONLine(snap); err != nil {
		return err
	}
	env.Out.Println(highlightView(snap, env.Out.Theme(), env.Out.Width(), 0))
	return nil
}

func newHighlightWatchCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "watch",
		Short: "实时刷新高光判定队列（等价于 ucli highlight live -w）",
		Args:  noArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := env.Client()
			if err != nil {
				return err
			}
			return runWatch(cmd.Context(), c, highlightWatchSpec(c))
		},
	}
}

func newHighlightThumbCmd() *cobra.Command {
	var (
		outPath string
		openIt  bool
	)
	cmd := &cobra.Command{
		Use:   "thumb <clip>",
		Short: "下载高光源片缩略图（JPEG）",
		Args:  exactArgs(1, "<clip>"),
		RunE: func(cmd *cobra.Command, args []string) error {
			clip := strings.TrimSpace(args[0])
			c, err := env.Client()
			if err != nil {
				return err
			}
			data, err := c.HighlightThumb(cmd.Context(), clip)
			if err != nil {
				if errors.Is(client.FormatThumbError(err), client.ErrNoClip) {
					return fmt.Errorf("未找到 %q 的高光源片缩略图（可能尚未抽帧或源片已清理）", clip)
				}
				return err
			}
			dst := strings.TrimSpace(outPath)
			if dst == "" {
				dst = sanitizeOutName(clip) + ".jpg"
			}
			if err := writeBinaryFile(dst, data); err != nil {
				return err
			}
			if openIt {
				if err := openWithDefaultApp(dst); err != nil {
					env.Out.Warn("已保存缩略图，但打开失败：" + err.Error())
				}
			}
			env.Out.Done(fmt.Sprintf("已保存缩略图到 %s（%s）", dst, FormatBytes(int64(len(data)))),
				map[string]any{"clip": clip, "path": dst, "bytes": len(data)})
			return nil
		},
	}
	cmd.Flags().StringVar(&outPath, "out", "", "输出文件路径（默认 <clip>.jpg）")
	cmd.Flags().BoolVar(&openIt, "open", false, "保存后调用系统默认看图器打开")
	return cmd
}

func highlightWatchSpec(c *client.Client) watchSpec {
	return watchSpec{
		Title:      "高光判定",
		AlwaysPoll: true,
		Poll:       4 * time.Second,
		Fetch:      func(ctx context.Context) (any, error) { return c.HighlightLive(ctx) },
		Render:     highlightView,
	}
}

func highlightView(snap any, th theme.Theme, width, _ int) string {
	s, ok := snap.(*client.HighlightSnapshot)
	if !ok || s == nil {
		return ""
	}
	ic := th.Icons()
	dot := muted(th, " · ")

	state := th.Paint(th.Muted(), ic.Idle+" 未开启")
	if s.Enabled {
		if s.Running {
			state = th.PaintBold(th.Success(), ic.Rec+" 已开启")
		} else {
			state = th.PaintBold(th.Warning(), ic.Pause+" 已暂停")
		}
	}
	gate := muted(th, "关")
	if s.GateEnabled {
		gate = th.PaintBold(th.Accent(), "开")
	}
	mark := "◆"
	if th.ASCII {
		mark = "*"
	}
	header := th.PaintBold(th.Primary(), mark+" 高光判定") + "   " + state +
		dot + muted(th, "姿态门 ") + gate +
		dot + muted(th, "并行 ") + fmt.Sprintf("%d 路", max(s.Workers, 1))
	if s.LastPass != "" {
		header += dot + muted(th, "上轮扫描 "+s.LastPass)
	}
	if s.ScanIntervalMin > 0 {
		header += dot + muted(th, fmt.Sprintf("每 %d 分钟", s.ScanIntervalMin))
	}

	todayFail := muted(th, "0")
	if s.Today.Failed > 0 {
		todayFail = th.PaintBold(th.Danger(), fmt.Sprintf("%d", s.Today.Failed))
	}
	today := th.PaintBold(th.Primary(), "今日统计") + "   " +
		muted(th, "已分析 ") + th.PaintBold(th.Primary(), fmt.Sprintf("%d", s.Today.Analyzed)) +
		dot + muted(th, "产出高光 ") + th.PaintBold(th.Success(), fmt.Sprintf("%d 片（%d 段）", s.Today.Highlights, s.Today.Segments)) +
		dot + muted(th, "失败 ") + todayFail

	sections := []string{header, today}

	currents := s.Currents
	if len(currents) == 0 && s.Current.Clip != "" {
		currents = []client.HighlightCurrent{s.Current}
	}
	var curLines []string
	for _, cur := range currents {
		name := cur.Clip
		if cur.Streamer != "" {
			name = cur.Streamer + " / " + cur.Clip
		}
		curLines = append(curLines, th.PaintBold(th.Primary(), ic.Cursor)+" "+name+"  "+
			highlightStagePipeline(cur.Stage, cur.ElapsedSec, s.GateEnabled, th))
	}
	sections = append(sections, titledBlock(th,
		fmt.Sprintf("正在分析（%d/%d）", len(currents), max(s.Workers, 1)),
		strings.Join(curLines, "\n"), "当前空闲"))

	var qLines []string
	for _, item := range s.QueueHead {
		prefix := muted(th, ic.Bullet+"       ")
		if item.Claimed {
			prefix = th.PaintBold(th.Warning(), ic.Star+" [认领]") + " "
		}
		label := item.Clip
		if item.Streamer != "" {
			label = item.Streamer + " / " + item.Clip
		}
		qLines = append(qLines, prefix+label+muted(th, fmt.Sprintf("  等待 %dm", item.AgeMin)))
	}
	qTitle := fmt.Sprintf("待分析队列（积压 %d 片）", s.Pending)
	sections = append(sections, titledBlock(th, qTitle, strings.Join(qLines, "\n"), "暂无积压"))

	doneTable := highlightDoneTable(s.RecentDone, th).Render(th, width)
	sections = append(sections, titledBlock(th, "最近判定", doneTable, "暂无判定记录"))

	return strings.Join(sections, "\n\n")
}

// highlightStagePipeline 把高光分析三阶段（probe -> gate -> cut）渲染成彩色管线。
func highlightStagePipeline(stage string, elapsedSec int, gateEnabled bool, th theme.Theme) string {
	ic := th.Icons()
	steps := []string{"probe", "gate", "cut"}
	curIdx := -1
	for i, s := range steps {
		if s == stage {
			curIdx = i
		}
	}
	parts := make([]string, 0, len(steps))
	for i, s := range steps {
		if s == "gate" && !gateEnabled {
			parts = append(parts, muted(th, "gate "+ic.Skip))
			continue
		}
		switch {
		case curIdx > i:
			parts = append(parts, th.PaintBold(th.Success(), s+" "+ic.OK))
		case curIdx == i:
			dur := ""
			if elapsedSec > 0 {
				dur = " " + FormatDurationSec(int64(elapsedSec))
			}
			parts = append(parts, th.PaintBold(th.Accent(), s+" "+ic.Busy+dur))
		default:
			parts = append(parts, muted(th, s+" "+ic.Idle))
		}
	}
	return "[ " + strings.Join(parts, muted(th, " "+ic.Cursor+" ")) + " ]"
}

func highlightDoneTable(items []client.HighlightDoneItem, th theme.Theme) theme.Table {
	tb := theme.Table{Columns: []theme.Column{
		{Title: "时间"},
		{Title: "主播", Max: 18},
		{Title: "原片", Optional: true, Max: 30},
		{Title: "结论"},
	}}
	ic := th.Icons()
	for _, it := range items {
		var verdict string
		switch {
		case it.Output != "":
			verdict = th.PaintBold(th.Success(), fmt.Sprintf("%s 产出 %d 段（%.1f MB）", ic.OK, it.Segments, it.SizeMB))
		case it.Err != "":
			verdict = th.PaintBold(th.Danger(), ic.Error+" 失败："+it.Err)
		default:
			verdict = muted(th, ic.Idle+" 未检出高光")
		}
		tb.Rows = append(tb.Rows, []string{
			muted(th, shortLogTime(it.AnalyzedAt)),
			dashIfEmpty(it.Streamer),
			it.Clip,
			verdict,
		})
	}
	return tb
}

// sanitizeOutName 把切片名里不能出现在默认文件名里的路径字符清洗掉。
func sanitizeOutName(clip string) string {
	base := filepath.Base(strings.TrimSpace(clip))
	base = strings.TrimSuffix(base, filepath.Ext(base))
	if base == "" || base == "." || base == string(filepath.Separator) {
		return "thumb"
	}
	return base
}

func writeBinaryFile(dst string, data []byte) error {
	if dir := filepath.Dir(dst); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("创建目录失败: %w", err)
		}
	}
	if err := os.WriteFile(dst, data, 0o644); err != nil {
		return fmt.Errorf("写入文件 %s 失败: %w", dst, err)
	}
	return nil
}
