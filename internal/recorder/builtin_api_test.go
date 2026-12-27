package recorder

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"upload/internal/config"
)

func setupRecorderAPI(t *testing.T) {
	t.Helper()
	t.Chdir(t.TempDir())
	prevHooks := hooks
	t.Cleanup(func() { SetHooks(prevHooks) })
	SetHooks(Hooks{ParseEncryptedRequest: func(r *http.Request, dst any) error {
		return json.NewDecoder(r.Body).Decode(dst)
	}})
}

func setupRecorderSettings(t *testing.T, path string) {
	t.Helper()
	setupRecorderAPI(t)
	prevStore, prevCfg := ConfigStore(), Config()
	prevCookies := builtinCookies
	t.Cleanup(func() {
		SetConfigStore(prevStore)
		SetConfig(prevCfg)
		builtinCookies = prevCookies
	})
	b := BuiltinConfig{HighlightMergeGap: 35, Cookies: BuiltinCookieConfig{Douyin: "before"}}
	SetConfigStore(config.NewStore(path))
	ConfigStore().Replace(config.Config{Builtin: b})
	SetConfig(&b)
	builtinCookies = &b.Cookies
}

func TestRecorderSettingsWriteFailureLeavesOriginal(t *testing.T) {
	setupRecorderSettings(t, t.TempDir())
	for _, tc := range []struct {
		handler http.HandlerFunc
		body    string
	}{
		{apiRecorderConfig, `{"highlight_merge_gap":0}`},
		{apiRecorderCookies, `{"douyin":"changed"}`},
	} {
		w := httptest.NewRecorder()
		tc.handler(w, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(tc.body)))
		stored := ConfigStore().Get().Builtin
		if w.Code != http.StatusInternalServerError || Config().HighlightMergeGap != 35 || stored.HighlightMergeGap != 35 ||
			Config().Cookies.Douyin != "before" || builtinCookies.Douyin != "before" || stored.Cookies.Douyin != "before" {
			t.Fatalf("写入失败不应发布内存修改，code=%d", w.Code)
		}
	}
}

func TestRecorderMergeGapZeroDisablesMerging(t *testing.T) {
	setupRecorderSettings(t, "config.json")
	for _, tc := range []struct {
		body       string
		code, want int
	}{
		{`{}`, 200, 35},
		{`{"highlight_merge_gap":0}`, 200, 0},
		{`{"highlight_merge_gap":-1}`, 400, 0},
		{`{"quality":"hd"}`, 200, 0},
		{`{"highlight_merge_gap":25}`, 200, 25},
	} {
		w := httptest.NewRecorder()
		apiRecorderConfig(w, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(tc.body)))
		got, err := config.Load("config.json")
		if err != nil || w.Code != tc.code || Config().HighlightMergeGap != tc.want || got.Builtin.HighlightMergeGap != tc.want {
			t.Fatalf("%s: code=%d runtime=%d persisted=%d err=%v", tc.body, w.Code, Config().HighlightMergeGap, got.Builtin.HighlightMergeGap, err)
		}
	}
}

func TestRecorderControlAllValidatesBeforeWrite(t *testing.T) {
	setupRecorderAPI(t)
	const original = "https://example.invalid/A\n#https://example.invalid/B\n"
	if err := os.WriteFile("builtin_urls.txt", []byte(original), 0644); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		method, body string
		code         int
		want         string
	}{
		{http.MethodGet, `{"action":"pause_all"}`, 405, original},
		{http.MethodPost, `{}`, 400, original},
		{http.MethodPost, `{"action":"invalid"}`, 400, original},
		{http.MethodPost, `{"action":"pause_all"}`, 200, "#" + original},
		{http.MethodPost, `{"action":"resume_all"}`, 200, strings.ReplaceAll(original, "#", "")},
	} {
		w := httptest.NewRecorder()
		apiRecorderControlAll(w, httptest.NewRequest(tc.method, "/", strings.NewReader(tc.body)))
		got, err := os.ReadFile("builtin_urls.txt")
		if w.Code != tc.code || err != nil || string(got) != tc.want {
			t.Fatalf("%s %s: code=%d list=%q err=%v", tc.method, tc.body, w.Code, got, err)
		}
	}
}

func TestRecorderControlAllHandlesBOMAndCRLF(t *testing.T) {
	setupRecorderAPI(t)
	if err := os.WriteFile("builtin_urls.txt", []byte("\ufeffhttps://example.invalid/A\r\n#https://example.invalid/B\r\n"), 0644); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	apiRecorderControlAll(w, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"action":"pause_all"}`)))
	got, err := os.ReadFile("builtin_urls.txt")
	if w.Code != 200 || err != nil || strings.Contains(string(got), "\ufeff") || string(got) != "#https://example.invalid/A\n#https://example.invalid/B\n" {
		t.Fatalf("BOM/CRLF 暂停异常: code=%d got=%q err=%v", w.Code, got, err)
	}
}

func TestRecorderControlAllReadFailureKeepsState(t *testing.T) {
	setupRecorderAPI(t)
	const key = "test_running"
	builtinTaskStates.Store(key, "running")
	builtinStatusMap.Store(key, &BuiltinTaskStatus{})
	defer builtinTaskStates.Delete(key)
	defer builtinStatusMap.Delete(key)
	w := httptest.NewRecorder()
	apiRecorderControlAll(w, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"action":"pause_all"}`)))
	if state, _ := builtinTaskStates.Load(key); w.Code != 500 || state != "running" {
		t.Fatalf("code=%d state=%v", w.Code, state)
	}
}
