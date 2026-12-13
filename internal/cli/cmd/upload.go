package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/spf13/cobra"

	"upload/internal/cli/client"
	"upload/internal/cli/theme"
)

// uploadSnap 上传队列实时视图快照：五维计数 + 最近 30 分钟任务列表。
type uploadSnap struct {
	Queue *client.QueueStatus `json:"queue"`
	Tasks []client.UploadTask `json:"tasks"`
}

func newUploadCmd() *cobra.Command {
	var watch bool
	cmd := &cobra.Command{
		Use:     "upload",
		Aliases: []string{"up"},
		Short:   "上传队列：不带子命令直接查看任务与计数（支持 -w 实时进度条）",
		Long: "查看和管理文件上传队列（不带子命令等价 upload ls）。\n" +
			"  ucli up                   # 查看当前上传任务与队列计数\n" +
			"  ucli up -w                # 实时进度条（等价于 ucli up watch）\n" +
			"  ucli up retry-fail        # 重试失败队列并触发重新扫描\n" +
			"  ucli up clear-fail        # 清空失败队列（默认二次确认）",
		Args: noArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runUploadLs(cmd.Context(), watch)
		},
	}
	cmd.Flags().BoolVarP(&watch, "watch", "w", false, "实时刷新（WS 推送驱动，q / Ctrl+C 退出）")
	cmd.AddCommand(
		newUploadLsCmd(),
		newUploadWatchCmd(),
		newUploadQueueCmd(),
		newUploadRetryFailCmd(),
		newUploadClearFailCmd(),
		newUploadClearSuccessCmd(),
	)
	return cmd
}

func newUploadLsCmd() *cobra.Command {
	var watch bool
	cmd := &cobra.Command{
		Use:     "ls",
		Aliases: []string{"list"},
		Short:   "查看最近 30 分钟内的上传任务与队列计数",
		Args:    noArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runUploadLs(cmd.Context(), watch)
		},
	}
	cmd.Flags().BoolVarP(&watch, "watch", "w", false, "实时刷新（WS 推送驱动，q / Ctrl+C 退出）")
	return cmd
}

func runUploadLs(ctx context.Context, watch bool) error {
	c, err := env.Client()
	if err != nil {
		return err
	}
	if watch {
		return runWatch(ctx, c, uploadWatchSpec(c))
	}
	snap, err := fetchUploadSnap(ctx, c)
	if err != nil {
		return err
	}
	if err := env.Out.JSONLine(snap); err != nil {
		return err
	}
	env.Out.Println(uploadView(snap, env.Out.Theme(), env.Out.Width(), 0))
	return nil
}

func newUploadWatchCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "watch",
		Short: "实时跟踪上传进度与速度（等价于 ucli upload ls -w）",
		Args:  noArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := env.Client()
			if err != nil {
				return err
			}
			return runWatch(cmd.Context(), c, uploadWatchSpec(c))
		},
	}
}

func newUploadQueueCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "queue",
		Short: "查看上传队列五维计数与成功率",
		Args:  noArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := env.Client()
			if err != nil {
				return err
			}
			q, err := c.Queue(cmd.Context())
			if err != nil {
				return err
			}
			if err := env.Out.JSONLine(q); err != nil {
				return err
			}
			th := env.Out.Theme()
			line := queueLine(q, th)
			if total := q.Success + q.Failed; total > 0 {
				rate := float64(q.Success) / float64(total)
				line += muted(th, "   成功率 ") + th.PaintBold(th.Success(), FormatPct(rate))
			}
			env.Out.Println(line)
			return nil
		},
	}
}

func newUploadRetryFailCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "retry-fail",
		Short: "将失败队列重新压入等待队列并触发扫描",
		Args:  noArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runQueueAction(cmd.Context(), "retry-fail", "失败任务已重新压入等待队列并触发扫描", "")
		},
	}
}

func newUploadClearFailCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "clear-fail",
		Short: "清空失败任务队列（默认二次确认）",
		Args:  noArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runQueueAction(cmd.Context(), "clear-fail", "已清空失败任务队列",
				"确认清空失败任务队列？清空后无法再用 retry-fail 批量重试。")
		},
	}
}

func newUploadClearSuccessCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "clear-success",
		Short: "清空成功任务队列展示计数（默认二次确认）",
		Args:  noArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runQueueAction(cmd.Context(), "clear-success", "已清空成功任务队列展示计数",
				"确认清空成功任务队列计数？已上传的远端文件与历史记录不受影响。")
		},
	}
}

func runQueueAction(ctx context.Context, action, doneMsg, confirmMsg string) error {
	if confirmMsg != "" {
		if err := env.MustConfirm(confirmMsg); err != nil {
			return err
		}
	}
	c, err := env.Client()
	if err != nil {
		return err
	}
	if err := c.QueueControl(ctx, action); err != nil {
		return err
	}
	env.Out.Done(doneMsg, map[string]any{"action": action})
	return nil
}

func fetchUploadSnap(ctx context.Context, c *client.Client) (*uploadSnap, error) {
	var (
		q    *client.QueueStatus
		qErr error
		wg   sync.WaitGroup
	)
	wg.Add(1)
	go func() {
		defer wg.Done()
		q, qErr = c.Queue(ctx)
	}()
	tasks, err := c.LiveTasks(ctx)
	wg.Wait()
	if err != nil {
		return nil, err
	}
	if tasks == nil {
		tasks = []client.UploadTask{}
	}
	if qErr != nil {
		q = nil
	}
	return &uploadSnap{Queue: q, Tasks: tasks}, nil
}

