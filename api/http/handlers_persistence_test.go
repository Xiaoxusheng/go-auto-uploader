package httpapi

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"upload/internal/app"
	"upload/internal/config"
)

func TestStreamersAppendAndReplace(t *testing.T) {
	path := filepath.Join(t.TempDir(), "list.ini")
	old := "\ufeffhttps://example.invalid/A,主播: A\r\n#https://example.invalid/B,主播: B"
	if err := os.WriteFile(path, []byte(old), 0644); err != nil {
		t.Fatal(err)
	}
	prev := app.CfgStore
	t.Cleanup(func() { app.CfgStore = prev })
	app.CfgStore = config.NewStore(filepath.Join(t.TempDir(), "config.json"))
	app.CfgStore.Replace(config.Config{LiveConfigPath: path})
	s := newTestServer()
	for _, method := range []string{http.MethodPost, http.MethodPut} {
		req := httptest.NewRequest(method, "/api/v1/streamers", strings.NewReader(`[{"url":"https://example.invalid/C","name":"C","active":true}]`))
		w := httptest.NewRecorder()
		s.handleStreamers(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("%s: %d", method, w.Code)
		}
		got, err := os.ReadFile(path)
		want := "https://example.invalid/C,主播: C\n"
		if method == http.MethodPost {
			want = old + "\n" + want
			if list := getStreamersData(); len(list) != 3 || list[1].Active {
				t.Fatalf("追加丢失原名单或暂停状态: %+v", list)
			}
		}
		if err != nil || string(got) != want {
			t.Fatalf("%s: got %q, want %q, err=%v", method, got, want, err)
		}
	}
}

func TestLiveTasksKeepActiveUploads(t *testing.T) {
	old := time.Now().Add(-time.Hour)
	for _, status := range []string{"uploading", "waiting", "success", "failed"} {
		id := "snapshot-" + status
		app.LiveTasks.Store(id, &app.Task{ID: id, Name: id, CreatedAt: old, Status: status})
		defer app.LiveTasks.Delete(id)
	}
	w := httptest.NewRecorder()
	newTestServer().handleLiveTasks(w, httptest.NewRequest(http.MethodGet, "/api/v1/tasks/live", nil))
	body := w.Body.String()
	if !strings.Contains(body, "snapshot-uploading") || !strings.Contains(body, "snapshot-waiting") ||
		strings.Contains(body, "snapshot-success") || strings.Contains(body, "snapshot-failed") {
		t.Fatalf("活动任务或历史过滤错误: %s", body)
	}

	// 上传耗时超 30 分钟、刚刚完成的任务应按 EndTime 保留在最近 30 分钟内。
	recentDone := &app.Task{
		ID:        "snapshot-long-finished",
		Name:      "snapshot-long-finished",
		CreatedAt: time.Now().Add(-50 * time.Minute),
		EndTime:   time.Now().Add(-5 * time.Minute),
		Status:    "success",
	}
	staleDone := &app.Task{
		ID:        "snapshot-stale-finished",
		Name:      "snapshot-stale-finished",
		CreatedAt: time.Now().Add(-50 * time.Minute),
		EndTime:   time.Now().Add(-35 * time.Minute),
		Status:    "success",
	}
	app.LiveTasks.Store(recentDone.ID, recentDone)
	app.LiveTasks.Store(staleDone.ID, staleDone)
	defer app.LiveTasks.Delete(recentDone.ID)
	defer app.LiveTasks.Delete(staleDone.ID)
	w = httptest.NewRecorder()
	newTestServer().handleLiveTasks(w, httptest.NewRequest(http.MethodGet, "/api/v1/tasks/live", nil))
	body = w.Body.String()
	if !strings.Contains(body, "snapshot-long-finished") || strings.Contains(body, "snapshot-stale-finished") {
		t.Fatalf("已完成任务应按结束时间过滤: %s", body)
	}
}

