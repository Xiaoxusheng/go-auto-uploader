package cmd

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"upload/internal/cli/client"
	"upload/internal/cli/theme"
)

func newAICmd() *cobra.Command {
	aiCmd := &cobra.Command{
		Use:   "ai",
		Short: "直接调用或管理 uploader 全动作 AI 接口（适合终端 Agent 与运维脚本）",
		Long: "与原生 MCP / OpenAPI REST 共享同一套全覆盖 Action 注册表。\n" +
			"支持查看全部动作与 Schema、直接执行任意动作（支持 --dry-run 与 --json）、管理 AI API Key、查看审计日志与撤销写操作。",
	}
	aiCmd.AddCommand(
		newAIListCmd(),
		newAISchemaCmd(),
		newAIRunCmd(),
		newAIKeysCmd(),
		newAIAuditCmd(),
		newAIUndoCmd(),
	)
	return aiCmd
}

func resolveAIClient(apiKey string) (*client.Client, error) {
	cli, err := env.Client()
	if err != nil {
		return nil, err
	}
	k := strings.TrimSpace(apiKey)
	if k == "" {
		k = strings.TrimSpace(os.Getenv("UPLOADER_AI_KEY"))
	}
	if k != "" {
		cli.SetToken(k)
	}
	return cli, nil
}

func emitPrettyJSON(v any) error {
	return env.Out.Emit(v, func(_ theme.Theme, _ int) string {
		b, _ := json.MarshalIndent(v, "", "  ")
		return string(b)
	})
}

func newAIListCmd() *cobra.Command {
	var domain, apiKey string
	cmd := &cobra.Command{
		Use:   "list",
		Short: "列出当前权限可用的全部 AI Action",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cli, err := resolveAIClient(apiKey)
			if err != nil {
				return err
			}
			resp, err := cli.AIActions(cmd.Context())
			if err != nil {
				return err
			}
			filtered := make([]client.AIActionSpec, 0, len(resp.Actions))
			for _, a := range resp.Actions {
				if domain != "" && !strings.EqualFold(a.Domain, domain) {
					continue
				}
				filtered = append(filtered, a)
			}
			payload := map[string]any{
				"scope":   resp.Scope,
				"count":   len(filtered),
				"actions": filtered,
			}
			return env.Out.Emit(payload, func(th theme.Theme, w int) string {
				tb := theme.Table{Columns: []theme.Column{
					{Title: "Action 名称", Min: 20},
					{Title: "领域", Min: 8},
					{Title: "权限", Min: 6},
					{Title: "风险", Min: 8},
					{Title: "功能说明", Max: 44},
				}}
				for _, a := range filtered {
					tb.Rows = append(tb.Rows, []string{a.Name, a.Domain, a.Scope, a.Risk, a.Title})
				}
				header := th.PaintBold(th.Primary(), fmt.Sprintf("AI 全动作接口清单（权限：%s · 共 %d 个）", resp.Scope, len(filtered)))
				return header + "\n" + tb.Render(th, w)
			})
		},
	}
	cmd.Flags().StringVar(&domain, "domain", "", "按业务域过滤（system/upload/recorder/recorder_config/files/highlight/pose/external/config/logs/audit/bilibili）")
	cmd.Flags().StringVar(&apiKey, "api-key", "", "可选 AI API Key")
	return cmd
}

func newAISchemaCmd() *cobra.Command {
	var apiKey string
	cmd := &cobra.Command{
		Use:   "schema <action>",
		Short: "查看单个 AI Action 的完整参数 JSON Schema",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cli, err := resolveAIClient(apiKey)
			if err != nil {
				return err
			}
			resp, err := cli.AIActions(cmd.Context())
			if err != nil {
				return err
			}
			for _, a := range resp.Actions {
				if a.Name == args[0] {
					return emitPrettyJSON(a)
				}
			}
			return fmt.Errorf("未找到 Action %q（请运行 ucli ai list 查看全部可用名称）", args[0])
		},
	}
	cmd.Flags().StringVar(&apiKey, "api-key", "", "可选 AI API Key")
	return cmd
}

