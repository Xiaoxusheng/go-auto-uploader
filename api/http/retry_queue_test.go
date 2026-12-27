package httpapi

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"

	"upload/internal/app"
	"upload/internal/config"
)

func TestRetryQueueKeepsFailuresUntilSuccess(t *testing.T) {
	origStore, origSignal, origRunning := app.CfgStore, app.TriggerScanCh, app.IsRunning()
	origFailed, origWaiting := atomic.LoadInt64(&app.QueueFailCount), atomic.LoadInt64(&app.QueueCount)
	defer func() {
		app.CfgStore, app.TriggerScanCh = origStore, origSignal
		app.SetRunning(origRunning)
		app.QueueFail.Delete("retry-keep")
		atomic.StoreInt64(&app.QueueFailCount, origFailed)
		atomic.StoreInt64(&app.QueueCount, origWaiting)
	}()
	app.CfgStore = config.NewStore(filepath.Join(t.TempDir(), "config.json"))
	app.QueueFail.Store("retry-keep", struct{}{})
	atomic.StoreInt64(&app.QueueFailCount, 1)
	atomic.StoreInt64(&app.QueueCount, 0)
	srv := newTestServer()
	for _, tc := range []struct {
		running bool
		enabled bool
		status  int
	}{
		{false, true, http.StatusConflict},
		{true, false, http.StatusConflict},
		{true, true, http.StatusOK},
	} {
		app.SetRunning(tc.running)
		app.TriggerScanCh = make(chan string, 1)
		app.CfgStore.Replace(config.Config{EnableUpload: tc.enabled})
		w := httptest.NewRecorder()
		srv.handleControlRetryFailQueue(w, httptest.NewRequest("POST", "/api/v1/control/retry-fail-queue", nil))
		if w.Code != tc.status {
			t.Errorf("running=%t enabled=%t: HTTP %d, want %d", tc.running, tc.enabled, w.Code, tc.status)
		}
		if _, ok := app.QueueFail.Load("retry-keep"); !ok || atomic.LoadInt64(&app.QueueFailCount) != 1 || atomic.LoadInt64(&app.QueueCount) != 0 {
			t.Fatal("尚未实际入队就清除了失败记录或虚增等待数")
		}
		if tc.status == http.StatusOK && len(app.TriggerScanCh) != 1 {
			t.Fatal("未触发重扫")
		}
	}
}
