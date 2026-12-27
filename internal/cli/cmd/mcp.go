package cmd

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"

	"github.com/spf13/cobra"
)

// newMCPCmd 启动标准 MCP stdio 桥接服务器：逐行从 stdin 读取 JSON-RPC 2.0 报文，
// 转发至远程/本机 uploader 的 POST /mcp，并将响应逐行写回 stdout（所有诊断走 stderr）。
func newMCPCmd() *cobra.Command {
	var apiKey string
	cmd := &cobra.Command{
		Use:   "mcp",
		Short: "以标准 stdio 模式运行 MCP 桥接服务端（对接本地 AI 客户端）",
		Long: "把远程或本机的 uploader MCP 接口以标准 stdio 形式暴露给 Claude Desktop、Cursor、Codex、Antigravity 等仅支持本地命令行的 AI 客户端。\n" +
			"默认复用当前激活的 ucli Profile（或 -p / -s 指定的服务端）；可通过 --api-key 或环境变量 UPLOADER_AI_KEY 指定独立 AI API Key。",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cli, err := env.Client()
			if err != nil {
				return err
			}
			key := strings.TrimSpace(apiKey)
			if key == "" {
				key = strings.TrimSpace(os.Getenv("UPLOADER_AI_KEY"))
			}
			if key != "" {
				cli.SetToken(key)
			}
			if cli.Token == "" {
				return fmt.Errorf("未检测到可用凭据：请先执行 ucli login，或通过 --api-key / UPLOADER_AI_KEY 指定 AI API Key")
			}
			return serveMCPStdio(cmd.Context(), os.Stdin, stdout, stderr, cli.MCPForward)
		},
	}
	cmd.Flags().StringVar(&apiKey, "api-key", "", "可选：显式指定 AI API Key (uai_...)，缺省读 UPLOADER_AI_KEY 或当前 Profile 令牌")
	return cmd
}

func serveMCPStdio(
	ctx context.Context,
	in io.Reader,
	out, errOut io.Writer,
	forward func(context.Context, []byte) ([]byte, int, error),
) error {
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 64*1024), 4<<20)

	for scanner.Scan() {
		if ctx.Err() != nil {
			return nil
		}
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		respBody, status, err := forward(ctx, line)
		if err != nil {
			writeStdioRPCError(out, line, -32000, "转发到远程 MCP 服务失败: "+err.Error())
			if errOut != nil {
				_, _ = fmt.Fprintf(errOut, "[ucli mcp] forward error: %v\n", err)
			}
			continue
		}
		// 通知类消息服务端回 202 Accepted 或空响应体，stdio 不应输出任何行
		if status == http.StatusAccepted || len(bytes.TrimSpace(respBody)) == 0 {
			continue
		}
		if status >= 400 && !looksLikeJSONRPC(respBody) {
			writeStdioRPCError(out, line, -32001, fmt.Sprintf("MCP 服务端返回 HTTP %d: %s", status, strings.TrimSpace(string(respBody))))
			continue
		}
		// 规范化为单行 NDJSON 写到 stdout，防止多行换行破坏 stdio 帧定界
		var compact bytes.Buffer
		if json.Compact(&compact, respBody) == nil {
			_, _ = out.Write(append(compact.Bytes(), '\n'))
		} else {
			_, _ = out.Write(append(bytes.TrimSpace(respBody), '\n'))
		}
	}
	if err := scanner.Err(); err != nil && ctx.Err() == nil {
		return err
	}
	return nil
}

func looksLikeJSONRPC(b []byte) bool {
	var m map[string]any
	if json.Unmarshal(b, &m) != nil {
		return false
	}
	_, ok := m["jsonrpc"]
	return ok
}

func writeStdioRPCError(out io.Writer, rawReq []byte, code int, msg string) {
	var req struct {
		ID json.RawMessage `json:"id"`
	}
	_ = json.Unmarshal(rawReq, &req)
	if len(req.ID) == 0 || string(req.ID) == "null" {
		return
	}
	b, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      req.ID,
		"error":   map[string]any{"code": code, "message": msg},
	})
	_, _ = out.Write(append(b, '\n'))
}
