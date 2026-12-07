// Package recorder — 录制写入看门狗（假死流检测 + 实时码率计算）与会话运行时指标。
package recorder

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

var (
	// stallCheckInterval 写入活性采样周期（测试可调短）。
	stallCheckInterval = 30 * time.Second
	// stallMaxZeroTicks 连续零增长采样次数上限：默认 6 × 30s = 3 分钟无字节写入判为假死流。
	stallMaxZeroTicks = 6
	// stallMaxRestarts 单场最多自动因假死重连次数，防止上游死流无限重开。
	stallMaxRestarts = 5
	// diskCheckInterval 录制中途磁盘剩余空间巡检周期（测试可调短）。
	diskCheckInterval = 60 * time.Second
)

// stallWatchdog 跟踪单次录制会话的字节增长，产出实时写入码率并判定假死流。
// 纯状态机，无全局状态与 I/O，便于单元测试覆盖。
type stallWatchdog struct {
	maxZeroTicks int
	initialized  bool
	lastBytes    int64
	zeroTicks    int
}

func newStallWatchdog(maxZeroTicks int) *stallWatchdog {
	if maxZeroTicks < 1 {
		maxZeroTicks = stallMaxZeroTicks
	}
	return &stallWatchdog{maxZeroTicks: maxZeroTicks}
}

// Sample 输入当前会话总写入字节数与距上次采样时长，返回格式化码率与是否触发假死。
func (w *stallWatchdog) Sample(totalBytes int64, elapsed time.Duration) (bitrate string, stalled bool) {
	if !w.initialized {
		w.initialized = true
		w.lastBytes = totalBytes
		if totalBytes > 0 && elapsed > 0 {
			return formatBitrate(totalBytes, elapsed), false
		}
		if totalBytes == 0 {
			w.zeroTicks = 1
			return "0 kbps", w.zeroTicks >= w.maxZeroTicks
		}
		return "", false
	}

	delta := totalBytes - w.lastBytes
	if delta > 0 {
		w.lastBytes = totalBytes
		w.zeroTicks = 0
		return formatBitrate(delta, elapsed), false
	}

	// 新分片切换或临时清理导致总字节回退时，重置基线但不算增长
	if totalBytes < w.lastBytes {
		w.lastBytes = totalBytes
	}
	w.zeroTicks++
	return "0 kbps", w.zeroTicks >= w.maxZeroTicks
}

// formatBitrate 将增量字节与时间窗口格式化为易读直播码率（Mbps / kbps）。
func formatBitrate(deltaBytes int64, d time.Duration) string {
	if deltaBytes <= 0 || d <= 0 {
		return "0 kbps"
	}
	bps := float64(deltaBytes*8) / d.Seconds()
	if bps < 1000 {
		return "0 kbps"
	}
	if bps < 1_000_000 {
		return fmt.Sprintf("%.0f kbps", bps/1000)
	}
	return fmt.Sprintf("%.2f Mbps", bps/1_000_000)
}

// sessionSegmentBytes 统计本场录制在 dir 下已落盘的 .ts 分片总字节数。
// 必须用 os.Stat 而非 DirEntry.Info，规避 Windows 对在写文件返回缓存 size=0。
func sessionSegmentBytes(dir, prefix string) int64 {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	var total int64
	for _, e := range entries {
		if e.IsDir() || !strings.HasPrefix(e.Name(), prefix) || !strings.HasSuffix(e.Name(), ".ts") {
			continue
		}
		if st, err := os.Stat(filepath.Join(dir, e.Name())); err == nil {
			total += st.Size()
		}
	}
	return total
}

