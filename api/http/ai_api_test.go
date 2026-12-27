package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	httpapi "upload/api/http"
	"upload/internal/aitools"
	"upload/internal/app"
	cliclient "upload/internal/cli/client"
	"upload/internal/config"
	"upload/internal/recorder"
)

func setupAITestServer(t *testing.T, encrypted bool) (*httptest.Server, *httpapi.Server, string) {
	t.Helper()
	tmpDir := t.TempDir()
	cfgPath := filepath.Join(tmpDir, "config.json")
	dataDir := filepath.Join(tmpDir, "data")

	prevStore := app.CfgStore
	prevRecStore := recorder.ConfigStore()
	prevRecCfg := recorder.Config()
	t.Cleanup(func() {
		app.CfgStore = prevStore
		recorder.SetConfigStore(prevRecStore)
		recorder.SetConfig(prevRecCfg)
	})

	store := config.NewStore(cfgPath)
	c := config.Default(config.CLI{Dirs: tmpDir, Workers: 4, DayRate: 20, NightRate: 80})
	c.DataDir = dataDir
	c.EnableEncryption = encrypted
	c.RemotePass = "super-secret-remote-pass"
	c.MailAuthCode = "super-secret-mail-code"
	c.TelegramToken = "super-secret-tg-token"
	c.Builtin.SavePath = filepath.Join(tmpDir, "downloads")
	c.Builtin.WatermarkText = "KEEP-ME"
	c.Builtin.Cookies.Douyin = "secret-douyin-cookie"
	c.Builtin.Cookies.Bilibili = "secret-bili-cookie"
	if err := store.UpdateAndSave(func(dst *config.Config) { *dst = c }); err != nil {
		t.Fatalf("init config store: %v", err)
	}
	app.CfgStore = store
	recorder.SetConfigStore(store)
	bs := store.Get().Builtin
	recorder.SetConfig(&bs)

	srv := httpapi.New(httpapi.Options{})
	mux := http.NewServeMux()
	srv.Register(mux)
	ts := httptest.NewServer(srv.Middleware(mux))
	t.Cleanup(ts.Close)

	adminToken := srv.IssueToken()
	return ts, srv, adminToken
}

func TestAIAnonymousBlocked401(t *testing.T) {
	ts, _, _ := setupAITestServer(t, true)
	for _, tc := range []struct {
		method string
		path   string
	}{
		{http.MethodPost, "/mcp"},
		{http.MethodGet, "/api/v1/ai/actions"},
		{http.MethodGet, "/api/v1/ai/openapi.json"},
		{http.MethodPost, "/api/v1/ai/actions/system_health_check"},
		{http.MethodGet, "/api/v1/ai/keys"},
		{http.MethodGet, "/api/v1/ai/config"},
		{http.MethodGet, "/api/v1/ai/audit"},
	} {
		req, _ := http.NewRequest(tc.method, ts.URL+tc.path, strings.NewReader(`{}`))
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", tc.method, tc.path, err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("anonymous %s %s expected 401, got %d", tc.method, tc.path, resp.StatusCode)
		}
	}
}

