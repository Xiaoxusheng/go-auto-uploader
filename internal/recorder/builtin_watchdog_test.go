package recorder

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestFormatBitrate(t *testing.T) {
	cases := []struct {
		bytes int64
		d     time.Duration
		want  string
	}{
		{0, 30 * time.Second, "0 kbps"},
		{100, 0, "0 kbps"},
		{50, 30 * time.Second, "0 kbps"},
		{1500 * 1000, 30 * time.Second, "400 kbps"},   // 1.5MB / 30s = 400 kbps
		{22500 * 1000, 30 * time.Second, "6.00 Mbps"}, // 22.5MB / 30s = 6.00 Mbps
	}
	for _, c := range cases {
		if got := formatBitrate(c.bytes, c.d); got != c.want {
			t.Errorf("formatBitrate(%d, %s) = %q, want %q", c.bytes, c.d, got, c.want)
		}
	}
}

func TestStallWatchdogLifecycle(t *testing.T) {
	wd := newStallWatchdog(3)
	// 首次采样：已有写入，直接产出码率且不假死
	rate, stalled := wd.Sample(15*1000*1000, 30*time.Second)
	if stalled || rate != "4.00 Mbps" {
		t.Fatalf("first sample: rate=%q stalled=%v", rate, stalled)
	}

	// 正常增长
	rate, stalled = wd.Sample(30*1000*1000, 30*time.Second)
	if stalled || rate != "4.00 Mbps" {
		t.Fatalf("growth sample: rate=%q stalled=%v", rate, stalled)
	}

	// 连续两次零增长：尚未达阈值 3
	for i := 1; i <= 2; i++ {
		rate, stalled = wd.Sample(30*1000*1000, 30*time.Second)
		if stalled || rate != "0 kbps" {
			t.Fatalf("zero tick #%d: rate=%q stalled=%v", i, rate, stalled)
		}
	}

	// 恢复写入 → 零增长计数清零
	rate, stalled = wd.Sample(33*1000*1000, 30*time.Second)
	if stalled || rate != "800 kbps" {
		t.Fatalf("recover sample: rate=%q stalled=%v", rate, stalled)
	}

	// 再次连续 3 次零增长 → 触发假死
	for i := 1; i <= 2; i++ {
		if _, stalled = wd.Sample(33*1000*1000, 30*time.Second); stalled {
			t.Fatalf("should not stall on tick %d", i)
		}
	}
	if rate, stalled = wd.Sample(33*1000*1000, 30*time.Second); !stalled || rate != "0 kbps" {
		t.Fatalf("tick 3 should stall: rate=%q stalled=%v", rate, stalled)
	}
}

func TestSessionSegmentBytes(t *testing.T) {
	dir := t.TempDir()
	prefix := "anchor_2026-12-07_14-00-00"
	_ = os.WriteFile(filepath.Join(dir, prefix+"_000.ts"), make([]byte, 1000), 0o644)
	_ = os.WriteFile(filepath.Join(dir, prefix+"_001.ts"), make([]byte, 2500), 0o644)
	_ = os.WriteFile(filepath.Join(dir, prefix+"_002.ts.flaw"), make([]byte, 9999), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "other_000.ts"), make([]byte, 8888), 0o644)

	if got := sessionSegmentBytes(dir, prefix); got != 3500 {
		t.Fatalf("sessionSegmentBytes = %d, want 3500", got)
	}
}

func TestStallAndDiskSwitchNoOfflineNotify(t *testing.T) {
	oldHooks := hooks
	var notified []string
	hooks.Notify = func(title, _ string) { notified = append(notified, title) }
	t.Cleanup(func() { hooks = oldHooks })

	for _, tc := range []struct {
		room   string
		mark   func(string)
		clear  func(string) bool
		status string
	}{
		{"stall_room", markStallRestart, clearStallRestart, "假死重连中"},
		{"disk_room", markDiskSwitchRestart, clearDiskSwitchRestart, "切换存储中"},
	} {
		key := "Douyin_" + tc.room
		t.Cleanup(func() {
			builtinStatusMap.Delete(key)
			builtinTaskStates.Delete(key)
			clearBuiltinDebounce(key)
			tc.clear(key)
		})
		builtinTaskStates.Store(key, "running")
		updateBuiltinStatus("Douyin", tc.room, "测试", "", "uhd", "录制中")
		notified = nil
		tc.mark(key)
		updateBuiltinStatus("Douyin", tc.room, "测试", "", "uhd", tc.status)
		if len(notified) != 0 {
			t.Fatalf("%s 不应触发下播通知: %v", tc.status, notified)
		}
	}
}

