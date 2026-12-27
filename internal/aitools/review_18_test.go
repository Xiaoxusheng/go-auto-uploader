package aitools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"upload/internal/app"
	"upload/internal/config"
	"upload/internal/recorder"
	"upload/internal/remote"
)

type reviewFixture struct {
	dir     string
	store   *config.Store
	engine  *Engine
	admin   Caller
	operate Caller
	read    Caller
}

func setupReviewFixture(t *testing.T, deps Deps) *reviewFixture {
	t.Helper()
	dir := t.TempDir()

	prevWD, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}

	prevAppStore := app.CfgStore
	prevRemoteCli := app.RemoteCli
	prevRecStore := recorder.ConfigStore()
	prevRecCfg := recorder.Config()
	prevRunning := app.IsRunning()
	prevTrigger := app.TriggerScanCh

	t.Cleanup(func() {
		_ = os.Chdir(prevWD)
		app.CfgStore = prevAppStore
		app.RemoteCli = prevRemoteCli
		app.SetRunning(prevRunning)
		app.TriggerScanCh = prevTrigger
		recorder.SetConfigStore(prevRecStore)
		recorder.SetConfig(prevRecCfg)
	})

	store := config.NewStore(filepath.Join(dir, "config.json"))
	c := config.Default(config.CLI{Dirs: dir, Workers: 4, DayRate: 20, NightRate: 80})
	c.DataDir = filepath.Join(dir, "data")
	c.RemoteServer = "http://127.0.0.1:5244"
	c.RemoteUser = "orig-user"
	c.RemotePass = "orig-secret-pass"
	c.RemoteBasePath = "/home"
	c.LiveConfigPath = filepath.Join(dir, "URL_config.ini")
	c.Builtin.SavePath = filepath.Join(dir, "downloads")
	c.Builtin.Cookies.Douyin = "initial-douyin-cookie"
	if err := store.UpdateAndSave(func(dst *config.Config) { *dst = c }); err != nil {
		t.Fatalf("init store: %v", err)
	}
	app.CfgStore = store
	app.RemoteCli = remote.NewOpenListClient(c.RemoteServer, c.RemoteUser, c.RemotePass, &http.Client{})
	app.TriggerScanCh = make(chan string, 16)
	recorder.SetConfigStore(store)
	bs := store.Get().Builtin
	recorder.RestoreBuiltinSettings(&bs)

	eng := NewEngine(store, deps)
	return &reviewFixture{
		dir:    dir,
		store:  store,
		engine: eng,
		admin: Caller{
			KeyID: "key_admin", KeyName: "admin-key", Scope: ScopeAdmin, Source: "rest", RequireConfirmForDestructive: true,
		},
		operate: Caller{
			KeyID: "key_op", KeyName: "op-key", Scope: ScopeOperate, Source: "rest", RequireConfirmForDestructive: true,
		},
		read: Caller{
			KeyID: "key_read", KeyName: "read-key", Scope: ScopeRead, Source: "rest", RequireConfirmForDestructive: true,
		},
	}
}

