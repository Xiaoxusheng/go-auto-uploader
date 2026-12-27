package cmd

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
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
		// 仅通知允许无输出。代理错误、空响应、ID 不匹配均返回与原请求关联的错误。
		var req struct{ ID json.RawMessage }
		if json.Unmarshal(line, &req) != nil || len(req.ID) == 0 || string(req.ID) == "null" {
			continue
		}
		if !validStdioReply(respBody, req.ID) {
			writeStdioRPCError(out, line, -32001, fmt.Sprintf("MCP 服务端未返回有效的 JSON-RPC 响应 (HTTP %d)", status))
			continue
		}
		var compact bytes.Buffer
		if err := json.Compact(&compact, respBody); err != nil {
			return err
		}
		if _, err := out.Write(append(compact.Bytes(), '\n')); err != nil {
			return err
		}
	}
	if err := scanner.Err(); err != nil && ctx.Err() == nil {
		return err
	}
	return nil
}

func validStdioReply(b, id json.RawMessage) bool {
	var m struct {
		JSONRPC string
		ID      json.RawMessage
		Result  json.RawMessage
		Error   json.RawMessage
	}
	if json.Unmarshal(b, &m) != nil || m.JSONRPC != "2.0" || (len(m.Result) == 0) == (len(m.Error) == 0) {
		return false
	}
	gotID := bytes.TrimSpace(m.ID)
	wantID := bytes.TrimSpace(id)
	if !bytes.Equal(gotID, wantID) {
		var got, want string
		if string(gotID) == "null" || json.Unmarshal(gotID, &got) != nil || json.Unmarshal(wantID, &want) != nil || got != want {
			return false
		}
	}
	if len(m.Error) > 0 {
		var rpcErr struct {
			Code    *int
			Message *string
		}
		return json.Unmarshal(m.Error, &rpcErr) == nil && rpcErr.Code != nil && rpcErr.Message != nil
	}
	res := bytes.TrimSpace(m.Result)
	return len(res) > 0 && res[0] == '{'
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