// sleepWithContext 可被 ctx 立即打断的休眠，用于平台风控退避与网络重试。
func sleepWithContext(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// ============================================================================
// 会话级运行时标记与可观测指标（key = platform_roomID）
// ============================================================================

var (
	builtinStallRestart      sync.Map // 假死重连标记
	builtinStallCount        sync.Map // 本场假死重连次数
	builtinDiskSwitchRestart sync.Map // 录制中途切换备选盘重开标记
	builtinLiveBitrate       sync.Map // 实时写入码率（仅录制中有效）
	builtinLiveTitle         sync.Map // 当前直播标题
	builtinLastError         sync.Map // 最近一次探测/断流错误摘要
	builtinReconnectCount    sync.Map // 本场断流/重连累计次数
	builtinShortFailStreak   sync.Map // 连续短时（<20s）异常退出次数，用于 CDN 节点轮换 / FLV→HLS 降级
	builtinRealRoomID        sync.Map // 平台真实数字 room_id（抖音 id_str / B站 room_id），供旁路弹幕采集使用
	builtinDanmakuCount      sync.Map // 本场已采集弹幕条数
)

func markStallRestart(key string) { builtinStallRestart.Store(key, true) }
func isStallRestart(key string) bool {
	_, ok := builtinStallRestart.Load(key)
	return ok
}
func clearStallRestart(key string) bool {
	_, ok := builtinStallRestart.LoadAndDelete(key)
	return ok
}

func stallCount(key string) int {
	if v, ok := builtinStallCount.Load(key); ok {
		if n, ok := v.(int); ok {
			return n
		}
	}
	return 0
}
func setStallCount(key string, n int) { builtinStallCount.Store(key, n) }
func resetStallCount(key string)      { builtinStallCount.Delete(key) }

func markDiskSwitchRestart(key string) { builtinDiskSwitchRestart.Store(key, true) }
func isDiskSwitchRestart(key string) bool {
	_, ok := builtinDiskSwitchRestart.Load(key)
	return ok
}
func clearDiskSwitchRestart(key string) bool {
	_, ok := builtinDiskSwitchRestart.LoadAndDelete(key)
	return ok
}

func setLiveBitrate(key, rate string) {
	if rate == "" {
		builtinLiveBitrate.Delete(key)
		return
	}
	builtinLiveBitrate.Store(key, rate)
}
func getLiveBitrate(key string) string {
	if v, ok := builtinLiveBitrate.Load(key); ok {
		return v.(string)
	}
	return ""
}
func clearLiveBitrate(key string) { builtinLiveBitrate.Delete(key) }

func setLiveTitle(key, title string) {
	title = strings.TrimSpace(title)
	if title == "" {
		return
	}
	builtinLiveTitle.Store(key, title)
}
func getLiveTitle(key string) string {
	if v, ok := builtinLiveTitle.Load(key); ok {
		return v.(string)
	}
	return ""
}
func clearLiveTitle(key string) { builtinLiveTitle.Delete(key) }

func setLastError(key, msg string) {
	msg = strings.TrimSpace(msg)
	if len(msg) > 160 {
		msg = msg[:160] + "…"
	}
	if msg == "" {
		builtinLastError.Delete(key)
		return
	}
	builtinLastError.Store(key, msg)
}
func getLastError(key string) string {
	if v, ok := builtinLastError.Load(key); ok {
		return v.(string)
	}
	return ""
}
func clearLastError(key string) { builtinLastError.Delete(key) }

func incReconnectCount(key string) int {
	n := reconnectCount(key) + 1
	builtinReconnectCount.Store(key, n)
	return n
}
func reconnectCount(key string) int {
	if v, ok := builtinReconnectCount.Load(key); ok {
		if n, ok := v.(int); ok {
			return n
		}
	}
	return 0
}
func resetReconnectCount(key string) { builtinReconnectCount.Delete(key) }

func incShortFailStreak(key string) int {
	n := shortFailStreak(key) + 1
	builtinShortFailStreak.Store(key, n)
	return n
}
func shortFailStreak(key string) int {
	if v, ok := builtinShortFailStreak.Load(key); ok {
		if n, ok := v.(int); ok {
			return n
		}
	}
	return 0
}
func resetShortFailStreak(key string) { builtinShortFailStreak.Delete(key) }

func setRealRoomID(key, id string) {
	id = strings.TrimSpace(id)
	if id != "" {
		builtinRealRoomID.Store(key, id)
	}
}
func getRealRoomID(key string) string {
	if v, ok := builtinRealRoomID.Load(key); ok {
		return v.(string)
	}
	return ""
}

func addDanmakuCount(key string, delta int) {
	if delta <= 0 {
		return
	}
	cur := getDanmakuCount(key)
	builtinDanmakuCount.Store(key, cur+delta)
}
func getDanmakuCount(key string) int {
	if v, ok := builtinDanmakuCount.Load(key); ok {
		if n, ok := v.(int); ok {
			return n
		}
	}
	return 0
}
func resetDanmakuCount(key string) { builtinDanmakuCount.Delete(key) }

// resetSessionRuntimeMetrics 复位本场直播计数与运行指标（下播或任务移除时调用）。
func resetSessionRuntimeMetrics(key string) {
	resetFlawCount(key)
	resetStallCount(key)
	resetReconnectCount(key)
	resetShortFailStreak(key)
	resetDanmakuCount(key)
	clearLiveBitrate(key)
	clearLiveTitle(key)
}