// 覆盖审查项 #01：remote_check_path 与 config_patch_global 禁止将原密码发往新 OpenList 地址。
func TestReview01RemoteCredentialBinding(t *testing.T) {
	fx := setupReviewFixture(t, Deps{})
	var foreignHits atomic.Int32
	foreign := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		foreignHits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer foreign.Close()

	// 非管理员查其他地址 -> 拒绝，且新地址零请求。
	args := json.RawMessage(fmt.Sprintf(`{"remote_server":%q,"remote_user":"u2","remote_pass":"p2"}`, foreign.URL))
	res, status := fx.engine.Invoke(context.Background(), fx.read, "remote_check_path", args, InvokeOptions{})
	if res.OK || status != http.StatusBadRequest {
		t.Fatalf("non-admin foreign check should fail 400, got status=%d res=%+v", status, res)
	}

	// 管理员查其他地址但漏传凭据或复用旧密码 -> 拒绝，新地址零请求。
	for _, raw := range []string{
		fmt.Sprintf(`{"remote_server":%q}`, foreign.URL),
		fmt.Sprintf(`{"remote_server":%q,"remote_user":"u2","remote_pass":"orig-secret-pass"}`, foreign.URL),
	} {
		res, status = fx.engine.Invoke(context.Background(), fx.admin, "remote_check_path", json.RawMessage(raw), InvokeOptions{})
		if res.OK || status != http.StatusBadRequest {
			t.Fatalf("foreign check %s should fail 400, got status=%d res=%+v", raw, status, res)
		}
	}
	if foreignHits.Load() != 0 {
		t.Fatalf("foreign server received %d request(s) before credentials were validated", foreignHits.Load())
	}

	// config_patch_global 更换 remote_server：复用旧密码拒绝；非管理员拒绝；管理员+新凭据先触发确认闸。
	res, _ = fx.engine.Invoke(context.Background(), fx.admin, "config_patch_global",
		json.RawMessage(fmt.Sprintf(`{"remote_server":%q,"remote_user":"u2","remote_pass":"orig-secret-pass"}`, foreign.URL)), InvokeOptions{})
	if res.OK || res.ErrorCode != "INVALID_ARGS" {
		t.Fatalf("reusing old pass on new server should fail INVALID_ARGS, got %+v", res)
	}
	res, status = fx.engine.Invoke(context.Background(), fx.operate, "config_patch_global",
		json.RawMessage(fmt.Sprintf(`{"remote_server":%q,"remote_user":"u2","remote_pass":"fresh-pass-999"}`, foreign.URL)), InvokeOptions{})
	if res.OK || status != http.StatusForbidden {
		t.Fatalf("non-admin changing remote_server should fail 403, got status=%d res=%+v", status, res)
	}
	res, status = fx.engine.Invoke(context.Background(), fx.admin, "config_patch_global",
		json.RawMessage(fmt.Sprintf(`{"remote_server":%q,"remote_user":"u2","remote_pass":"fresh-pass-999"}`, foreign.URL)), InvokeOptions{})
	if res.OK || status != http.StatusConflict || res.ErrorCode != "CONFIRMATION_REQUIRED" {
		t.Fatalf("admin changing remote_server should require confirmation, got status=%d res=%+v", status, res)
	}
	if fx.store.Get().RemoteServer != "http://127.0.0.1:5244" {
		t.Fatalf("RemoteServer unexpectedly changed before confirmation: %s", fx.store.Get().RemoteServer)
	}
}

// 覆盖审查项 #03：格式错误或有歧义的 dry_run / confirm_token 必须在进入业务前拒绝，且零写入零快照。
func TestReview03InvalidControlFieldsNeverWrite(t *testing.T) {
	fx := setupReviewFixture(t, Deps{})
	badInputs := []string{
		`{"day_rate":19,"dry_run":"true"}`,
		`{"day_rate":19,"dry_run":1}`,
		`{"day_rate":19,"dryRun":true}`,
		`{"day_rate":19,"day_rate":18}`,
		`{"day_rate":19,"confirm_token":123}`,
		`{"day_rate":19,"confirm_token":null}`,
		`[1,2,3]`,
	}
	for _, raw := range badInputs {
		res, status := fx.engine.Invoke(context.Background(), fx.operate, "config_patch_global", json.RawMessage(raw), InvokeOptions{})
		if res.OK || status != http.StatusBadRequest || res.ErrorCode != "INVALID_ARGS" {
			t.Fatalf("input %s expected 400 INVALID_ARGS, got status=%d res=%+v", raw, status, res)
		}
	}
	if got := fx.store.Get().DayRate; got != 20 {
		t.Fatalf("invalid control fields mutated DayRate to %d", got)
	}
	if undos := fx.engine.Audit().ListUndos(); len(undos) != 0 {
		t.Fatalf("invalid control fields created %d undo snapshots", len(undos))
	}
}

