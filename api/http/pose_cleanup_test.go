package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func setupCleanupAPI(t *testing.T) (*Server, *http.ServeMux) {
	t.Helper()
	root := setupPoseLogTest(t)
	t.Setenv("DOWNLOADS_ROOT", t.TempDir())
	if err := os.MkdirAll(filepath.Join(root, "_pose_pilot", "frames"), 0700); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{
		"_pose_pilot/clips_config.json": "[]",
		"_pose_pilot/gold_review.json":  "{}",
		"pose_features_go.json":         "{}",
	} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	s := New(Options{})
	mux := http.NewServeMux()
	s.Register(mux)
	return s, mux
}

func cleanupAPIRequest(t *testing.T, h http.Handler, method, path, body string, code int) poseCleanupStatus {
	t.Helper()
	req := httptest.NewRequest(method, "/api/v1/pose_training/cleanup"+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != code {
		t.Fatalf("got %d, want %d: %s", w.Code, code, w.Body.String())
	}
	var resp struct {
		Data poseCleanupStatus `json:"data"`
	}
	if code == 200 {
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatal(err)
		}
	}
	return resp.Data
}

func TestPoseCleanupHTTPAndSchedule(t *testing.T) {
	s, mux := setupCleanupAPI(t)
	status := cleanupAPIRequest(t, mux, "GET", "", "", 200)
	if !status.Available || status.Enabled || status.KeepDays != 90 {
		t.Fatalf("default %+v", status)
	}
	cleanupAPIRequest(t, mux, "GET", "/preview", "", 405)
	cleanupAPIRequest(t, mux, "DELETE", "", "", 405)
	for _, bad := range []string{`{}`, `{"keep_days":6}`, `{"keep_days":3651}`, `{"keep_days":0.5}`} {
		cleanupAPIRequest(t, mux, "POST", "/preview", bad, 400)
	}
	const enable = `{"enabled":true,"keep_days":30,"confirmed":true}`
	const disable = `{"enabled":false,"keep_days":30}`
	cleanupAPIRequest(t, mux, "POST", "", enable, 409)
	cleanupAPIRequest(t, mux, "POST", "/preview", `{"keep_days":30}`, 200)
	if _, err := os.Stat(cleanupSettingsPath()); !os.IsNotExist(err) {
		t.Fatal("预览写入了设置")
	}
	cleanupAPIRequest(t, mux, "POST", "", `{"enabled":true,"keep_days":30}`, 409)
	cleanupAPIRequest(t, mux, "POST", "", `{"enabled":true,"keep_days":31,"confirmed":true}`, 409)
	s.poseCleanup.previewAt = time.Now().Add(-16 * time.Minute)
	cleanupAPIRequest(t, mux, "POST", "", enable, 409)
	cleanupAPIRequest(t, mux, "POST", "/preview", `{"keep_days":30}`, 200)
	start := time.Now()
	cfg := cleanupAPIRequest(t, mux, "POST", "", enable, 200)
	if !cfg.Enabled || cfg.NextRun.Before(start.Add(24*time.Hour)) || cfg.LastRun != nil {
		t.Fatalf("enabled %+v", cfg)
	}
	// 重新创建管理器验证设置持久化，且调度只在到期后运行一次。
	var m poseCleanupManager
	tick := func(now time.Time) poseCleanupStatus {
		t.Helper()
		if err := m.runIfDue(t.Context(), now); err != nil {
			t.Fatal(err)
		}
		return cleanupAPIRequest(t, mux, "GET", "", "", 200)
	}
	if tick(start).LastRun != nil {
		t.Fatal("提前执行")
	}
	result := tick(cfg.NextRun)
	if result.LastRun == nil || result.LastResult == nil || !result.LastRun.Equal(cfg.NextRun) {
		t.Fatalf("missing report %+v", result)
	}
	if next := tick(cfg.NextRun.Add(time.Hour)); !next.NextRun.Equal(result.NextRun) {
		t.Fatal("24 小时内重复执行")
	}
	child, cancel := context.WithCancel(t.Context())
	defer cancel()
	s.poseCleanup.cancel = cancel
	if cleanupAPIRequest(t, mux, "POST", "", disable, 200).Enabled || child.Err() == nil {
		t.Fatal("停用未取消任务")
	}
	if tick(result.NextRun).Enabled {
		t.Fatal("停用后意外重启")
	}
}

func TestPoseCleanupInvalidSettings(t *testing.T) {
	s, mux := setupCleanupAPI(t)
	for _, bad := range []string{"{", `{"enabled":true,"keep_days":90}`, `{"enabled":true,"keep_days":-1}`} {
		if err := os.WriteFile(cleanupSettingsPath(), []byte(bad), 0600); err != nil {
			t.Fatal(err)
		}
		if err := s.poseCleanup.runIfDue(t.Context(), time.Now()); err == nil {
			t.Fatal("无效配置未阻止执行")
		}
		cleanupAPIRequest(t, mux, "GET", "", "", 500)
	}
}

func TestPoseCleanupMissingData(t *testing.T) {
	_, mux := setupCleanupAPI(t)
	t.Setenv("DOWNLOADS_ROOT", filepath.Join(t.TempDir(), "missing"))
	status := cleanupAPIRequest(t, mux, "GET", "", "", 200)
	if status.Available {
		t.Fatal("原片目录缺失时应禁用")
	}
	cleanupAPIRequest(t, mux, "POST", "/preview", `{"keep_days":90}`, 409)
}

func TestPoseCleanupRequiresLogin(t *testing.T) {
	s, mux := setupCleanupAPI(t)
	for _, path := range []string{"", "/preview"} {
		cleanupAPIRequest(t, s.Middleware(mux), "POST", path, `{"enabled":true,"keep_days":90,"confirmed":true}`, 401)
	}
}

func TestPoseCleanupEmptyFolderHasNoThumb(t *testing.T) {
	setupCleanupAPI(t)
	pilot := filepath.Join(poseTrainRoot, "_pose_pilot")
	if err := os.WriteFile(filepath.Join(pilot, "clips_config.json"), []byte(`[{"clip":"empty"},{"clip":"retained"}]`), 0600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"empty", "retained"} {
		if err := os.Mkdir(filepath.Join(pilot, "frames", name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(pilot, "frames", "retained", "f_0001.jpg"), []byte("photo"), 0600); err != nil {
		t.Fatal(err)
	}
	poseClipsMu.Lock()
	poseClipsCache.clips = nil
	poseClipsMu.Unlock()
	t.Cleanup(func() {
		poseClipsMu.Lock()
		poseClipsCache.clips = nil
		poseClipsMu.Unlock()
	})
	clips, err := poseReadClips()
	if err != nil || len(clips) != 2 || clips[0].Thumb || !clips[1].Thumb {
		t.Fatalf("缩略图状态错误 %+v %v", clips, err)
	}
}