func newAIRunCmd() *cobra.Command {
	var (
		dataStr      string
		dataFile     string
		dryRun       bool
		confirmToken string
		apiKey       string
	)
	cmd := &cobra.Command{
		Use:   "run <action>",
		Short: "调用任意一个 AI Action（支持 --data JSON、--dry-run 与 -y 自动确认）",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cli, err := resolveAIClient(apiKey)
			if err != nil {
				return err
			}
			var body []byte
			switch {
			case dataFile != "":
				if dataFile == "-" {
					body, err = io.ReadAll(os.Stdin)
				} else {
					body, err = os.ReadFile(dataFile)
				}
				if err != nil {
					return fmt.Errorf("读取参数文件失败: %w", err)
				}
			case strings.TrimSpace(dataStr) != "":
				body = []byte(dataStr)
			default:
				body = []byte("{}")
			}
			if !json.Valid(body) {
				return fmt.Errorf("传入的参数不是合法 JSON")
			}

			res, _, err := cli.AIInvoke(cmd.Context(), args[0], body, dryRun, confirmToken, env.Yes)
			if err != nil {
				return err
			}
			// 交互式终端收到 CONFIRMATION_REQUIRED 时，原地询问是否确认并自动带上 confirm_token 完成二次提交
			if !res.OK && res.ErrorCode == "CONFIRMATION_REQUIRED" && res.ConfirmToken != "" && !env.Out.JSON() && env.Interactive {
				env.Out.Warn(res.Message)
				ok, perr := env.Confirm("是否确认执行上述高危操作？")
				if perr != nil {
					return perr
				}
				if !ok {
					return errAborted
				}
				res, _, err = cli.AIInvoke(cmd.Context(), args[0], body, false, res.ConfirmToken, false)
				if err != nil {
					return err
				}
			}
			if env.Out.JSON() {
				if err := emitPrettyJSON(res); err != nil {
					return err
				}
				if !res.OK {
					return fmt.Errorf("%s: %s", res.ErrorCode, res.Message)
				}
				return nil
			}
			if !res.OK {
				env.Out.Fail(fmt.Sprintf("[%s] %s", res.ErrorCode, res.Message))
				if res.Hint != "" {
					env.Out.Info("提示：" + res.Hint)
				}
				if res.ConfirmToken != "" {
					env.Out.Info("确认码：" + res.ConfirmToken)
				}
				return fmt.Errorf("%s", res.Message)
			}
			env.Out.OK(res.Summary)
			if res.Data != nil {
				pretty, _ := json.MarshalIndent(res.Data, "", "  ")
				env.Out.Println(string(pretty))
			}
			return nil
		},
	}
	cmd.Flags().StringVarP(&dataStr, "data", "d", "", "JSON 参数字符串，例如 '{\"target\":\"小圆\",\"action\":\"pause\"}'")
	cmd.Flags().StringVarP(&dataFile, "file", "f", "", "从 JSON 文件读取参数（传 - 表示从 stdin 读取）")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "仅预演影响范围而不实际执行")
	cmd.Flags().StringVar(&confirmToken, "confirm-token", "", "高危动作二阶段确认码")
	cmd.Flags().StringVar(&apiKey, "api-key", "", "可选 AI API Key")
	return cmd
}