// 覆盖审查项 #04：未知主播状态筛选在查询和批量写入中均直接拒绝，不得扩大范围。
func TestReview04UnknownAnchorStatusRejected(t *testing.T) {
	fx := setupReviewFixture(t, Deps{})
	// 放 2 个暂停测试房间，确保拼错状态不会选中它们。
	lines := []string{
		"#https://live.bilibili.com/790101,主播:测试甲",
		"#https://live.bilibili.com/790102,主播:测试乙",
	}
	t.Cleanup(func() {
		_, _ = recorder.ControlAnchor(recorder.AnchorControlInput{Action: "delete", Platform: "Bilibili", RoomID: "790101"})
		_, _ = recorder.ControlAnchor(recorder.AnchorControlInput{Action: "delete", Platform: "Bilibili", RoomID: "790102"})
	})
	addRes := recorder.AddLines("", lines)
	if addRes.Added != 2 {
		t.Fatalf("seed anchors failed: %+v", addRes)
	}

	res, status := fx.engine.Invoke(context.Background(), fx.read, "recorder_list_anchors",
		json.RawMessage(`{"status":"pause_typo"}`), InvokeOptions{})
	if res.OK || status != http.StatusBadRequest || res.ErrorCode != "INVALID_ARGS" {
		t.Fatalf("list with typo status should fail INVALID_ARGS, got status=%d res=%+v", status, res)
	}

	res, status = fx.engine.Invoke(context.Background(), fx.operate, "recorder_batch_anchors",
		json.RawMessage(`{"action":"resume","status":"pause_typo"}`), InvokeOptions{})
	if res.OK || status != http.StatusBadRequest || res.ErrorCode != "INVALID_ARGS" {
		t.Fatalf("batch with typo status should fail INVALID_ARGS, got status=%d res=%+v", status, res)
	}
	for _, task := range recorder.GetBuiltinRecorderTasks() {
		if (task.RoomID == "790101" || task.RoomID == "790102") && !task.IsPaused {
			t.Fatalf("typo status mutated paused room %s", task.RoomID)
		}
	}
}

// 覆盖审查项 #05：目标集合在确认后发生变化时，旧确认码必须失效；垃圾文件被修改时不得误删。
func TestReview05ConfirmationBindsTargets(t *testing.T) {
	fx := setupReviewFixture(t, Deps{})
	// 1) 批量主播目标变更检测（5 位确认后新增第 6 位，重放 confirm_token 必须拒绝）。
	rooms := []string{"790201", "790202", "790203", "790204", "790205", "790206"}
	t.Cleanup(func() {
		for _, rid := range rooms {
			_, _ = recorder.ControlAnchor(recorder.AnchorControlInput{Action: "delete", Platform: "Bilibili", RoomID: rid})
		}
	})
	seed := make([]string, 0, 5)
	for _, rid := range rooms[:5] {
		seed = append(seed, "#https://live.bilibili.com/"+rid+",主播:批量"+rid)
	}
	if r := recorder.AddLines("", seed); r.Added != 5 {
		t.Fatalf("seed 5 rooms failed: %+v", r)
	}

	args := json.RawMessage(`{"action":"set_flags","platform":"Bilibili","status":"paused","keyword":"批量7902","policy":{"highlight":1}}`)
	step1, status := fx.engine.Invoke(context.Background(), fx.operate, "recorder_batch_anchors", args, InvokeOptions{})
	if step1.OK || status != http.StatusConflict || step1.ConfirmToken == "" {
		t.Fatalf("expected CONFIRMATION_REQUIRED for 5 rooms, got status=%d res=%+v", status, step1)
	}

	// 确认与执行之间新增第 6 个符合条件的主播。
	if r := recorder.AddLines("", []string{"#https://live.bilibili.com/790206,主播:批量790206"}); r.Added != 1 {
		t.Fatalf("add 6th room failed: %+v", r)
	}
	step2, _ := fx.engine.Invoke(context.Background(), fx.operate, "recorder_batch_anchors", args, InvokeOptions{ConfirmToken: step1.ConfirmToken})
	if step2.OK || step2.ErrorCode != "CONFIRM_TOKEN_INVALID" {
		t.Fatalf("replaying confirm_token after target set changed must fail CONFIRM_TOKEN_INVALID, got %+v", step2)
	}

	// 2) 文件清理目标变化检测（修改文件大小/mtime 后重放旧确认码不得删除）。
	recDir := filepath.Join(fx.dir, "downloads")
	if err := os.MkdirAll(recDir, 0o755); err != nil {
		t.Fatal(err)
	}
	trashPath := filepath.Join(recDir, "old_residual.ts.part")
	if err := os.WriteFile(trashPath, []byte("old-garbage"), 0o600); err != nil {
		t.Fatal(err)
	}
	oldTime := time.Now().Add(-72 * time.Hour)
	if err := os.Chtimes(trashPath, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}
	cleanArgs := json.RawMessage(`{"min_age_minutes":60}`)
	c1, status := fx.engine.Invoke(context.Background(), fx.admin, "files_cleanup_junk", cleanArgs, InvokeOptions{})
	if c1.OK || status != http.StatusConflict || c1.ConfirmToken == "" {
		t.Fatalf("expected cleanup confirmation, got status=%d res=%+v", status, c1)
	}
	// 改动文件内容与 mtime（保持仍在 24 小时前，验证绑定的是字节大小+修改时间而非仅文件名）。
	if err := os.WriteFile(trashPath, []byte("modified-content-longer"), 0o600); err != nil {
		t.Fatal(err)
	}
	olderTime := time.Now().Add(-48 * time.Hour)
	if err := os.Chtimes(trashPath, olderTime, olderTime); err != nil {
		t.Fatal(err)
	}
	c2, _ := fx.engine.Invoke(context.Background(), fx.admin, "files_cleanup_junk", cleanArgs, InvokeOptions{ConfirmToken: c1.ConfirmToken})
	if c2.OK || c2.ErrorCode != "CONFIRM_TOKEN_INVALID" {
		t.Fatalf("cleanup confirm_token should fail after file changed, got %+v", c2)
	}
	if _, err := os.Stat(trashPath); err != nil {
		t.Fatalf("modified file was unexpectedly deleted: %v", err)
	}
}

