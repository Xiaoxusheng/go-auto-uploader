package cmd

import (
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"upload/internal/cli/client"
	"upload/internal/cli/theme"
)

// historyPage history 的 --json 输出结构。
type historyPage struct {
	Items    []client.UploadTask `json:"items"`
	Total    int                 `json:"total"`
	Page     int                 `json:"page"`
	Limit    int                 `json:"limit"`
	Status   string              `json:"status,omitempty"`
	Filename string              `json:"filename,omitempty"`
}

func newHistoryCmd() *cobra.Command {
	var (
		status      string
		name        string
		page, limit int
	)
	cmd := &cobra.Command{
		Use:     "history",
		Aliases: []string{"hist"},
		Short:   "上传历史分页检索",
		Long: "按状态与文件名子串检索历史上传记录。\n" +
			"  ucli history --status failed -n 30\n" +
			"  ucli history --name 抖音 --page 2",
		Args: noArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if page < 1 {
				return errors.New("--page 必须大于 0")
			}
			if limit < 1 {
				return errors.New("--limit 必须大于 0")
			}
			c, err := env.Client()
			if err != nil {
				return err
			}
			p, err := c.History(cmd.Context(), page, limit, strings.TrimSpace(status), strings.TrimSpace(name))
			if err != nil {
				return err
			}
			items := p.Items
			if items == nil {
				items = []client.UploadTask{}
			}
			out := historyPage{
				Items: items, Total: p.Total, Page: page, Limit: limit,
				Status: strings.TrimSpace(status), Filename: strings.TrimSpace(name),
			}
			if err := env.Out.JSONLine(out); err != nil {
				return err
			}
			if len(items) == 0 {
				env.Out.Info("没有匹配的上传历史")
				return nil
			}
			th := env.Out.Theme()
			env.Out.Table(historyTable(items, th, env.Out.Wide()), "")
			pages := max((p.Total+limit-1)/limit, 1)
			foot := fmt.Sprintf("共 %d 条记录 · 第 %d/%d 页", p.Total, page, pages)
			if p.Total > page*limit {
				foot += fmt.Sprintf(" · 下一页：--page %d", page+1)
			}
			env.Out.Info(foot)
			return nil
		},
	}
	cmd.Flags().StringVar(&status, "status", "", "按状态子串筛选（如 success / failed）")
	cmd.Flags().StringVar(&name, "name", "", "按文件名子串筛选（不区分大小写）")
	cmd.Flags().IntVar(&page, "page", 1, "页码（从 1 开始）")
	cmd.Flags().IntVarP(&limit, "limit", "n", 30, "每页条数（上限 500）")
	_ = cmd.RegisterFlagCompletionFunc("status", func(_ *cobra.Command, _ []string, _ string) ([]string, cobra.ShellCompDirective) {
		return completions([2]string{"success", "上传成功"}, [2]string{"failed", "上传失败"})
	})
	return cmd
}

func historyTable(items []client.UploadTask, th theme.Theme, wide bool) theme.Table {
	nameMax, errMax := 32, 30
	if wide {
		nameMax, errMax = 60, 60
	}
	tb := theme.Table{Columns: []theme.Column{
		{Title: "时间"},
		{Title: "文件名", Max: nameMax},
		{Title: "状态"},
		{Title: "大小", Right: true},
		{Title: "耗时", Optional: true, Right: true, Max: 10},
		{Title: "路径", Optional: true, Max: 36},
		{Title: "说明 / 错误", Optional: true, Max: errMax},
	}}
	if wide {
		for i := range tb.Columns {
			tb.Columns[i].Optional = false
		}
	}
	for _, it := range items {
		dur := "-"
		if it.Duration > 0 {
			dur = FormatDurationSec(int64(it.Duration))
		}
		note := "-"
		if s := strings.TrimSpace(it.Error); s != "" {
			if strings.Contains(strings.ToLower(it.Status), "fail") {
				note = th.Paint(th.Danger(), s)
			} else {
				note = th.Paint(th.Muted(), s)
			}
		}
		tb.Rows = append(tb.Rows, []string{
			th.Paint(th.Muted(), shortLogTime(it.ID)),
			it.Filename,
			uploadStatusBadge(it.Status, th),
			FormatBytes(it.Size),
			dur,
			dashIfEmpty(it.Path),
			note,
		})
	}
	return tb
}
