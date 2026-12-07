// Package recorder — 存储溢出护栏：主落盘目录剩余空间跌破阈值时，新录制自动切到
// 白名单备选目录里剩余空间最大且达标的那个；主目录恢复后自动切回（主目录优先，
// 天然无抖动）。备选目录全部不足时维持主目录并告警——绝不自动扫盘乱找。
// 设计与全链路约束见 docs/plans/2026-09-30-storage-fallback.md。
package recorder

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"upload/internal/fsutil"
)

// AlertHook 存储护栏告警出口，由 app 注入 SendAlert（recorder 不可反向 import app）。
// 为 nil 时只记运行日志。
var AlertHook func(level, title, message string)

// freeSpaceFn 磁盘剩余空间探测（字节），测试可注入替换。
var freeSpaceFn = fsutil.FreeSpace

// storageAlertCooldown 同类存储告警的节流间隔。
const storageAlertCooldown = 30 * time.Minute

var (
	storageAlertMu   sync.Mutex
	storageAlertLast = map[string]time.Time{}
)

// FallbackRoots 返回归一化后的备选落盘根目录（Clean/去空/去重/剔除与主目录重复项）。
// 配置层 ApplyDefaults 已归一化一次，这里兜底运行时直接改内存配置的场景。
func FallbackRoots() []string {
	c := Config()
	primary := filepath.Clean(getBuiltinSavePath())
	seen := map[string]bool{primary: true}
	out := make([]string, 0, len(c.SavePathFallbacks))
	for _, p := range c.SavePathFallbacks {
		p = filepath.Clean(strings.TrimSpace(p))
		if p == "" || p == "." || seen[p] {
			continue
		}
		seen[p] = true
		out = append(out, p)
	}
	return out
}

// RecordRoots 返回主目录 + 全部备选目录（录制产物可能存在的所有根目录）。
// 供高光分析、统计汇总等需要跨根遍历的冷路径使用。
func RecordRoots() []string {
	return append([]string{getBuiltinSavePath()}, FallbackRoots()...)
}

// ResolveRecordRoot 为一次新录制选择落盘根目录：
//  1. 未配置备选目录 → 功能关闭，返回主目录；
//  2. 主目录剩余 ≥ 阈值 → 主目录；
//  3. 备选中剩余 ≥ 阈值且最大者 → 该备选（首次切换时建目录 + 告警）；
//  4. 备选全部不足 → 维持主目录并告警（节流），不乱找。
func ResolveRecordRoot() string {
	primary := getBuiltinSavePath()
	fallbacks := FallbackRoots()
	if len(fallbacks) == 0 {
		return primary
	}
	minFree := int64(Config().MinFreeGB * 1073741824)
	if freeSpaceFn(primary) >= minFree {
		return primary
	}
	best, bestFree := "", int64(-1)
	for _, fb := range fallbacks {
		if f := freeSpaceFn(fb); f > bestFree {
			best, bestFree = fb, f
		}
	}
	if best != "" && bestFree >= minFree {
		if err := os.MkdirAll(best, os.ModePerm); err != nil {
			log.Printf("[BUILTIN][STORAGE][ERR] 备选目录不可创建 %s: %v，维持主目录", best, err)
			return primary
		}
		alertStorage("switch", "warning", "录制存储已切换备选目录",
			fmt.Sprintf("主目录 %s 剩余 %.1fGB（阈值 %.0fGB），新录制自动切换到备选目录 %s（剩余 %.1fGB）。",
				primary, gb(freeSpaceFn(primary)), Config().MinFreeGB, best, gb(bestFree)))
		return best
	}
	alertStorage("overflow", "error", "录制存储空间告急",
		fmt.Sprintf("主目录 %s 剩余 %.1fGB，备选目录均低于阈值 %.0fGB，新录制只能继续写主目录，请尽快清理磁盘。",
			primary, gb(freeSpaceFn(primary)), Config().MinFreeGB))
	return primary
}