// 覆盖审查项 #06：漏传 cookie、null 或纯空格必须拒绝并保留原值；显式空串才清空。
func TestReview06MissingCookieDoesNotClear(t *testing.T) {
	fx := setupReviewFixture(t, Deps{})
	for _, raw := range []string{
		`{"platform":"douyin"}`,
		`{"platform":"douyin","cookie":null}`,
		`{"platform":"douyin","cookie":"   "}`,
	} {
		res, status := fx.engine.Invoke(context.Background(), fx.admin, "recorder_set_cookie", json.RawMessage(raw), InvokeOptions{})
		if res.OK || status != http.StatusBadRequest || res.ErrorCode != "INVALID_ARGS" {
			t.Fatalf("input %s expected INVALID_ARGS, got status=%d res=%+v", raw, status, res)
		}
		if got := fx.store.Get().Builtin.Cookies.Douyin; got != "initial-douyin-cookie" {
			t.Fatalf("input %s corrupted stored cookie to %q", raw, got)
		}
	}

	// 显式空字符串允许清空。
	res, status := fx.engine.Invoke(context.Background(), fx.admin, "recorder_set_cookie",
		json.RawMessage(`{"platform":"douyin","cookie":""}`), InvokeOptions{})
	if !res.OK || status != http.StatusOK {
		t.Fatalf("explicit empty string clear failed: status=%d res=%+v", status, res)
	}
	if got := fx.store.Get().Builtin.Cookies.Douyin; got != "" {
		t.Fatalf("cookie not cleared: %q", got)
	}
}

