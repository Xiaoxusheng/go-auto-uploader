package mcp

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"upload/internal/aitools"
	"upload/internal/config"
)

func setupMCPTestServer(t *testing.T) (*Server, *config.Store, aitools.Caller) {
	t.Helper()
	tmpDir := t.TempDir()
	store := config.NewStore(filepath.Join(tmpDir, "config.json"))
	c := config.Default(config.CLI{Dirs: tmpDir, Workers: 3, DayRate: 20, NightRate: 80})
	c.DataDir = filepath.Join(tmpDir, "data")
	if err := store.UpdateAndSave(func(dst *config.Config) { *dst = c }); err != nil {
		t.Fatalf("init store: %v", err)
	}
	eng := aitools.NewEngine(store, aitools.Deps{})
	srv := NewServer(eng)
	caller := aitools.Caller{
		KeyID:                        "key_test",
		KeyName:                      "mcp-test",
		Scope:                        aitools.ScopeAdmin,
		Source:                       "mcp",
		RequireConfirmForDestructive: true,
	}
	return srv, store, caller
}

// 覆盖审查项 #07：缺少 ID、null ID、非整数/字符串 ID、带 ID 的通知与空批量均不得执行写动作。
func TestMCPRejectsMissingOrInvalidIDWithoutExecutingWrites(t *testing.T) {
	srv, store, caller := setupMCPTestServer(t)

	invalidPayloads := []struct {
		name       string
		body       string
		wantStatus int
	}{
		{
			name:       "missing_id_write_call",
			body:       `{"jsonrpc":"2.0","method":"tools/call","params":{"name":"config_patch_global","arguments":{"day_rate":11}}}`,
			wantStatus: http.StatusOK,
		},
		{
			name:       "null_id_write_call",
			body:       `{"jsonrpc":"2.0","id":null,"method":"tools/call","params":{"name":"config_patch_global","arguments":{"day_rate":12}}}`,
			wantStatus: http.StatusOK,
		},
		{
			name:       "float_id_write_call",
			body:       `{"jsonrpc":"2.0","id":1.5,"method":"tools/call","params":{"name":"config_patch_global","arguments":{"day_rate":13}}}`,
			wantStatus: http.StatusOK,
		},
		{
			name:       "object_id_write_call",
			body:       `{"jsonrpc":"2.0","id":{},"method":"tools/call","params":{"name":"config_patch_global","arguments":{"day_rate":14}}}`,
			wantStatus: http.StatusOK,
		},
		{
			name:       "wrong_jsonrpc_version",
			body:       `{"jsonrpc":"1.0","id":1,"method":"tools/call","params":{"name":"config_patch_global","arguments":{"day_rate":15}}}`,
			wantStatus: http.StatusOK,
		},
		{
			name:       "notification_with_id_invalid",
			body:       `{"jsonrpc":"2.0","id":1,"method":"notifications/initialized"}`,
			wantStatus: http.StatusOK,
		},
		{
			name:       "empty_batch",
			body:       `[]`,
			wantStatus: http.StatusBadRequest,
		},
	}

	for _, tc := range invalidPayloads {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewBufferString(tc.body))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			srv.ServeHTTP(w, req, caller)

			if w.Code != tc.wantStatus {
				t.Fatalf("HTTP status = %d, want %d (body=%s)", w.Code, tc.wantStatus, w.Body.String())
			}
			var resp rpcResponse
			if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
				t.Fatalf("invalid json-rpc response: %v (body=%s)", err, w.Body.String())
			}
			if resp.Error == nil || resp.Error.Code != -32600 {
				t.Fatalf("expected JSON-RPC -32600 error, got %+v", resp)
			}
			if got := store.Get().DayRate; got != 20 {
				t.Fatalf("invalid request mutated DayRate to %d, want 20", got)
			}
		})
	}

	// 合法通知返回 202 且无响应体，不触发写操作。
	req := httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewBufferString(`{"jsonrpc":"2.0","method":"notifications/initialized"}`))
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req, caller)
	if w.Code != http.StatusAccepted || w.Body.Len() != 0 {
		t.Fatalf("valid notification got status=%d body=%q, want 202 empty", w.Code, w.Body.String())
	}

	// 合法整数 ID 和字符串 ID 均可正常执行并返回匹配 ID。
	for _, tc := range []struct {
		rawID string
		rate  int
	}{
		{`42`, 18},
		{`"req-str-1"`, 17},
	} {
		body := `{"jsonrpc":"2.0","id":` + tc.rawID + `,"method":"tools/call","params":{"name":"config_patch_global","arguments":{"day_rate":` + jsonInt(tc.rate) + `}}}`
		req := httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewBufferString(body))
		w := httptest.NewRecorder()
		srv.ServeHTTP(w, req, caller)
		if w.Code != http.StatusOK {
			t.Fatalf("valid id %s status=%d body=%s", tc.rawID, w.Code, w.Body.String())
		}
		var resp rpcResponse
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil || resp.Error != nil {
			t.Fatalf("valid id %s failed: err=%v resp=%+v", tc.rawID, err, resp)
		}
		if string(bytes.TrimSpace(resp.ID)) != tc.rawID {
			t.Fatalf("response ID = %s, want %s", string(resp.ID), tc.rawID)
		}
		if store.Get().DayRate != tc.rate {
			t.Fatalf("DayRate = %d, want %d", store.Get().DayRate, tc.rate)
		}
	}
}

func jsonInt(v int) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// 覆盖审查项 #16（MCP tools/list 侧）：凡支持高危确认的工具均必须声明 confirm_token 参数。
func TestMCPToolsListExposesConfirmToken(t *testing.T) {
	srv, _, caller := setupMCPTestServer(t)
	req := httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewBufferString(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req, caller)
	if w.Code != http.StatusOK {
		t.Fatalf("tools/list HTTP %d: %s", w.Code, w.Body.String())
	}
	var resp struct {
		Result struct {
			Tools []struct {
				Name        string         `json:"name"`
				InputSchema map[string]any `json:"inputSchema"`
			} `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode tools/list: %v", err)
	}
	byName := make(map[string]map[string]any, len(resp.Result.Tools))
	for _, tool := range resp.Result.Tools {
		byName[tool.Name] = tool.InputSchema
	}
	mustHaveConfirm := []string{
		"external_streamers_manage",
		"config_patch_global",
		"recorder_batch_anchors",
		"recorder_patch_config",
		"recorder_delete_anchor",
		"recorder_control_all",
		"files_cleanup_junk",
		"upload_clear_queue",
		"external_recorder_control",
	}
	for _, name := range mustHaveConfirm {
		schema, ok := byName[name]
		if !ok {
			t.Fatalf("MCP tool %s missing from tools/list", name)
		}
		props, _ := schema["properties"].(map[string]any)
		if _, ok := props["confirm_token"]; !ok {
			t.Errorf("MCP tool %s inputSchema missing confirm_token", name)
		}
	}
}