func TestStreamersRejectEmptyPostAndStripNewlines(t *testing.T) {
	path := filepath.Join(t.TempDir(), "list.ini")
	if err := os.WriteFile(path, []byte("https://example.invalid/A,主播: A\n"), 0644); err != nil {
		t.Fatal(err)
	}
	prev := app.CfgStore
	t.Cleanup(func() { app.CfgStore = prev })
	app.CfgStore = config.NewStore(filepath.Join(t.TempDir(), "config.json"))
	app.CfgStore.Replace(config.Config{LiveConfigPath: path})
	s := newTestServer()

	// 空 URL 的 POST 拒绝且不改文件。
	w := httptest.NewRecorder()
	s.handleStreamers(w, httptest.NewRequest(http.MethodPost, "/api/v1/streamers", strings.NewReader(`[{"url":"  ","name":"x","active":true}]`)))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("空 POST 应返回 400，实际 %d", w.Code)
	}
	// 换行符被清洗，防止注入额外行。
	w = httptest.NewRecorder()
	s.handleStreamers(w, httptest.NewRequest(http.MethodPost, "/api/v1/streamers", strings.NewReader(`[{"url":"https://example.invalid/B\n#injected","name":"Bob\r\nEvil","active":true}]`)))
	if w.Code != http.StatusOK {
		t.Fatalf("POST 失败: %d", w.Code)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(got), "\n") != 2 {
		t.Fatalf("应只有 2 行，存在换行注入: %q", string(got))
	}
}

func TestStatusIncludesActiveWorkers(t *testing.T) {
	prev := app.CfgStore
	t.Cleanup(func() { app.CfgStore = prev })
	app.CfgStore = config.NewStore(filepath.Join(t.TempDir(), "config.json"))
	app.CfgStore.Replace(config.Config{Workers: 4})
	w := httptest.NewRecorder()
	newTestServer().handleStatus(w, httptest.NewRequest(http.MethodGet, "/api/v1/status", nil))
	body := w.Body.String()
	if w.Code != http.StatusOK || !strings.Contains(body, `"activeWorkers"`) || !strings.Contains(body, `"workers":4`) {
		t.Fatalf("状态接口缺少活跃线程数或配置上限: code=%d body=%s", w.Code, body)
	}
}

func TestHandleConfigWriteFailureLeavesOriginal(t *testing.T) {
	prev := app.CfgStore
	t.Cleanup(func() { app.CfgStore = prev })
	app.CfgStore = config.NewStore(t.TempDir())
	app.CfgStore.Replace(config.Config{Workers: 3})
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, "/api/v1/config", strings.NewReader(`{"workers":7}`))
	newTestServer().handleConfig(w, req)
	if w.Code != http.StatusInternalServerError || app.AppCfg().Workers != 3 {
		t.Fatalf("落盘失败不应生效: code=%d workers=%d", w.Code, app.AppCfg().Workers)
	}
}

func TestHandleConfigPreservesSeparateRecorderSettings(t *testing.T) {
	prev := app.CfgStore
	t.Cleanup(func() { app.CfgStore = prev })
	file := filepath.Join(t.TempDir(), "config.json")
	app.CfgStore = config.NewStore(file)
	app.CfgStore.Replace(config.Config{Builtin: config.BuiltinSettings{HighlightMergeGap: 15}})
	for _, tc := range []struct {
		body string
		want int
	}{
		{`{"workers":7}`, 15},
		{`{"workers":7,"builtin":{"highlight_merge_gap":0}}`, 0},
	} {
		req := httptest.NewRequest(http.MethodPut, "/api/v1/config", strings.NewReader(tc.body))
		w := httptest.NewRecorder()
		newTestServer().handleConfig(w, req)
		got, err := config.Load(file)
		if err != nil || w.Code != 200 || got.Builtin.HighlightMergeGap != tc.want {
			t.Fatalf("%s: code=%d gap=%d err=%v", tc.body, w.Code, got.Builtin.HighlightMergeGap, err)
		}
	}
}
