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
	"upload/internal/logx"
)

// logWatchMax 实时跟踪时最多保留的条数（按显示需要取尾部）。
const logWatchMax = 1000

// logPage logs 的 --json 输出。
type logPage struct {
	Items   []logx.Entry `json:"items"`
	Total   int          `json:"total"`
	Page    int          `json:"page"`
	Limit   int          `json:"limit"`
	Level   string       `json:"level,omitempty"`
	Keyword string       `json:"keyword,omitempty"`
}

func newLogsCmd() *cobra.Command {
	var (
		follow      bool
		level       string
		grep        string
		limit, page int
	)
	cmd := &cobra.Command{
		Use:     "logs",
		Aliases: []string{"log"},
		Short:   "查看运行日志；-f 实时跟踪新日志",
		Long: "查看服务端运行日志。服务端按「最新在前」分页，这里把一页内的日志按时间正序打印，读起来像 tail。\n" +
			"  ucli logs --level error --grep OpenList -n 100\n" +
			"  ucli logs -f --level warn",
		Args: noArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			normalized, err := client.NormalizeLevel(level)
			if err != nil {
				return err
			}
			if page < 1 {
				return errors.New("--page 必须大于 0")
			}
			c, err := env.Client()
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			if follow {
				if page != 1 {
					return errors.New("-f 只跟踪最新日志，不能与 --page 同时使用")
				}
				return runWatch(ctx, c, logWatchSpec(c, normalized, grep, limit))
			}

			p, err := c.Logs(ctx, page, limit, normalized, grep)
			if err != nil {
				return err
			}
			out := logPage{Items: p.Items, Total: p.Total, Page: page, Limit: limit, Level: normalized, Keyword: grep}
			if out.Items == nil {
				out.Items = []logx.Entry{}
			}
			if err := env.Out.JSONLine(out); err != nil {
				return err
			}

			th := env.Out.Theme()
			if len(p.Items) == 0 {
				env.Out.Info("没有匹配的日志")
				return nil
			}
			var b strings.Builder
			for i := len(p.Items) - 1; i >= 0; i-- {
				b.WriteString(formatLogLine(th, p.Items[i]))
				b.WriteString("\n")
			}
			env.Out.Print(b.String())
			foot := fmt.Sprintf("共 %d 条匹配 · 第 %d/%d 页", p.Total, page, max((p.Total+limit-1)/limit, 1))
			if p.Total > page*limit {
				foot += fmt.Sprintf(" · 看更早的：--page %d", page+1)
			}
			env.Out.Info(foot)
			return nil
		},
	}
	cmd.Flags().BoolVarP(&follow, "follow", "f", false, "实时跟踪新日志（类 tail -f，q / Ctrl+C 退出）")
	cmd.Flags().StringVar(&level, "level", "", "按级别过滤：info / warn / error")
	cmd.Flags().StringVar(&grep, "grep", "", "关键词过滤（不区分大小写，匹配日志正文）")
	cmd.Flags().IntVarP(&limit, "limit", "n", 50, "最多显示的条数（上限 500）")
	cmd.Flags().IntVar(&page, "page", 1, "页码（服务端按最新在前分页，1 是最新一页）")
	cmd.AddCommand(newLogsExportCmd())
	return cmd
}

func newLogsExportCmd() *cobra.Command {
	var (
		outPath string
		limit   int
		level   string
		grep    string
	)
	cmd := &cobra.Command{
		Use:   "export",
		Short: "导出运行日志到本地文件（自动解密加密日志）",
		Long: "从服务端下载运行日志并落盘。开启通信加密时自动解密裸 Base64 密文。\n" +
			"  ucli logs export --out ./app.log --limit 2000 --level error",
		Args:              noArgs,
		ValidArgsFunction: cobra.NoFileCompletions,
		RunE: func(cmd *cobra.Command, args []string) error {
			normalized, err := client.NormalizeLevel(level)
			if err != nil {
				return err
			}
			if limit < 0 {
				return errors.New("--limit 不能为负数（0 表示导出全部）")
			}
			c, err := env.Client()
			if err != nil {
				return err
			}
			data, err := c.LogsExport(cmd.Context(), limit, normalized, grep)
			if err != nil {
				return err
			}
			dst := strings.TrimSpace(outPath)
			if dst == "" {
				dst = fmt.Sprintf("system_logs_%s.txt", time.Now().Format("20060102-150405"))
			}
			if err := writeBinaryFile(dst, data); err != nil {
				return err
			}
			lines := 0
			if trimmed := strings.TrimRight(string(data), "\r\n"); trimmed != "" {
				lines = strings.Count(trimmed, "\n") + 1
			}
			env.Out.Done(fmt.Sprintf("已导出 %d 行日志到 %s（%s）", lines, dst, FormatBytes(int64(len(data)))),
				map[string]any{"path": dst, "bytes": len(data), "lines": lines})
			return nil
		},
	}
	cmd.Flags().StringVar(&outPath, "out", "", "输出文件路径（默认 system_logs_<时间戳>.txt）")
	cmd.Flags().IntVarP(&limit, "limit", "n", 0, "最多导出最近 N 条（0 = 全部）")
	cmd.Flags().StringVar(&level, "level", "", "按级别过滤：info / warn / error")
	cmd.Flags().StringVar(&grep, "grep", "", "关键词过滤（不区分大小写）")
	return cmd
}

