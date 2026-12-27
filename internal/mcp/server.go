// Package mcp 提供纯 Go 原生 Model Context Protocol (MCP) Streamable HTTP 服务端，
// 直接将 internal/aitools 的全部动作和只读状态资源暴露给外部 AI 客户端。
package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"upload/internal/aitools"
)

const (
	// ProtocolVersion 首选 MCP 协议版本（同时向后兼容 2024-11-05 客户端）。
	ProtocolVersion = "2025-03-26"
	ServerName      = "go-auto-uploader"
	ServerVersion   = "1.0.0"
)

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

// Server 将 aitools.Engine 适配为标准 MCP JSON-RPC 2.0 处理器。
type Server struct {
	engine *aitools.Engine
}

// NewServer 创建 MCP 协议处理器。
func NewServer(engine *aitools.Engine) *Server {
	return &Server{engine: engine}
}

// ServeHTTP 处理 Streamable HTTP MCP 请求（POST /mcp）。
// 调用前需由外层鉴权中间件验证令牌并注入 caller。
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request, caller aitools.Caller) {
	switch r.Method {
	case http.MethodGet:
		// 轻量探活 / 客户端探测 SSE 时返回明确提示（本服务端以无状态 Streamable JSON-RPC 为主）
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusMethodNotAllowed)
		_, _ = w.Write([]byte(`{"error":"请使用 POST /mcp 发送 JSON-RPC 2.0 请求"}`))
		return
	case http.MethodDelete:
		w.WriteHeader(http.StatusNoContent)
		return
	case http.MethodPost:
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}

	body, err := io.ReadAll(io.LimitReader(r.Body, 4<<20))
	if err != nil {
		writeRPC(w, http.StatusBadRequest, rpcResponse{
			JSONRPC: "2.0",
			Error:   &rpcError{Code: -32700, Message: "读取请求体失败: " + err.Error()},
		})
		return
	}
	trimmed := strings.TrimSpace(string(body))
	if trimmed == "" {
		writeRPC(w, http.StatusBadRequest, rpcResponse{
			JSONRPC: "2.0",
			Error:   &rpcError{Code: -32700, Message: "请求体为空"},
		})
		return
	}

	// 支持 JSON-RPC 批量请求数组
	if strings.HasPrefix(trimmed, "[") {
		var batch []rpcRequest
		if err := json.Unmarshal(body, &batch); err != nil {
			writeRPC(w, http.StatusBadRequest, rpcResponse{
				JSONRPC: "2.0",
				Error:   &rpcError{Code: -32700, Message: "JSON 批量解析失败: " + err.Error()},
			})
			return
		}
		if len(batch) == 0 {
			writeRPC(w, http.StatusBadRequest, rpcResponse{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &rpcError{Code: -32600, Message: "批量请求不能为空"}})
			return
		}
		responses := make([]rpcResponse, 0, len(batch))
		for _, req := range batch {
			if resp, hasResp := s.HandleMessage(r.Context(), req, caller); hasResp {
				responses = append(responses, resp)
			}
		}
		if len(responses) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(responses)
		return
	}

	var req rpcRequest
	if err := json.Unmarshal(body, &req); err != nil {
		writeRPC(w, http.StatusBadRequest, rpcResponse{
			JSONRPC: "2.0",
			Error:   &rpcError{Code: -32700, Message: "JSON 解析失败: " + err.Error()},
		})
		return
	}
	resp, hasResp := s.HandleMessage(r.Context(), req, caller)
	if !hasResp {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	writeRPC(w, http.StatusOK, resp)
}

// HandleRaw 供测试或 stdio 桥接处理单条 JSON-RPC 原文，返回响应字节（通知消息返回 nil）。
func (s *Server) HandleRaw(ctx context.Context, raw []byte, caller aitools.Caller) ([]byte, error) {
	var req rpcRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		b, _ := json.Marshal(rpcResponse{
			JSONRPC: "2.0",
			Error:   &rpcError{Code: -32700, Message: "JSON 解析失败: " + err.Error()},
		})
		return b, nil
	}
	resp, hasResp := s.HandleMessage(ctx, req, caller)
	if !hasResp {
		return nil, nil
	}
	return json.Marshal(resp)
}

func validRequestID(id json.RawMessage) bool {
	id = bytes.TrimSpace(id)
	if len(id) == 0 || !json.Valid(id) {
		return false
	}
	if id[0] == '"' {
		return true
	}
	if id[0] == '-' {
		id = id[1:]
	}
	return len(id) > 0 && bytes.IndexFunc(id, func(r rune) bool { return r < '0' || r > '9' }) < 0
}

