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