// logSnap 实时日志的快照：按时间正序的日志尾部。
type logSnap struct {
	lines []logx.Entry
	at    time.Time
}

// logWatchSpec 实时日志：先取最近 limit 条作为底，之后每条 newLog 推送追加一行。
func logWatchSpec(c *client.Client, level, keyword string, initial int) watchSpec {
	// 与服务端的历史查询保持同一套过滤规则：级别相等、正文包含关键词（不区分大小写）。
	kw := strings.ToLower(keyword)
	match := func(e logx.Entry) bool {
		return (level == "" || e.Level == level) && (kw == "" || strings.Contains(strings.ToLower(e.Message), kw))
	}
	return watchSpec{
		Title: "运行日志",
		Fetch: func(ctx context.Context) (any, error) {
			tail, err := c.LogTail(ctx, initial, level, keyword)
			if err != nil {
				return nil, err
			}
			return &logSnap{lines: tail, at: time.Now()}, nil
		},
		Apply: func(ev client.Event, snap any) (any, bool) {
			cur, ok := snap.(*logSnap)
			if !ok || ev.Type != "newLog" {
				return snap, false
			}
			var e logx.Entry
			if err := json.Unmarshal(ev.Payload, &e); err != nil || !match(e) {
				return snap, false
			}
			next := &logSnap{lines: append(append([]logx.Entry(nil), cur.lines...), e), at: time.Now()}
			if len(next.lines) > logWatchMax {
				next.lines = next.lines[len(next.lines)-logWatchMax:]
			}
			return next, true
		},
		// --json 模式只输出新增的条目：以上一份快照的最后一条为锚点，输出其后的全部。
		Delta: func(prev, cur any) []any {
			c := cur.(*logSnap)
			if len(c.lines) == 0 {
				return nil
			}
			rest := c.lines
			if p, ok := prev.(*logSnap); ok && len(p.lines) > 0 {
				rest = nil
				last := p.lines[len(p.lines)-1]
				for i := len(c.lines) - 1; i >= 0; i-- {
					if c.lines[i] == last {
						rest = c.lines[i+1:]
						break
					}
				}
				if rest == nil {
					// 锚点已滚出缓冲，无法判断哪些是新的，整份输出。
					rest = c.lines
				}
			}
			out := make([]any, len(rest))
			for i := range rest {
				out[i] = rest[i]
			}
			return out
		},
		Render: func(snap any, th theme.Theme, _, height int) string {
			s := snap.(*logSnap)
			lines := s.lines
			// 视图高度有限时只留最新的那些行。
			if height > 0 && len(lines) > height {
				lines = lines[len(lines)-height:]
			}
			out := make([]string, len(lines))
			for i, e := range lines {
				out[i] = formatLogLine(th, e)
			}
			return strings.Join(out, "\n")
		},
	}
}

// formatLogLine 渲染单条日志（见 docs/cli-implementation-guide.md §2.4）：
//
//	error → 灰色时间 + 红色 [ERR] 标签 + 亮红正文
//	warn  → 灰色时间 + 橙色 [WRN] 标签 + 正文
//	info  → 灰色时间 + 彩色模块标签（如 [BUILTIN]）+ 正文
//
// 多行消息的续行按时间戳宽度缩进，不会和下一行日志的开头混在一起。
func formatLogLine(th theme.Theme, e logx.Entry) string {
	msg := strings.TrimRight(e.Message, " \t\r\n")
	if th.ASCII {
		msg = theme.StripEmoji(msg)
	}
	stamp := shortLogTime(e.Time)
	msg = strings.ReplaceAll(msg, "\n", "\n"+strings.Repeat(" ", theme.Width(stamp)+1))
	if detail := strings.TrimSpace(e.Error); detail != "" {
		msg += "  " + th.Paint(th.Danger(), detail)
	}
	timePart := th.Paint(th.Muted(), stamp)
	switch e.Level {
	case "error":
		return timePart + " " + th.PaintBold(th.Danger(), "[ERR]") + " " + th.Paint(th.Danger(), msg)
	case "warn":
		return timePart + " " + th.PaintBold(th.Warning(), "[WRN]") + " " + msg
	}
	if tag, rest, ok := splitLogTag(msg); ok {
		return timePart + " " + th.PaintBold(th.ModuleColor(tag), "["+tag+"]") + " " + rest
	}
	return timePart + " " + msg
}

// shortLogTime 去掉时间戳里的年份（2026-12-12 21:00:01 → 12-12 21:00:01），给正文多留几列。
func shortLogTime(t string) string {
	t = strings.TrimSpace(t)
	if len(t) >= 11 && t[4] == '-' {
		return t[5:]
	}
	return t
}

// splitLogTag 拆出日志正文开头的模块标签（如 [BUILTIN]）；没有标签时 ok 为 false。
// 标签只允许大写字母、数字、- 与 _，避免把正文里的普通方括号误当成标签。
func splitLogTag(msg string) (tag, rest string, ok bool) {
	if !strings.HasPrefix(msg, "[") {
		return "", msg, false
	}
	end := strings.Index(msg, "]")
	if end < 2 {
		return "", msg, false
	}
	tag = msg[1:end]
	for _, r := range tag {
		if !(r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
			return "", msg, false
		}
	}
	return tag, strings.TrimLeft(msg[end+1:], " "), true
}