func uploadWatchSpec(c *client.Client) watchSpec {
	return watchSpec{
		Title:       "上传队列",
		HeaderLines: 4, // 队列计数(1) + 空行(1) + 表头(1) + 分隔线(1) 滚屏吸顶
		Fetch:       func(ctx context.Context) (any, error) { return fetchUploadSnap(ctx, c) },
		Apply: func(ev client.Event, snap any) (any, bool) {
			cur, ok := snap.(*uploadSnap)
			if !ok {
				return snap, false
			}
			next := &uploadSnap{Queue: cur.Queue, Tasks: append([]client.UploadTask(nil), cur.Tasks...)}
			switch ev.Type {
			case "queueStatus":
				var q client.QueueStatus
				if json.Unmarshal(ev.Payload, &q) != nil {
					return snap, false
				}
				next.Queue = &q
				return next, true
			case "uploadProgress":
				var t client.UploadTask
				if json.Unmarshal(ev.Payload, &t) != nil || t.ID == "" {
					return snap, false
				}
				replaced := false
				for i := range next.Tasks {
					if next.Tasks[i].ID == t.ID {
						next.Tasks[i] = t
						replaced = true
						break
					}
				}
				if !replaced {
					next.Tasks = append([]client.UploadTask{t}, next.Tasks...)
				}
				return next, true
			case "taskDone":
				var done client.TaskDone
				if json.Unmarshal(ev.Payload, &done) != nil || done.ID == "" {
					return snap, false
				}
				for i := range next.Tasks {
					if next.Tasks[i].ID != done.ID {
						continue
					}
					st := done.Status
					if st == "fail" {
						st = "failed"
					}
					next.Tasks[i].Status = st
					if st == "success" {
						next.Tasks[i].Uploaded = next.Tasks[i].Size
						next.Tasks[i].Speed = 0
					}
					if done.Error != "" {
						next.Tasks[i].Error = done.Error
					}
					return next, true
				}
				return snap, false
			}
			return snap, false
		},
		Render: uploadView,
	}
}

func uploadView(snap any, th theme.Theme, width, _ int) string {
	s, ok := snap.(*uploadSnap)
	if !ok || s == nil {
		return ""
	}
	var sections []string
	if s.Queue != nil {
		sections = append(sections, queueLine(s.Queue, th))
	}
	if len(s.Tasks) == 0 {
		sections = append(sections, muted(th, th.Icons().Idle+" 最近 30 分钟内没有上传任务"))
		return strings.Join(sections, "\n\n")
	}
	tb := uploadTasksTable(s.Tasks, th, env.Out != nil && env.Out.Wide())
	sections = append(sections, tb.Render(th, width))
	return strings.Join(sections, "\n\n")
}

func uploadTasksTable(tasks []client.UploadTask, th theme.Theme, wide bool) theme.Table {
	nameMax, errMax := 30, 28
	if wide {
		nameMax, errMax = 60, 60
	}
	tb := theme.Table{Columns: []theme.Column{
		{Title: "文件名", Max: nameMax},
		{Title: "状态"},
		{Title: "进度"},
		{Title: "速度", Optional: true, Right: true, Max: 14},
		{Title: "剩余", Optional: true, Right: true, Max: 10},
		{Title: "已传 / 大小", Right: true},
		{Title: "耗时", Optional: true, Right: true, Max: 10},
		{Title: "路径", Optional: true, Max: 36},
		{Title: "错误", Optional: true, Max: errMax},
	}}
	if wide {
		for i := range tb.Columns {
			tb.Columns[i].Optional = false
		}
	}
	nowMs := time.Now().UnixMilli()
	for _, t := range tasks {
		ratio := ProgressRatio(t)
		barColor := th.Primary()
		switch t.Status {
		case "success":
			barColor = th.Success()
		case "failed", "fail":
			barColor = th.Danger()
		case "retrying":
			barColor = th.Warning()
		}
		progress := th.Bar(ratio, 10, barColor) + " " + muted(th, FormatPct(ratio))
		speed, eta := "-", "-"
		if t.Status == "uploading" {
			speed = th.PaintBold(th.Primary(), FormatSpeed(t.Speed))
			eta = FormatETA(t.Uploaded, t.Size, t.Speed)
		}
		dur := "-"
		if t.Duration > 0 {
			dur = FormatDurationSec(int64(t.Duration))
		} else if t.Status == "uploading" && t.StartTime > 0 && nowMs > t.StartTime {
			dur = FormatDurationSec((nowMs - t.StartTime) / 1000)
		}
		errText := "-"
		if strings.TrimSpace(t.Error) != "" {
			errText = th.Paint(th.Danger(), t.Error)
		}
		tb.Rows = append(tb.Rows, []string{
			t.Filename,
			uploadStatusBadge(t.Status, th),
			progress,
			speed,
			eta,
			fmt.Sprintf("%s / %s", FormatBytes(t.Uploaded), FormatBytes(t.Size)),
			dur,
			dashIfEmpty(t.Path),
			errText,
		})
	}
	return tb
}

func uploadStatusBadge(status string, th theme.Theme) string {
	ic := th.Icons()
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "uploading":
		return th.PaintBold(th.Primary(), ic.Busy+" 上传中")
	case "success":
		return th.PaintBold(th.Success(), ic.OK+" 成功")
	case "failed", "fail":
		return th.PaintBold(th.Danger(), ic.Error+" 失败")
	case "retrying":
		return th.PaintBold(th.Warning(), ic.Busy+" 重试中")
	case "pending", "waiting":
		return th.Paint(th.Muted(), ic.Idle+" 等待")
	}
	return th.Paint(th.Muted(), ic.Bullet+" "+dashIfEmpty(status))
}