// alertStorage 记日志并经 AlertHook 下发控制台告警，同一 reason 节流。
func alertStorage(reason, level, title, message string) {
	log.Printf("[BUILTIN][STORAGE] %s: %s", title, message)
	if AlertHook == nil {
		return
	}
	storageAlertMu.Lock()
	defer storageAlertMu.Unlock()
	if t, ok := storageAlertLast[reason]; ok && time.Since(t) < storageAlertCooldown {
		return
	}
	storageAlertLast[reason] = time.Now()
	AlertHook(level, title, message)
}

// diskHardStopBytes 硬红线剩余空间（1GB）：所有可用目录都跌破此值时停止拉流/提前收尾，
// 防止彻底写爆磁盘导致系统、数据库或配置原子写失败。
var diskHardStopBytes int64 = 1 << 30

// midRecordDiskAction 录制中途磁盘巡检的决策结论。
type midRecordDiskAction int

const (
	diskActionOK midRecordDiskAction = iota
	diskActionSwitch
	diskActionHardStop
)

// EvaluateMidRecordDisk 在录制中途评估当前落盘目录的剩余空间：
//  1. 若配置了备选目录且当前目录跌破 MinFreeGB，且另有满足阈值的根目录 → diskActionSwitch；
//  2. 若无处可切且当前目录已跌破硬红线 diskHardStopBytes（且目录确实存在）→ diskActionHardStop；
//  3. 其余情况 → diskActionOK。
func EvaluateMidRecordDisk(currentRoot string) (midRecordDiskAction, string, int64) {
	curClean := filepath.Clean(currentRoot)
	curFree := freeSpaceFn(curClean)
	fallbacks := FallbackRoots()
	minFree := int64(Config().MinFreeGB * 1073741824)

	if len(fallbacks) > 0 && curFree < minFree {
		best, bestFree := "", int64(-1)
		for _, root := range RecordRoots() {
			rc := filepath.Clean(root)
			if rc == curClean {
				continue
			}
			if f := freeSpaceFn(rc); f > bestFree {
				best, bestFree = rc, f
			}
		}
		if best != "" && bestFree >= minFree {
			if err := os.MkdirAll(best, os.ModePerm); err == nil {
				alertStorage("mid_switch", "warning", "录制中途自动切换存储目录",
					fmt.Sprintf("当前录制目录 %s 剩余 %.1fGB（低于阈值 %.0fGB），将优雅切段并切至 %s（剩余 %.1fGB）。",
						curClean, gb(curFree), Config().MinFreeGB, best, gb(bestFree)))
				return diskActionSwitch, best, curFree
			}
		}
	}

	if curFree < diskHardStopBytes {
		if st, err := os.Stat(curClean); err == nil && st.IsDir() {
			alertStorage("hard_stop", "error", "录制磁盘触及硬红线，已中止写入",
				fmt.Sprintf("目录 %s 剩余仅 %.2fGB（低于硬红线 %.1fGB）且无可用备选盘，已优雅收尾保护系统盘，请尽快清理空间。",
					curClean, gb(curFree), gb(diskHardStopBytes)))
			return diskActionHardStop, "", curFree
		}
	}
	return diskActionOK, "", curFree
}

// IsAllStorageCriticallyFull 判断主目录及全部备选目录是否均跌破硬红线（1GB）。
// 用于监控循环在拉起新 ffmpeg 前熔断，避免 0 空间时每 30 秒空转失败刷屏。
func IsAllStorageCriticallyFull() bool {
	roots := RecordRoots()
	checkedAny := false
	for _, r := range roots {
		rc := filepath.Clean(r)
		if st, err := os.Stat(rc); err != nil || !st.IsDir() {
			continue
		}
		checkedAny = true
		if freeSpaceFn(rc) >= diskHardStopBytes {
			return false
		}
	}
	if !checkedAny {
		return false
	}
	alertStorage("hard_stop", "error", "录制磁盘触及硬红线，暂停新开录制",
		fmt.Sprintf("所有录制目录剩余空间均低于 %.1fGB，已暂缓拉起新录制，空间恢复后自动继续。", gb(diskHardStopBytes)))
	return true
}

func gb(bytes int64) float64 {
	return float64(bytes) / 1073741824
}