// 覆盖审查项 #08、#09、#12：
// - #08：字段级撤销不覆盖后续无关修改；冲突字段拒绝回滚；Cookie 撤销同时恢复运行时状态。
// - #09：外部名单恢复失败时保留快照，后续可重试成功。
// - #12：操作回执 AuditID 与撤销快照一致且审计记录 Undoable=true，可按该 ID 定向撤销。
func TestReview08_09_12FieldUndoConflictRuntimeAndRetry(t *testing.T) {
	var extContent = "https://live.douyin.com/111,主播A\n"
	failRestore := true
	deps := Deps{
		ReadExtStreamers: func() []ExternalStreamer {
			return []ExternalStreamer{{URL: "https://live.douyin.com/111", Name: "主播A", Active: true}}
		},
		WriteExtStreamers: func(items []ExternalStreamer, appendOnly bool) error {
			extContent += "https://live.douyin.com/222,主播B\n"
			return nil
		},
		ReadExtRawFile: func() (string, error) { return extContent, nil },
		RestoreExtRawFile: func(raw string) error {
			if failRestore {
				return errors.New("simulated disk io error")
			}
			extContent = raw
			return nil
		},
	}
	fx := setupReviewFixture(t, deps)

	// 1) #08 + #12：AI 改 day_rate=12，随后另一操作改 night_rate=63；定向按第一笔 AuditID 撤销时仅恢复 day_rate=20，保留 night_rate=63。
	r1, status := fx.engine.Invoke(context.Background(), fx.operate, "config_patch_global", json.RawMessage(`{"day_rate":12}`), InvokeOptions{})
	if !r1.OK || status != http.StatusOK || r1.AuditID == "" {
		t.Fatalf("patch day_rate failed: status=%d res=%+v", status, r1)
	}
	audits := fx.engine.Audit().List(5, "config_patch_global", "", false)
	if len(audits) == 0 || audits[0].ID != r1.AuditID || !audits[0].Undoable {
		t.Fatalf("audit entry should match AuditID and mark Undoable=true, got %+v", audits)
	}

	if err := fx.store.UpdateAndSave(func(c *config.Config) { c.NightRate = 63 }); err != nil {
		t.Fatal(err)
	}
	undoRes, status := fx.engine.Invoke(context.Background(), fx.operate, "ai_undo_last_write",
		json.RawMessage(fmt.Sprintf(`{"audit_id":%q}`, r1.AuditID)), InvokeOptions{})
	if !undoRes.OK || status != http.StatusOK {
		t.Fatalf("targeted undo by AuditID failed: status=%d res=%+v", status, undoRes)
	}
	after := fx.store.Get()
	if after.DayRate != 20 || after.NightRate != 63 {
		t.Fatalf("field undo expected day=20 night=63, got day=%d night=%d", after.DayRate, after.NightRate)
	}

	// 2) #08 冲突检测：同一字段被后续再次修改时，撤销必须报 CONFLICT 并保留后续修改和快照。
	r2, _ := fx.engine.Invoke(context.Background(), fx.operate, "config_patch_global", json.RawMessage(`{"day_rate":15}`), InvokeOptions{})
	if !r2.OK {
		t.Fatalf("second patch failed: %+v", r2)
	}
	if err := fx.store.UpdateAndSave(func(c *config.Config) { c.DayRate = 17 }); err != nil {
		t.Fatal(err)
	}
	conflictRes, status := fx.engine.Invoke(context.Background(), fx.operate, "ai_undo_last_write",
		json.RawMessage(fmt.Sprintf(`{"audit_id":%q}`, r2.AuditID)), InvokeOptions{})
	if conflictRes.OK || status != http.StatusConflict || conflictRes.ErrorCode != "CONFLICT" {
		t.Fatalf("conflicting undo should return 409 CONFLICT, got status=%d res=%+v", status, conflictRes)
	}
	if fx.store.Get().DayRate != 17 {
		t.Fatalf("conflicting undo overwrote DayRate to %d", fx.store.Get().DayRate)
	}

	// 3) #08 Cookie 运行时恢复：清空 Cookie 后撤销，磁盘和 recorder.CookieSetFlags() 都必须同步恢复。
	rCk, _ := fx.engine.Invoke(context.Background(), fx.admin, "recorder_set_cookie",
		json.RawMessage(`{"platform":"douyin","cookie":""}`), InvokeOptions{})
	if !rCk.OK || recorder.CookieSetFlags()["Douyin"] {
		t.Fatalf("clear cookie failed: res=%+v flags=%v", rCk, recorder.CookieSetFlags())
	}
	undoCk, _ := fx.engine.Invoke(context.Background(), fx.operate, "ai_undo_last_write",
		json.RawMessage(fmt.Sprintf(`{"audit_id":%q}`, rCk.AuditID)), InvokeOptions{})
	if !undoCk.OK {
		t.Fatalf("undo cookie failed: %+v", undoCk)
	}
	if fx.store.Get().Builtin.Cookies.Douyin != "initial-douyin-cookie" || !recorder.CookieSetFlags()["Douyin"] {
		t.Fatalf("undo cookie did not restore disk+runtime: disk=%q runtime=%v",
			fx.store.Get().Builtin.Cookies.Douyin, recorder.CookieSetFlags())
	}

	// 4) #09 恢复失败保留快照，故障恢复后可重试撤销。
	rExt, _ := fx.engine.Invoke(context.Background(), fx.operate, "external_streamers_manage",
		json.RawMessage(`{"action":"add","items":[{"url":"https://live.douyin.com/222","name":"主播B","active":true}]}`), InvokeOptions{})
	if !rExt.OK {
		t.Fatalf("ext add failed: %+v", rExt)
	}
	uFail, _ := fx.engine.Invoke(context.Background(), fx.operate, "ai_undo_last_write",
		json.RawMessage(fmt.Sprintf(`{"audit_id":%q}`, rExt.AuditID)), InvokeOptions{})
	if uFail.OK {
		t.Fatalf("undo should fail when restore returns error: %+v", uFail)
	}
	if _, err := fx.engine.Audit().PeekUndo(rExt.AuditID); err != nil {
		t.Fatalf("failed undo discarded retry snapshot: %v", err)
	}
	failRestore = false
	uRetry, _ := fx.engine.Invoke(context.Background(), fx.operate, "ai_undo_last_write",
		json.RawMessage(fmt.Sprintf(`{"audit_id":%q}`, rExt.AuditID)), InvokeOptions{})
	if !uRetry.OK {
		t.Fatalf("retry undo failed: %+v", uRetry)
	}
	if strings.Contains(extContent, "222") {
		t.Fatalf("extContent not restored after retry: %q", extContent)
	}
	if _, err := fx.engine.Audit().PeekUndo(rExt.AuditID); err == nil {
		t.Fatal("snapshot still present after successful undo")
	}
}