func TestKuaishouThrottleCancelable(t *testing.T) {
	// 模拟快手处于 5 分钟风控冷却窗口，验证 ctx 取消能在瞬间打断等待
	kuaishouRiskMu.Lock()
	oldStreak, oldHold := kuaishouRiskStreak, kuaishouRiskHoldUntil
	kuaishouRiskStreak = 10
	kuaishouRiskHoldUntil = time.Now().Add(5 * time.Minute)
	kuaishouRiskMu.Unlock()

	kuaishouFetchMu.Lock()
	oldLast := kuaishouLastFetch
	kuaishouFetchMu.Unlock()

	t.Cleanup(func() {
		kuaishouRiskMu.Lock()
		kuaishouRiskStreak, kuaishouRiskHoldUntil = oldStreak, oldHold
		kuaishouRiskMu.Unlock()
		kuaishouFetchMu.Lock()
		kuaishouLastFetch = oldLast
		kuaishouFetchMu.Unlock()
	})

	ctx, cancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
	defer cancel()

	start := time.Now()
	err := kuaishouThrottle(ctx)
	elapsed := time.Since(start)
	if err == nil {
		t.Fatal("冷却期内取消 ctx 应返回错误")
	}
	if elapsed > time.Second {
		t.Fatalf("ctx 取消应快速打断风控等待，实际耗时 %s", elapsed)
	}
}

func TestControlProbeNowAndCutNow(t *testing.T) {
	oldHooks := hooks
	hooks.ParseEncryptedRequest = func(r *http.Request, target any) error {
		return json.NewDecoder(r.Body).Decode(target)
	}
	hooks.SendJSONSuccess = func(w http.ResponseWriter, _ *http.Request, _ any) {
		w.WriteHeader(http.StatusOK)
	}
	hooks.SendJSONError = func(w http.ResponseWriter, _ *http.Request, status int, msg string) {
		http.Error(w, msg, status)
	}
	t.Cleanup(func() { hooks = oldHooks })

	const platform, room = "Douyin", "ctrl_quick_room"
	key := platform + "_" + room
	t.Cleanup(func() {
		builtinTaskStates.Delete(key)
		builtinStatusMap.Delete(key)
		builtinCancels.Delete(key)
		clearConfigRestart(key)
	})

	call := func(action string) int {
		body, _ := json.Marshal(map[string]string{
			"action":   action,
			"platform": platform,
			"room_id":  room,
		})
		req := httptest.NewRequest(http.MethodPost, "/api/v1/builtin_recorder/control", bytes.NewReader(body))
		rec := httptest.NewRecorder()
		apiRecorderControl(rec, req)
		return rec.Code
	}

	// 1) 暂停态 probe_now → 400
	builtinTaskStates.Store(key, "paused")
	if code := call("probe_now"); code != http.StatusBadRequest {
		t.Fatalf("暂停态 probe_now 应返回 400，实际 %d", code)
	}

	// 2) 休眠态 probe_now → 200 并调用 cancel 唤醒
	ctx1, cancel1 := context.WithCancel(context.Background())
	builtinTaskStates.Store(key, "running")
	builtinStatusMap.Store(key, &BuiltinTaskStatus{Platform: platform, RoomID: room, Status: "未开播等待中"})
	builtinCancels.Store(key, context.CancelFunc(cancel1))
	if code := call("probe_now"); code != http.StatusOK {
		t.Fatalf("休眠态 probe_now 应返回 200，实际 %d", code)
	}
	if ctx1.Err() == nil {
		t.Fatal("probe_now 应取消休眠上下文以立即探测")
	}

	// 3) 非录制态 cut_now → 400
	if code := call("cut_now"); code != http.StatusBadRequest {
		t.Fatalf("未录制时 cut_now 应返回 400，实际 %d", code)
	}

	// 4) 录制中 probe_now 不应打断录制；cut_now 应打 configRestart 标记并取消当前会话
	ctx2, cancel2 := context.WithCancel(context.Background())
	builtinStatusMap.Store(key, &BuiltinTaskStatus{Platform: platform, RoomID: room, Status: "录制中"})
	builtinCancels.Store(key, context.CancelFunc(cancel2))
	if code := call("probe_now"); code != http.StatusOK {
		t.Fatalf("录制中 probe_now 应返回 200，实际 %d", code)
	}
	if ctx2.Err() != nil {
		t.Fatal("录制中 probe_now 不得打断录制会话")
	}
	if code := call("cut_now"); code != http.StatusOK {
		t.Fatalf("录制中 cut_now 应返回 200，实际 %d", code)
	}
	if ctx2.Err() == nil || !isConfigRestart(key) {
		t.Fatalf("cut_now 应打 configRestart 并取消会话: ctxErr=%v flag=%v", ctx2.Err(), isConfigRestart(key))
	}
}
