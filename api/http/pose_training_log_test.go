package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"upload/internal/app"
)

// 隔离 /live 读到的训练目录，并用新鲜的空队列避免启动真实下载目录的异步扫描。
func setupPoseLogTest(t testing.TB) string {
	t.Helper()
	oldRoot := poseTrainRoot
	poseTrainRoot = t.TempDir()
	poseQueueMu.Lock()
	oldAt := poseQueueCache.at
	poseQueueCache.at = time.Now()
	poseQueueMu.Unlock()
	oldCfg := app.AppCfg()
	cfg := oldCfg
	cfg.EnableEncryption = false
	app.CfgStore.Replace(cfg)
	t.Cleanup(func() {
		app.CfgStore.Replace(oldCfg)
		poseQueueMu.Lock()
		poseQueueCache.at = oldAt
		poseQueueMu.Unlock()
		poseTrainRoot = oldRoot
	})
	return poseTrainRoot
}

func TestPoseLogLivePartialLine(t *testing.T) {
	root := setupPoseLogTest(t)
	data := "  [1/4] 片一: 99 帧 / 2 段预标\r\n" +
		"  [2/4] 帧不足，跳过 片二 (9)\r\n" +
		"  [3/4] 片三: 续跑复用 88 秒特征 / 3 段预标\r\n" +
		strings.Repeat("  正在处理  \r\n", 20) + "[4/4]"
	if err := os.WriteFile(filepath.Join(root, "autotrain_hourly.log"), []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/pose_training/live", nil)
	rec := httptest.NewRecorder()
	new(Server).handlePoseTrainingLive(rec, req)
	var resp struct {
		Code int
		Data struct {
			Logs    []string
			Last    map[string]any   `json:"last_done"`
			Done    []map[string]any `json:"recent_done"`
			Skipped []map[string]any `json:"recent_skipped"`
		}
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	got := resp.Data
	if resp.Code != 200 || len(got.Logs) != 14 || got.Logs[0] != "autotrain_hourly.log │ 正在处理" || got.Logs[13] != "autotrain_hourly.log │ [4/4]" {
		t.Fatalf("实时日志展示不符: %+v", resp)
	}
	if got.Last["clip"] != "片三" || got.Last["idx"] != float64(3) || len(got.Done) != 2 || got.Done[1]["clip"] != "片一" ||
		len(got.Skipped) != 1 || got.Skipped[0]["frames"] != float64(9) {
		t.Fatalf("应从展示范围以外的完整记录解析最近处理结果: %+v", got)
	}
}

func TestPoseLogTailBounded(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ingest.log")
	// 读取起点落在一行中间，其右侧即使像完成记录也不能解析。
	data := "旧记录\n" + strings.Repeat("x", 2*poseLogTailBytes) +
		"[1/2] 残行: 20 帧 / 1 段预标\n新记录一\n新记录二\n新记录三\n"
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	for n, want := range map[int][]string{
		0:   nil,
		2:   {"新记录二", "新记录三"},
		800: {"新记录一", "新记录二", "新记录三"},
	} {
		got, err := poseReadLogTail(path, n)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("n=%d 期望 %v，实际 %d 行，err=%v", n, want, len(got), err)
		}
	}
}

func TestPoseLogSourcesAndRotation(t *testing.T) {
	root := setupPoseLogTest(t)
	now := time.Now().Truncate(time.Second)
	write := func(name, data string, at time.Time) {
		t.Helper()
		path := filepath.Join(root, name)
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
	}
	write("review_ingest_old.log", "最早", now.Add(-3*time.Minute))
	write("review_ingest.log", "入池 1\n入池 2\n", now.Add(-2*time.Minute))
	write("autotrain_hourly.log", "小时任务", now.Add(-time.Minute))
	write("nightly_train_1.log", "  夜训  \n", now)
	write("unrelated.log", "忽略", now.Add(time.Minute))
	if err := os.Mkdir(filepath.Join(root, "ingest_dir.log"), 0o700); err != nil {
		t.Fatal(err)
	}
	summary, _ := poseTrainingLogs(1, false)
	if !slices.Equal(summary, []string{"nightly_train_1.log │   夜训  ", "review_ingest.log │ 入池 2"}) {
		t.Fatalf("总览使用最新两份入池/夜训日志: %q", summary)
	}
	live, at := poseTrainingLogs(800, true)
	if !slices.Equal(live, []string{"nightly_train_1.log │ 夜训"}) || !at.Equal(now.Add(-time.Minute)) {
		t.Fatalf("应展示最新日志，入池时间只看小时任务和入池日志: %q, %v", live, at)
	}
	nightly := filepath.Join(root, "nightly_train_1.log")
	if err := os.Rename(nightly, nightly+".old"); err != nil {
		t.Fatal(err)
	}
	live, _ = poseTrainingLogs(800, true)
	if !slices.Equal(live, []string{"autotrain_hourly.log │ 小时任务"}) {
		t.Fatalf("日志轮换后应读取现有最新文件: %q", live)
	}
}

func BenchmarkPoseLogLive(b *testing.B) {
	root := setupPoseLogTest(b)
	line := "  [1/1] 测试切片: 480 帧 / 3 段预标\n"
	data := strings.Repeat(line, (8<<20)/len(line))
	if err := os.WriteFile(filepath.Join(root, "review_ingest.log"), []byte(data), 0o600); err != nil {
		b.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/pose_training/live", nil)
	s := new(Server)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		s.handlePoseTrainingLive(httptest.NewRecorder(), req)
	}
}