// HandleMessage 路由单条 MCP JSON-RPC 2.0 消息。
func (s *Server) HandleMessage(ctx context.Context, req rpcRequest, caller aitools.Caller) (rpcResponse, bool) {
	// 只有真正的 MCP 通知允许无 ID。请求格式不合法时必须在进入业务层前返回。
	if req.JSONRPC == "2.0" && strings.HasPrefix(req.Method, "notifications/") && len(req.ID) == 0 {
		return rpcResponse{}, false
	}
	if req.JSONRPC != "2.0" || strings.TrimSpace(req.Method) == "" || strings.HasPrefix(req.Method, "notifications/") || !validRequestID(req.ID) {
		return rpcResponse{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &rpcError{Code: -32600, Message: "无效 MCP 请求，请提供 JSON-RPC 2.0 及字符串或整数 ID"}}, true
	}

	okResp := func(result any) (rpcResponse, bool) {
		return rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: result}, true
	}
	errResp := func(code int, msg string) (rpcResponse, bool) {
		return rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: code, Message: msg}}, true
	}

	switch req.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(req.Params, &p)
		ver := ProtocolVersion
		if p.ProtocolVersion == "2024-11-05" || p.ProtocolVersion == "2025-03-26" || p.ProtocolVersion == "2025-06-18" {
			ver = p.ProtocolVersion
		}
		return okResp(map[string]any{
			"protocolVersion": ver,
			"capabilities": map[string]any{
				"tools":     map[string]any{"listChanged": false},
				"resources": map[string]any{"subscribe": false, "listChanged": false},
			},
			"serverInfo": map[string]any{
				"name":    ServerName,
				"version": ServerVersion,
			},
			"instructions": "Go Auto Uploader 直播录制与归档系统全动作 MCP 接口。所有写接口均为 Patch 增量语义；操作单个主播可直接传 target 主播名/房间号自动模糊匹配；高危动作若返回 CONFIRMATION_REQUIRED，请先向用户复述影响清单，获确认后原样携带 confirm_token 重新调用。",
		})

	case "ping":
		return okResp(map[string]any{})

	case "tools/list":
		specs := s.engine.ListActions(caller.Scope)
		tools := make([]map[string]any, 0, len(specs))
		for _, sp := range specs {
			tools = append(tools, map[string]any{
				"name":        sp.Name,
				"description": fmt.Sprintf("[%s | %s] %s", sp.Title, sp.Risk, sp.Description),
				"inputSchema": sp.InputSchema,
				"annotations": map[string]any{
					"title":           sp.Title,
					"readOnlyHint":    sp.Risk == aitools.RiskRead,
					"destructiveHint": sp.Risk == aitools.RiskDestructive,
					"openWorldHint":   false,
				},
			})
		}
		return okResp(map[string]any{"tools": tools})

	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil || strings.TrimSpace(p.Name) == "" {
			return errResp(-32602, "缺少或非法的 tools/call 参数（需要 name 与 arguments）")
		}
		res, _ := s.engine.Invoke(ctx, caller, p.Name, p.Arguments, aitools.InvokeOptions{})
		content := buildMCPContent(res)
		return okResp(map[string]any{
			"content":           content,
			"isError":           !res.OK,
			"structuredContent": stripImagesForStructured(res),
		})

	case "resources/list":
		return okResp(map[string]any{
			"resources": []map[string]any{
				{
					"uri":         "uploader://health",
					"name":        "系统综合体检快照",
					"description": "实时聚合系统运行态、磁盘水位、Cookie 异常、报错主播、队列与近期错误日志",
					"mimeType":    "application/json",
				},
				{
					"uri":         "uploader://status",
					"name":        "系统运行状态",
					"description": "上传运行态、并发线程、限速、磁盘剩余与 FFmpeg 内存占用",
					"mimeType":    "application/json",
				},
				{
					"uri":         "uploader://anchors",
					"name":        "内置录制主播清单",
					"description": "当前全部监控主播精简状态列表",
					"mimeType":    "application/json",
				},
				{
					"uri":         "uploader://queue",
					"name":        "上传队列五维计数",
					"description": "等待/上传中/成功/失败/重试实时计数",
					"mimeType":    "application/json",
				},
			},
		})

	case "resources/read":
		var p struct {
			URI string `json:"uri"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil || p.URI == "" {
			return errResp(-32602, "缺少 resource uri")
		}
		actionMap := map[string]string{
			"uploader://health":  "system_health_check",
			"uploader://status":  "system_get_status",
			"uploader://anchors": "recorder_list_anchors",
			"uploader://queue":   "upload_get_queue",
		}
		act, ok := actionMap[p.URI]
		if !ok {
			return errResp(-32002, "未知资源 URI: "+p.URI)
		}
		res, _ := s.engine.Invoke(ctx, caller, act, json.RawMessage(`{"limit":200}`), aitools.InvokeOptions{})
		if !res.OK {
			return errResp(-32603, "资源读取失败: "+res.Message)
		}
		raw, err := json.MarshalIndent(res.Data, "", "  ")
		if err != nil {
			return errResp(-32603, "资源响应编码失败")
		}
		return okResp(map[string]any{
			"contents": []map[string]any{{
				"uri":      p.URI,
				"mimeType": "application/json",
				"text":     string(raw),
			}},
		})

	default:
		return errResp(-32601, "不支持的 MCP 方法: "+req.Method)
	}
}

func buildMCPContent(res *aitools.ActionResult) []map[string]any {
	blocks := make([]map[string]any, 0, 1+len(res.Images))
	// 文本块包含脱掉巨型 Base64 的结构化 JSON，避免把图片 Base64 重复塞进文本上下文
	clean := stripImagesForStructured(res)
	payload, _ := json.MarshalIndent(clean, "", "  ")
	blocks = append(blocks, map[string]any{
		"type": "text",
		"text": string(payload),
	})
	for _, img := range res.Images {
		blocks = append(blocks, map[string]any{
			"type":     "image",
			"data":     img.DataBase64,
			"mimeType": img.MimeType,
		})
	}
	return blocks
}

func stripImagesForStructured(res *aitools.ActionResult) *aitools.ActionResult {
	if res == nil || len(res.Images) == 0 {
		return res
	}
	cp := *res
	cp.Images = nil
	return &cp
}

func writeRPC(w http.ResponseWriter, status int, resp rpcResponse) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(resp)
}