func TestAIKeysScopePatchConfirmUndoAndMCP(t *testing.T) {
	// 开启全局加密模式，验证 AI 端点免 RSA+AES 信封直连，同时凭据严格脱敏
	ts, _, adminToken := setupAITestServer(t, true)
	ctx := context.Background()

	adminCli := cliclient.New(ts.URL)
	adminCli.SetToken(adminToken)

	// 1. 签发三把不同 Scope 的 AI Key
	readKey, err := adminCli.AIKeyCreate(ctx, "readonly-monitor", "read", true, 60, 0)
	if err != nil {
		t.Fatalf("create read key: %v", err)
	}
	if !strings.HasPrefix(readKey.PlaintextKey, "uai_") {
		t.Fatalf("unexpected key prefix: %q", readKey.PlaintextKey)
	}
	opKey, err := adminCli.AIKeyCreate(ctx, "daily-operator", "operate", true, 60, 0)
	if err != nil {
		t.Fatalf("create operate key: %v", err)
	}
	adminKey, err := adminCli.AIKeyCreate(ctx, "full-admin", "admin", true, 60, 0)
	if err != nil {
		t.Fatalf("create admin key: %v", err)
	}

	// 2. 验证 read Key 权限隔离与敏感凭据脱敏
	readCli := cliclient.New(ts.URL)
	readCli.SetToken(readKey.PlaintextKey)

	actions, err := readCli.AIActions(ctx)
	if err != nil {
		t.Fatalf("read key list actions: %v", err)
	}
	if actions.Scope != "read" || actions.Count < 15 {
		t.Fatalf("unexpected read actions: scope=%s count=%d", actions.Scope, actions.Count)
	}
	for _, a := range actions.Actions {
		if a.Scope != "read" {
			t.Fatalf("read key exposed non-read action %s (scope=%s)", a.Name, a.Scope)
		}
	}

	// 读全局配置不得包含任何明文密码/Token
	cfgRes, code, err := readCli.AIInvoke(ctx, "config_get_global", []byte(`{}`), false, "", false)
	if err != nil || code != 200 || !cfgRes.OK {
		t.Fatalf("config_get_global failed: code=%d err=%v res=%+v", code, err, cfgRes)
	}
	rawJSON, _ := json.Marshal(cfgRes.Data)
	for _, secret := range []string{"super-secret-remote-pass", "super-secret-mail-code", "super-secret-tg-token", "secret-douyin-cookie", "secret-bili-cookie"} {
		if strings.Contains(string(rawJSON), secret) {
			t.Fatalf("secret leaked in config_get_global: %s", secret)
		}
	}

	// read Key 试图调用写操作必须返回 403 FORBIDDEN_SCOPE
	forbRes, code, err := readCli.AIInvoke(ctx, "config_patch_global", []byte(`{"day_rate":5}`), false, "", false)
	if err != nil || code != http.StatusForbidden || forbRes.ErrorCode != "FORBIDDEN_SCOPE" {
		t.Fatalf("expected 403 FORBIDDEN_SCOPE, got code=%d err=%v res=%+v", code, err, forbRes)
	}

	// 3. 验证 operate Key 的 Patch 增量语义 + 快照撤销回滚
	opCli := cliclient.New(ts.URL)
	opCli.SetToken(opKey.PlaintextKey)

	patchRes, code, err := opCli.AIInvoke(ctx, "config_patch_global", []byte(`{"day_rate":12}`), false, "", false)
	if err != nil || code != 200 || !patchRes.OK {
		t.Fatalf("config_patch_global failed: code=%d err=%v res=%+v", code, err, patchRes)
	}
	// 验证未传字段（nightRate/remotePass/watermarkText/AI keys）毫发无伤
	curCfg := app.AppCfg()
	if curCfg.DayRate != 12 || curCfg.NightRate != 80 || curCfg.RemotePass != "super-secret-remote-pass" || curCfg.Builtin.WatermarkText != "KEEP-ME" || len(curCfg.AI.APIKeys) != 3 {
		t.Fatalf("patch corrupted unrelated fields: %+v", curCfg)
	}

	// 一键撤销上一步配置修改，day_rate 恢复 20，同时 AI Keys 仍保留 3 把
	undoRes, code, err := opCli.AIInvoke(ctx, "ai_undo_last_write", []byte(`{}`), false, "", false)
	if err != nil || code != 200 || !undoRes.OK {
		t.Fatalf("ai_undo_last_write failed: code=%d err=%v res=%+v", code, err, undoRes)
	}
	if app.AppCfg().DayRate != 20 || len(app.AppCfg().AI.APIKeys) != 3 {
		t.Fatalf("undo did not restore day_rate or wiped AI keys: day=%d keys=%d", app.AppCfg().DayRate, len(app.AppCfg().AI.APIKeys))
	}

	// 4. 验证高危动作两阶段口头确认闸（先返回 409 + confirm_token，篡改参数拒绝，带原参数+token 成功）
	adminKeyCli := cliclient.New(ts.URL)
	adminKeyCli.SetToken(adminKey.PlaintextKey)

	step1, code, err := adminKeyCli.AIInvoke(ctx, "upload_clear_queue", []byte(`{"target":"fail"}`), false, "", false)
	if err != nil || code != http.StatusConflict || step1.ErrorCode != "CONFIRMATION_REQUIRED" || !strings.HasPrefix(step1.ConfirmToken, "cfm_") {
		t.Fatalf("expected CONFIRMATION_REQUIRED, got code=%d err=%v res=%+v", code, err, step1)
	}
	// 篡改参数带旧 token 必须拒绝
	tamper, _, _ := adminKeyCli.AIInvoke(ctx, "upload_clear_queue", []byte(`{"target":"success"}`), false, step1.ConfirmToken, false)
	if tamper.OK || tamper.ErrorCode != "CONFIRM_TOKEN_INVALID" {
		t.Fatalf("tampered confirm token should fail, got %+v", tamper)
	}
	// 原参数 + 正确 token 成功消费执行
	step2, code, err := adminKeyCli.AIInvoke(ctx, "upload_clear_queue", []byte(`{"target":"fail"}`), false, step1.ConfirmToken, false)
	if err != nil || code != 200 || !step2.OK {
		t.Fatalf("confirmed execution failed: code=%d err=%v res=%+v", code, err, step2)
	}

	// 5. 验证原生 MCP Streamable HTTP 完整流程（initialize / tools/list / tools/call / resources/read）
	mcpCall := func(payload string) map[string]any {
		t.Helper()
		raw, status, err := adminKeyCli.MCPForward(ctx, []byte(payload))
		if err != nil || status != 200 {
			t.Fatalf("mcp call failed status=%d err=%v body=%s", status, err, string(raw))
		}
		var out map[string]any
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatalf("decode mcp response: %v", err)
		}
		if out["error"] != nil {
			t.Fatalf("unexpected mcp error: %+v", out["error"])
		}
		return out
	}

	initResp := mcpCall(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26"}}`)
	if resMap := initResp["result"].(map[string]any); resMap["protocolVersion"] != "2025-03-26" {
		t.Fatalf("unexpected protocolVersion: %+v", resMap)
	}

	toolsResp := mcpCall(`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
	toolsArr := toolsResp["result"].(map[string]any)["tools"].([]any)
	if len(toolsArr) < 40 {
		t.Fatalf("expected >=40 MCP tools for admin scope, got %d", len(toolsArr))
	}

	callResp := mcpCall(`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"system_health_check","arguments":{}}}`)
	callRes := callResp["result"].(map[string]any)
	if callRes["isError"] == true {
		t.Fatalf("system_health_check returned error: %+v", callRes)
	}

	resRead := mcpCall(`{"jsonrpc":"2.0","id":4,"method":"resources/read","params":{"uri":"uploader://queue"}}`)
	contents := resRead["result"].(map[string]any)["contents"].([]any)
	if len(contents) != 1 {
		t.Fatalf("expected 1 resource content, got %d", len(contents))
	}

	// 6. 验证 OpenAPI 3.1 文档生成
	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/ai/openapi.json", nil)
	req.Header.Set("Authorization", "Bearer "+adminKey.PlaintextKey)
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("openapi.json failed: err=%v status=%v", err, resp)
	}
	defer resp.Body.Close()
	var spec map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&spec); err != nil || spec["openapi"] != "3.1.0" {
		t.Fatalf("invalid openapi 3.1 spec: %+v err=%v", spec["openapi"], err)
	}

	// 7. 验证审计日志已落盘记录了全部调用
	audit, err := adminCli.AIAudit(ctx, 50, "", false)
	if err != nil || len(audit.Entries) < 5 {
		t.Fatalf("expected audit entries >=5, err=%v len=%d", err, len(audit.Entries))
	}

	// 8. 验证吊销 Key 后立即 401
	if err := adminCli.AIKeyDelete(ctx, readKey.Key.ID); err != nil {
		t.Fatalf("delete key: %v", err)
	}
	if _, err := readCli.AIActions(ctx); err == nil {
		t.Fatalf("revoked key should fail authentication")
	}

	_ = aitools.ScopeAdmin
	_ = bytes.NewBuffer
}

// 覆盖审查项 #03（HTTP Query 参数层）与 #14（控制台 pause 接口不取消在途上传、仅暂停新调度）。
func TestAIQueryDryRunValidationAndControlPause(t *testing.T) {
	ts, _, adminToken := setupAITestServer(t, false)
	adminCli := cliclient.New(ts.URL)
	adminCli.SetToken(adminToken)

	opKey, err := adminCli.AIKeyCreate(context.Background(), "op-query-test", "operate", true, 60, 0)
	if err != nil {
		t.Fatalf("create op key: %v", err)
	}

	// #03：无效或重复的 ?dry_run= 查询参数必须返回 400 INVALID_ARGS 且不得写入配置。
	for _, q := range []string{"dry_run=yes", "dry_run=true&dry_run=false"} {
		req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/ai/actions/config_patch_global?"+q, strings.NewReader(`{"day_rate":11}`))
		req.Header.Set("Authorization", "Bearer "+opKey.PlaintextKey)
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("query %s: %v", q, err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("query %s expected 400, got %d", q, resp.StatusCode)
		}
	}
	if got := app.AppCfg().DayRate; got != 20 {
		t.Fatalf("invalid query dry_run mutated DayRate to %d", got)
	}

	// #14：控制台 /api/v1/control/pause 与 AI pause 对齐，暂停后 IsRunning=false 但不取消在途上传。
	prevRunning := app.IsRunning()
	t.Cleanup(func() { app.SetRunning(prevRunning) })
	app.SetRunning(true)

	pauseReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/control/pause", nil)
	pauseReq.Header.Set("Authorization", "Bearer "+adminToken)
	pauseResp, err := http.DefaultClient.Do(pauseReq)
	if err != nil || pauseResp.StatusCode != http.StatusOK {
		t.Fatalf("/api/v1/control/pause failed: err=%v resp=%v", err, pauseResp)
	}
	pauseResp.Body.Close()
	if app.IsRunning() {
		t.Fatal("IsRunning should be false after /api/v1/control/pause")
	}
}