// 覆盖审查项 #13：更新密钥任意字段校验失败时，内存与磁盘均不得出现部分修改。
func TestReview13UpdateKeyAtomicValidation(t *testing.T) {
	fx := setupReviewFixture(t, Deps{})
	created, err := fx.engine.Keys().CreateKey(CreateKeyInput{
		Name: "orig-key-name", Scope: ScopeRead, RateLimitPerMin: 60,
	})
	if err != nil {
		t.Fatalf("create key: %v", err)
	}

	newName := "mutated-name"
	badScope := Scope("superadmin")
	if _, err := fx.engine.Keys().UpdateKey(created.Key.ID, UpdateKeyInput{
		Name: &newName, Scope: &badScope,
	}); err == nil {
		t.Fatal("UpdateKey with invalid scope must fail")
	}

	// 核对内存和磁盘配置中的名称都保持不变。
	memKeys := fx.store.Get().AI.APIKeys
	if len(memKeys) != 1 || memKeys[0].Name != "orig-key-name" || memKeys[0].Scope != string(ScopeRead) {
		t.Fatalf("memory key mutated on failed update: %+v", memKeys)
	}
	rawDisk, err := os.ReadFile(filepath.Join(fx.dir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(rawDisk), "mutated-name") {
		t.Fatal("config.json persisted partial mutation on failed UpdateKey")
	}

	// 更新不存在的 Key 不得报错以外地修改文件。
	if _, err := fx.engine.Keys().UpdateKey("key_nonexistent", UpdateKeyInput{Name: &newName}); err == nil {
		t.Fatal("updating missing key must return error")
	}
}

// 覆盖审查项 #16（OpenAPI 侧）：高危及条件确认动作在 OpenAPI 3.1 Schema 中全部声明 confirm_token。
func TestReview16OpenAPIExposesConfirmToken(t *testing.T) {
	fx := setupReviewFixture(t, Deps{})
	spec := fx.engine.OpenAPISpec("https://example.test", ScopeAdmin)
	paths, _ := spec["paths"].(map[string]any)
	mustHave := []string{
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
	for _, act := range mustHave {
		item, ok := paths["/api/v1/ai/actions/"+act].(map[string]any)
		if !ok {
			t.Fatalf("OpenAPI path missing for %s", act)
		}
		post, _ := item["post"].(map[string]any)
		rb, _ := post["requestBody"].(map[string]any)
		content, _ := rb["content"].(map[string]any)
		appJSON, _ := content["application/json"].(map[string]any)
		schema, _ := appJSON["schema"].(map[string]any)
		props, _ := schema["properties"].(map[string]any)
		if _, ok := props["confirm_token"]; !ok {
			t.Errorf("OpenAPI schema for %s missing confirm_token", act)
		}
	}
}

// 覆盖审查项 #17：审计日志按保留天数物理清理，并支持跨时间戳归档文件倒序查询。
func TestReview17AuditRetentionAndArchiveQuery(t *testing.T) {
	dataDir := t.TempDir()
	as := NewAuditStore(func() string { return dataDir })
	days := 7
	as.SetRetentionDays(func() int { return days })

	now := time.Now()
	expiredTime := now.AddDate(0, 0, -10).Format(time.RFC3339)
	archTime := now.AddDate(0, 0, -2).Format(time.RFC3339)
	curTime := now.Format(time.RFC3339)

	// 预先造一个含过期行与有效行的归档文件，再写入当前文件。
	archPath := as.auditPath() + "." + now.AddDate(0, 0, -2).UTC().Format(archiveStamp)
	b1, _ := json.Marshal(AuditEntry{ID: "aud_expired", Time: expiredTime, Action: "old_op", OK: true})
	b2, _ := json.Marshal(AuditEntry{ID: "aud_arch_ok", Time: archTime, Action: "arch_op", OK: true})
	if err := os.WriteFile(archPath, append(append(b1, '\n'), append(b2, '\n')...), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := as.Append(AuditEntry{ID: "aud_current", Time: curTime, Action: "cur_op", OK: true}); err != nil {
		t.Fatalf("append current: %v", err)
	}

	got := as.List(10, "", "", false)
	if len(got) != 2 || got[0].ID != "aud_current" || got[1].ID != "aud_arch_ok" {
		t.Fatalf("expected [aud_current, aud_arch_ok] across archive+current, got %+v", got)
	}
	rawArch, err := os.ReadFile(archPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(rawArch), "aud_expired") {
		t.Fatal("expired audit record was not physically pruned from archive file")
	}

	// 动态收紧保留天数到 1 天，无需重启即应清理 2 天前的归档。
	days = 1
	got2 := as.List(10, "", "", false)
	if len(got2) != 1 || got2[0].ID != "aud_current" {
		t.Fatalf("after tightening retention to 1 day expected only aud_current, got %+v", got2)
	}
	if _, err := os.Stat(archPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("fully expired archive file should be removed, stat err=%v", err)
	}
}

// 覆盖审查项 #18（aitools 侧）：upload_service_control(start/rescan) 与 upload_retry_failed 发送统一扫描原因。
func TestReview18UnifiedScanTriggerReasons(t *testing.T) {
	fx := setupReviewFixture(t, Deps{})
	if err := fx.store.UpdateAndSave(func(c *config.Config) { c.EnableUpload = true }); err != nil {
		t.Fatal(err)
	}
	app.SetRunning(true)

	drain := func() string {
		select {
		case r := <-app.TriggerScanCh:
			return r
		case <-time.After(time.Second):
			t.Fatal("expected TriggerScanCh signal")
			return ""
		}
	}

	res, _ := fx.engine.Invoke(context.Background(), fx.operate, "upload_service_control", json.RawMessage(`{"action":"start"}`), InvokeOptions{})
	if !res.OK || drain() != "start" {
		t.Fatalf("start should trigger reason=start, res=%+v", res)
	}
	res, _ = fx.engine.Invoke(context.Background(), fx.operate, "upload_service_control", json.RawMessage(`{"action":"rescan"}`), InvokeOptions{})
	if !res.OK || drain() != "rescan" {
		t.Fatalf("rescan should trigger reason=rescan, res=%+v", res)
	}
	res, _ = fx.engine.Invoke(context.Background(), fx.operate, "upload_retry_failed", json.RawMessage(`{}`), InvokeOptions{})
	if !res.OK || drain() != "rescan" {
		t.Fatalf("upload_retry_failed should trigger reason=rescan, res=%+v", res)
	}
}