func newAIKeysCmd() *cobra.Command {
	keysCmd := &cobra.Command{
		Use:   "keys",
		Short: "管理外部 AI 访问令牌（签发 / 列表 / 吊销）",
	}

	listCmd := &cobra.Command{
		Use:   "list",
		Short: "查看所有已签发的 AI API Key",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cli, err := env.Client()
			if err != nil {
				return err
			}
			list, err := cli.AIKeysList(cmd.Context())
			if err != nil {
				return err
			}
			return env.Out.Emit(list, func(th theme.Theme, w int) string {
				if len(list) == 0 {
					return "尚未签发任何 AI API Key，可用 ucli ai keys create --name <名称> 创建。"
				}
				tb := theme.Table{Columns: []theme.Column{
					{Title: "ID", Min: 14},
					{Title: "名称", Max: 24},
					{Title: "前缀", Min: 12},
					{Title: "权限", Min: 7},
					{Title: "高危确认", Min: 6},
					{Title: "状态", Min: 4},
				}}
				for _, k := range list {
					st := "启用"
					if !k.Enabled {
						st = "禁用"
					}
					cf := "开启"
					if !k.RequireConfirmForDestructive {
						cf = "免确认"
					}
					tb.Rows = append(tb.Rows, []string{k.ID, k.Name, k.KeyPrefix, k.Scope, cf, st})
				}
				return tb.Render(th, w)
			})
		},
	}

	var name, scope string
	var noConfirm bool
	var rateLimit, expiresDays int
	createCmd := &cobra.Command{
		Use:   "create",
		Short: "签发一把新的 AI API Key（明文仅展示一次）",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if strings.TrimSpace(name) == "" {
				return fmt.Errorf("必须通过 --name 指定 Key 名称")
			}
			cli, err := env.Client()
			if err != nil {
				return err
			}
			out, err := cli.AIKeyCreate(cmd.Context(), name, scope, !noConfirm, rateLimit, expiresDays)
			if err != nil {
				return err
			}
			if env.Out.JSON() {
				return emitPrettyJSON(out)
			}
			env.Out.OK(fmt.Sprintf("已签发 AI API Key：%s（ID=%s, Scope=%s）", out.Key.Name, out.Key.ID, out.Key.Scope))
			env.Out.Warn("明文密钥仅本次展示，请立刻妥善保存：")
			env.Out.Println(out.PlaintextKey)
			return nil
		},
	}
	createCmd.Flags().StringVar(&name, "name", "", "Key 备注名（必填，例如 antigravity-laptop）")
	createCmd.Flags().StringVar(&scope, "scope", "operate", "权限级别：read / operate / admin")
	createCmd.Flags().BoolVar(&noConfirm, "no-confirm", false, "关闭高危动作两阶段确认闸（免确认直接执行）")
	createCmd.Flags().IntVar(&rateLimit, "rate-limit", 120, "每分钟最大请求数")
	createCmd.Flags().IntVar(&expiresDays, "expires-days", 0, "有效天数（0 = 永不过期）")

	revokeCmd := &cobra.Command{
		Use:   "revoke <key-id>",
		Short: "吊销并删除指定的 AI API Key",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cli, err := env.Client()
			if err != nil {
				return err
			}
			if err := cli.AIKeyDelete(cmd.Context(), args[0]); err != nil {
				return err
			}
			env.Out.Done("已吊销 AI API Key: "+args[0], map[string]any{"deleted": args[0]})
			return nil
		},
	}

	keysCmd.AddCommand(listCmd, createCmd, revokeCmd)
	return keysCmd
}

func newAIAuditCmd() *cobra.Command {
	var limit int
	var actionFilter string
	var onlyErrors bool
	cmd := &cobra.Command{
		Use:   "audit",
		Short: "查看近期 AI 接口调用审计流水",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cli, err := env.Client()
			if err != nil {
				return err
			}
			resp, err := cli.AIAudit(cmd.Context(), limit, actionFilter, onlyErrors)
			if err != nil {
				return err
			}
			return env.Out.Emit(resp, func(th theme.Theme, w int) string {
				if len(resp.Entries) == 0 {
					return "暂无匹配的 AI 调用审计记录。"
				}
				tb := theme.Table{Columns: []theme.Column{
					{Title: "时间", Max: 19},
					{Title: "来源", Min: 4},
					{Title: "Key", Max: 16},
					{Title: "Action", Max: 26},
					{Title: "结果", Min: 6},
					{Title: "摘要", Optional: true, Max: 36},
				}}
				for _, e := range resp.Entries {
					res := "OK"
					if !e.OK {
						res = e.ErrorCode
					}
					tb.Rows = append(tb.Rows, []string{e.Time, e.Source, e.KeyName, e.Action, res, e.Summary})
				}
				return tb.Render(th, w)
			})
		},
	}
	cmd.Flags().IntVarP(&limit, "limit", "n", 30, "返回条数")
	cmd.Flags().StringVar(&actionFilter, "action", "", "按 Action 名称过滤")
	cmd.Flags().BoolVar(&onlyErrors, "errors", false, "仅看失败/拦截记录")
	return cmd
}

func newAIUndoCmd() *cobra.Command {
	var auditID string
	var dryRun bool
	cmd := &cobra.Command{
		Use:   "undo",
		Short: "撤销 AI 最近一次对配置或名单的写操作",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cli, err := env.Client()
			if err != nil {
				return err
			}
			body, _ := json.Marshal(map[string]string{"audit_id": auditID})
			res, _, err := cli.AIInvoke(cmd.Context(), "ai_undo_last_write", body, dryRun, "", env.Yes)
			if err != nil {
				return err
			}
			if env.Out.JSON() {
				return emitPrettyJSON(res)
			}
			if !res.OK {
				return fmt.Errorf("%s: %s", res.ErrorCode, res.Message)
			}
			env.Out.OK(res.Summary)
			return nil
		},
	}
	cmd.Flags().StringVar(&auditID, "audit-id", "", "可选：指定要恢复的快照 audit_id")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "仅预览将要回滚哪一步")
	return cmd
}
