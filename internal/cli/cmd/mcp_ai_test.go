package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestServeMCPStdio(t *testing.T) {
	input := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize"}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"ping"}`,
	}, "\n") + "\n"

	var out, errOut bytes.Buffer
	err := serveMCPStdio(context.Background(), strings.NewReader(input), &out, &errOut, func(_ context.Context, payload []byte) ([]byte, int, error) {
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
		}
		_ = json.Unmarshal(payload, &req)
		if strings.HasPrefix(req.Method, "notifications/") {
			return nil, http.StatusAccepted, nil
		}
		b, _ := json.MarshalIndent(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": map[string]any{"ok": true}}, "", "  ")
		return b, http.StatusOK, nil
	})
	if err != nil {
		t.Fatalf("serveMCPStdio failed: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("expected 2 NDJSON response lines (notification skipped), got %d:\n%s", len(lines), out.String())
	}
	for i, l := range lines {
		var m map[string]any
		if err := json.Unmarshal([]byte(l), &m); err != nil {
			t.Fatalf("line %d invalid json: %v (%s)", i, err, l)
		}
	}
}

func TestAICommandsRegistered(t *testing.T) {
	root := NewRoot()
	foundAI, foundMCP := false, false
	for _, c := range root.Commands() {
		if c.Name() == "ai" {
			foundAI = true
		}
		if c.Name() == "mcp" {
			foundMCP = true
		}
	}
	if !foundAI || !foundMCP {
		t.Fatalf("expected ai and mcp commands registered, got ai=%v mcp=%v", foundAI, foundMCP)
	}
}

// 覆盖审查项 #15：空 502、HTML 网关错误页、ID 不匹配必须转为与原请求关联的 JSON-RPC 错误；带空白的合法 JSON 正常压缩输出。
func TestServeMCPStdioProxyErrorsAndValidation(t *testing.T) {
	input := strings.Join([]string{
		`{"jsonrpc":"2.0","id":10,"method":"ping"}`,
		`{"jsonrpc":"2.0","id":"req-html","method":"ping"}`,
		`{"jsonrpc":"2.0","id":11,"method":"ping"}`,
		`{"jsonrpc":"2.0","id":12,"method":"ping"}`,
	}, "\n") + "\n"

	var out, errOut bytes.Buffer
	callIdx := 0
	err := serveMCPStdio(context.Background(), strings.NewReader(input), &out, &errOut, func(_ context.Context, _ []byte) ([]byte, int, error) {
		callIdx++
		switch callIdx {
		case 1:
			// 空响应体的 502（代理网关异常）
			return nil, http.StatusBadGateway, nil
		case 2:
			// HTML 错误页，严禁原样写入 stdout
			return []byte("<html><body>502 Bad Gateway</body></html>"), http.StatusBadGateway, nil
		case 3:
			// ID 不匹配的响应
			return []byte(`{"jsonrpc":"2.0","id":999,"result":{"ok":true}}`), http.StatusOK, nil
		default:
			// 带空白的合法 JSON-RPC 2.0 响应
			return []byte("{\n  \"jsonrpc\": \"2.0\",\n  \"id\": 12,\n  \"result\":   { \"ok\": true }\n}"), http.StatusOK, nil
		}
	})
	if err != nil {
		t.Fatalf("serveMCPStdio failed: %v", err)
	}
	if strings.Contains(out.String(), "<html") {
		t.Fatalf("raw HTML leaked to stdout: %s", out.String())
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 4 {
		t.Fatalf("expected 4 NDJSON lines, got %d:\n%s", len(lines), out.String())
	}
	type rpcLine struct {
		JSONRPC string          `json:"jsonrpc"`
		ID      json.RawMessage `json:"id"`
		Result  json.RawMessage `json:"result"`
		Error   *struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	wantIDs := []string{"10", `"req-html"`, "11", "12"}
	for i, l := range lines {
		var r rpcLine
		if err := json.Unmarshal([]byte(l), &r); err != nil {
			t.Fatalf("line %d invalid JSON: %v (%s)", i, err, l)
		}
		if r.JSONRPC != "2.0" || string(bytes.TrimSpace(r.ID)) != wantIDs[i] {
			t.Fatalf("line %d unexpected envelope: %s", i, l)
		}
		if i < 3 {
			if r.Error == nil || r.Error.Code != -32001 {
				t.Fatalf("line %d expected -32001 JSON-RPC error, got %s", i, l)
			}
		} else {
			if r.Error != nil || len(r.Result) == 0 {
				t.Fatalf("line %d expected valid result, got %s", i, l)
			}
		}
	}
}
