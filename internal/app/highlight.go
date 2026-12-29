package app

import (
	"context"
	"crypto/sha1"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"upload/internal/config"
	"upload/internal/danmaku"
	"upload/internal/fsutil"
	"upload/internal/hashstore"
	"upload/internal/highlight"
	"upload/internal/pose"
	"upload/internal/posecache"
	"upload/internal/procutil"
	"upload/internal/recorder"
)

// 高光分析的调度节奏与稳定性判据。
const (
	// highlightScanInterval 扫描周期。切片落盘后不必急着分析。
	highlightScanInterval = 2 * time.Minute
	// highlightStableAge 切片 mtime 超过此值才认为「已写完」。
	// 录制中的分片一直在写，过早分析会读到半截文件。
	highlightStableAge = 3 * time.Minute
	// highlightMinClipSize 小于此大小的分片没有分析价值（多为会话收尾碎片）。
	highlightMinClipSize = 1 << 20 // 1MB
	highlightStatusName  = "highlight_status.json"
	highlightTimeout     = 60 * time.Minute
	// 三段各自的预算（都从 highlightTimeout 派生，总上限不变）。
	// 必须分段：此前一条 ctx 通吃 probe+姿态门+cut，慢门把 60 分钟吃光后
	// 第一段裁切直接 context deadline exceeded —— 白烧一个 worker 整小时，
	// 还换个「失败待重试」（线上 2026-11-08 实测 5 次，单片耗时 27–57 分钟）。
	highlightProbeTimeout = 25 * time.Minute
	highlightGateTimeout  = 20 * time.Minute
	highlightCutTimeout   = 15 * time.Minute
	// highlightBatchSize 每轮最多分析的切片数。一轮只做一个的话，积压永远追不上
	// 上传流程删除源文件的速度；做太多又会长时间占住调度协程、和录制抢 IO。
	highlightBatchSize = 3
	// highlightClaimPressureTTL 磁盘告急时的认领有效期。
	// 正常认领保留（默认 2 小时，可配）是按「分析排队能追上」估的；盘快满时必须
	// 先把空间还给录制，所以压到 10 分钟 —— 还没轮到的片子会被上传流程按「已上传即删源」处理。
	highlightClaimPressureTTL = 10 * time.Minute
	// highlightClaimMinFreeGB 录制盘「告急」阈值下限（GB）。
	// 低于该值不再认领源片：认领意味着源片要等分析结束才删，盘快满时继续认领
	// 只会让录制先死。宁可少一个高光，也不能把录制盘写死。
	highlightClaimMinFreeGB = 5
	// highlightDiskWarnEvery 磁盘告急日志的节流间隔。
	highlightDiskWarnEvery = 30 * time.Minute
	// maxHighlightAttempts 同一个切片最多尝试分析几次。
	// 失败不再是一次性死判：切片可能只是赶上了转换进程正在读同一个文件、
	// 或磁盘 IO 抖动 —— 线上就有一个完全正常的切片因一次这样的失败被永久跳过。
	maxHighlightAttempts = 3
	// maxHighlightTotalAttempts 单个切片的累计失败硬上限（跨轮不清零）。
	// 正常路径靠 Rounds 收敛；这里兜住「Rounds 涨不上去」的异常路径 ——
	// 线上出现过 attempts 涨到 306、rounds 仍是 0 的切片：永远不算定论，
	// 源片就永远不被删除，最终把录制盘写满。
	maxHighlightTotalAttempts = 12
)

// highlightClaimTTL 认领后的最长保留时间。认领的前提是高光循环会来处理它，
// 若循环停摆（服务暂停、协程卡住）这些文件会一直占盘，所以超时即放弃认领。
//
// 默认 2 小时（历史常量）；可用 builtin.highlight_claim_ttl_min（分钟）调大 ——
// 分析吞吐追不上录制速度时，源片排队超过保留期就会被 highlightReapStaleClaims
// 清掉，之后分析必然扑空（2026-10-23 线上大面积 No such file 即由此而来），
// 此时把保留期拉长到能盖住排队时长即可，改配置即热生效、无需重编译。
// 边界钳制见 config.ClaimTTLMinutes。
func highlightClaimTTL() time.Duration {
	return time.Duration(AppCfg().Builtin.ClaimTTLMinutes()) * time.Minute
}

// highlightEntry 是单个切片的分析结果记录，用于避免重复分析。
type highlightEntry struct {
	AnalyzedAt string `json:"analyzed_at"`
	Segments   int    `json:"segments"`
	Output     string `json:"output,omitempty"` // 产出的高光文件名；空 = 未检出
	Size       int64  `json:"size,omitempty"`
	Err        string `json:"err,omitempty"`
	// Attempts 本轮已失败次数，只在 Err 非空时有意义；达到上限进入冷却期。
	Attempts int `json:"attempts,omitempty"`
	// Rounds 冷却重试已开的轮数（见 highlightRetryCooldown）；达到上限彻底放弃。
	Rounds int `json:"rounds,omitempty"`
	// Total 累计失败次数，跨轮不清零，用于兜住 Rounds 异常不增长的路径。
	// 旧状态文件没有该字段，反序列化为 0，天然兼容。
	Total int `json:"total,omitempty"`
}

var (
	highlightMu       sync.Mutex
	highlightState    = map[string]highlightEntry{}
	highlightStatePos string
	highlightLoaded   bool

	// highlightStateSaveMu 串行化「全量快照 → 落盘」：多 worker 并发写时，
	// 后落盘的快照必须包含先落盘的条目，否则会互相覆盖。
	highlightStateSaveMu sync.Mutex

	// highlightClaimed 记录「上传流程已处理完、但高光还没分析」的源文件（path → 认领时刻）。
	// uploader.Pipeline 删源前通过 highlightClaim 询问，认领成功就不删，
	// 改由高光模块分析完（无论成败）自行清理。
	highlightClaimed sync.Map

	// highlightTargetDirs 是「开了高光的主播录像目录」前缀缓存（统一正斜杠）。
	// 认领判断不能每次都去算 HighlightTargets —— 它会调 GetBuiltinRecorderTasks，
	// 而后者要 walk 每个主播目录统计 FileSize，代价极高。
	highlightTargetDirsMu sync.RWMutex
	highlightTargetDirs   []string
)

// highlightLoop 周期性扫描录像目录，对已写完的切片做高光分析。
//
// 每轮最多投递 highlightBatchSize 片。
// 分析要解一遍码，与录制进程抢 CPU 和磁盘 IO，串行是历史默认（workers=1）；
// 吞吐追不上录制速度时（积压持续增长）可配 highlight_analyze_workers 开多路并行。
func highlightLoop() {
	// 先把目标目录缓存建起来，否则服务刚起的前两分钟内
	// highlightClaim 无从判断归属，会放行上传流程删源。
	highlightRefreshTargets()

	// 每轮按最新设置更新并行上限。调低时让已开始的分析正常完成，避免丢片。
	limits := make(chan int)
	go dispatchHighlightTasks(highlightTaskCh, limits, runHighlightTask)
	limits <- highlightWorkerLimit(AppCfg().Builtin)

	t := time.NewTicker(highlightScanInterval)
	defer t.Stop()
	for range t.C {
		if !IsRunning() {
			continue
		}
		// 兜底清理放在最前面：它处理的是「正常路径永远碰不到」的文件，
		// 且内部自带间隔控制，不会每轮都 walk。
		highlightSweepExpiredSources()
		limits <- highlightWorkerLimit(AppCfg().Builtin)
		highlightSchedulePass()
	}
}

// highlightTask 一次分析任务：源片路径 + 产物目录。
type highlightTask struct {
	src    string
	outDir string
}

// highlightTaskCh 调度协程每轮扫描出的任务队列，worker 协程消费。
// 缓冲 64 足够吸收多轮投递；满时调度侧丢弃 —— 目录本身就是积压队列，下轮重扫。
var highlightTaskCh = make(chan highlightTask, 64)

// highlightInFlight 已投递（含排队中）的源片，**键是内容标识 highlightStateKey**（不是路径）。
//
// channel 里的任务最多要等 batchSize×workers 片分析完才被消费，期间下一轮扫描会再次扫到
// 同一片，不查重就会让两个 worker 分析同一个文件。
//
// 必须按内容去重：TS→MP4 封装后同一份录像换了文件名，若按路径查重，两个 worker 会同时解
// 同一份内容并写同一个 `<名>_highlight.mp4` 产物 —— 一边上传一边被覆写，最坏传上去半截文件。
var highlightInFlight sync.Map

// dispatchHighlightTasks 独占并发计数。达到上限时暂停接收，排队的分片仍由原队列去重。
func dispatchHighlightTasks(tasks <-chan highlightTask, limits <-chan int, run func(highlightTask)) {
	const maxWorkers = 4
	done := make(chan struct{}, maxWorkers)
	active, limit := 0, 0
	for {
		var ready <-chan highlightTask
		if active < limit {
			ready = tasks
		}
		select {
		case n, ok := <-limits:
			if !ok {
				return
			}
			limit = min(maxWorkers, max(1, n))
		case task, ok := <-ready:
			if !ok {
				return
			}
			active++
			go func() {
				run(task)
				done <- struct{}{}
			}()
		case <-done:
			active--
		}
	}
}

func runHighlightTask(task highlightTask) {
	key := highlightStateKey(task.src)
	defer highlightInFlight.Delete(key)
	if IsRunning() {
		analyzeClip(task.src, task.outDir, highlightOptions(AppCfg().Builtin))
	}
}

// highlightSweepInterval 兜底清理的执行间隔。
// walk 一遍录像根目录有实打实的 IO 开销，没必要每轮（2 分钟）都做。
const highlightSweepInterval = time.Hour

// highlightLastSweep 上次兜底清理时刻；只在 highlightLoop 这一个协程里读写。
var highlightLastSweep time.Time

// highlightSweepExpiredSources 按 highlight_source_retention_days 兜底清理超期源片。
//
// 为什么需要它：正常的两条删除路径（上传完成即删 / 高光分析完即删）都要求
// 「流程摸到过这个文件」，而下面三类文件永远不会被摸到：
//   - 上传反复失败、重试耗尽后被 pipeline 直接 return 的
//   - 高光分析队列排不上队的（分析吞吐低于录制速度时会积压，详见 findStableClips 的正序说明）
//   - 主播已从名单移除后留下的孤儿目录
//
// 它们会一直占盘，直到把磁盘吃满。这里是最后一道闸：**最长保留 N 天**，
// 到点一律放行删除 —— 宁可漏掉一个还没传出去的源片，也不让磁盘被吃满
// （与 highlightClaimTTL 同一取舍）。显式配 0 或负值可关闭本清理。
func highlightSweepExpiredSources() {
	if os.Getenv("POSE_LEARN_ROOT") != "" {
		return
	}
	days := AppCfg().Builtin.SourceRetentionDays()
	if days <= 0 {
		return
	}
	now := time.Now()
	if !highlightLastSweep.IsZero() && now.Sub(highlightLastSweep) < highlightSweepInterval {
		return
	}
	highlightLastSweep = now

	removed, freed := highlightSweepRoots(ScanRoots(), now.AddDate(0, 0, -days))
	if removed > 0 {
		log.Printf("[HIGHLIGHT] 🧹 兜底清理：删除 %d 个超过 %d 天的源片，释放 %.1f MB",
			removed, days, float64(freed)/1048576)
	}
}

// highlightSweepRoots 在每个根目录下删除 mtime 早于 cutoff 的切片，
// 返回「删除数量」与「释放字节数」。
//
// 抽成不依赖全局配置的纯函数，是为了能直接单测 —— 这是会真删文件的逻辑。
//
// 目录形状必须与录制落盘完全一致：**<根>/<主播>/<日期>/<切片>**（三层）。
// 注意这里的 root 是平台根（如 …/抖音直播），比 findStableClips 的入参
// （那是单个主播目录）多一层，别写少。
func highlightSweepRoots(roots []string, cutoff time.Time) (int, int64) {
	removed, freed := 0, int64(0)
	for _, root := range roots {
		anchors, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, anchor := range anchors {
			if !anchor.IsDir() {
				continue
			}
			anchorDir := filepath.Join(root, anchor.Name())
			days, derr := os.ReadDir(anchorDir)
			if derr != nil {
				continue
			}
			for _, day := range days {
				if !day.IsDir() {
					continue
				}
				dir := filepath.Join(anchorDir, day.Name())
				entries, rerr := os.ReadDir(dir)
				if rerr != nil {
					continue
				}
				for _, e := range entries {
					// 「高光」是子目录，被 IsDir 挡掉；_highlight 产物被 isClipName 挡掉。
					if e.IsDir() || !isClipName(e.Name()) {
						continue
					}
					info, ierr := e.Info()
					if ierr != nil || !info.ModTime().Before(cutoff) {
						continue
					}
					full := filepath.Join(dir, e.Name())
					// 仍在上传队列 / 高光队列里的切片不能删：这些文件还没被处理完，
					// 删掉会让队头任务指向不存在的文件（上传长期失败时正好会躺满保留期），
					// 等于静默丢数据。
					if TaskQueue.Contains(full) || mapKeyExists(&highlightInFlight, highlightStateKey(full)) || mapKeyExists(&highlightClaimed, full) {
						continue
					}
					size := info.Size()
					if err := os.Remove(full); err != nil {
						continue
					}
					removed++
					freed += size
				}
			}
		}
	}
	return removed, freed
}

// mapKeyExists 判断 sync.Map 是否含某个 key。
func mapKeyExists(m *sync.Map, key string) bool {
	_, ok := m.Load(key)
	return ok
}

// highlightPass 执行一轮扫描。
//
// 顺序刻意如此：先投递被上传流程认领的文件 —— 它们已经上传完、正等着释放磁盘，
// 留得越久越占空间；再按常规扫描补漏。每轮最多投递 highlightBatchSize 个新任务
// （N 个 worker 并行消费），投递前查 highlightInFlight 防止同一片被重复分析。
func highlightSchedulePass() {
	hlLastPassMu.Lock()
	hlLastPass = time.Now()
	hlLastPassMu.Unlock()
	highlightReapStaleClaims()
	highlightRefreshTargets()

	cfg := AppCfg()
	targets := recorder.HighlightTargets(cfg.Builtin.HighlightEnable, cfg.Builtin.HighlightOnlyUpload)
	if len(targets) == 0 {
		return
	}
	onlyPrefixes := recorder.HighlightOnlyPrefixes(cfg.Builtin.HighlightOnlyUpload)

	budget := highlightBatchSize
	// 认领片优先入队；已在飞行中（排队/分析中）的占住名额但不再投递。
	highlightClaimed.Range(func(k, v interface{}) bool {
		if budget <= 0 {
			return false
		}
		path, ok := k.(string)
		if !ok {
			highlightClaimed.Delete(k)
			return true
		}
		if _, err := os.Stat(path); err != nil {
			// 文件已不在（别处删了），清掉认领记录即可
			highlightClaimed.Delete(path)
			return true
		}
		if e, ok := highlightStateGet(path); ok && highlightConcluded(e) {
			highlightDisposeSource(path)
			return true
		}
		// 冷却中的失败片：保留认领记录，等冷却期满（canRetry 恢复 true）再投递。
		// 这里必须真的判一次 canRetry —— 否则每轮 tick 都会把冷却片重新塞进队列，
		// 每次失败又刷新 AnalyzedAt，冷却永远重新计时、Rounds 永不递增（永不放弃）。
		if !highlightCanRetry(path) {
			return true
		}
		outDir := highlightOutDirFor(path)
		if outDir == "" {
			highlightDisposeSource(path)
			return true
		}
		if _, busy := highlightInFlight.LoadOrStore(highlightStateKey(path), true); busy {
			budget--
			return true
		}
		select {
		case highlightTaskCh <- highlightTask{src: path, outDir: outDir}:
			budget--
		default:
			highlightInFlight.Delete(highlightStateKey(path))
			return false // 队列满，本轮到此为止
		}
		return true
	})

	for _, tgt := range targets {
		if budget <= 0 {
			return
		}
		for _, src := range findStableClips(tgt.SaveDir) {
			if budget <= 0 {
				return
			}
			if !highlightCanRetry(src) {
				// 已有定论但还躺在盘上的。这类文件这辈子不会再被任何删除路径碰到 ——
				// analyzeClip 早就跑过、dispose 也早就做过，而常规扫描每轮又会撞到它。
				// 这里补一刀：「只传高光」的原片没有上传凭证这道闸（本来就不上传），
				// 有定论即清；其余的留给 pipeline 和兜底清理，不在这里耗 IO 查哈希。
				if matchHighlightOnlyPrefix(src, onlyPrefixes, recorder.HighlightDirName) {
					highlightDisposeSource(src)
				}
				continue
			}
			if _, busy := highlightInFlight.LoadOrStore(highlightStateKey(src), true); busy {
				continue
			}
			// 产物跟原片放同一个日期目录下（<主播>/<日期>/高光/），
			// 而不是全堆在 <主播>/高光/ —— 后者会把多天的高光混在一起。
			select {
			case highlightTaskCh <- highlightTask{src: src, outDir: filepath.Join(filepath.Dir(src), recorder.HighlightDirName)}:
				budget--
			default:
				highlightInFlight.Delete(highlightStateKey(src))
				return // 队列满，本轮到此为止
			}
		}
	}
}

// highlightRefreshTargets 刷新「开了高光的主播录像目录」前缀缓存。
// 由 highlightLoop 每轮调用；highlightClaim 走缓存是为了避开
// GetBuiltinRecorderTasks 里 walk 每个主播目录统计 FileSize 的开销。
func highlightRefreshTargets() {
	cfg := AppCfg()
	targets := recorder.HighlightTargets(cfg.Builtin.HighlightEnable, cfg.Builtin.HighlightOnlyUpload)
	dirs := make([]string, 0, len(targets))
	for _, tgt := range targets {
		dirs = append(dirs, filepath.ToSlash(filepath.Clean(tgt.SaveDir)))
	}
	highlightTargetDirsMu.Lock()
	highlightTargetDirs = dirs
	highlightTargetDirsMu.Unlock()
}

// highlightDiskFreeFn 录制盘剩余空间探测，测试可注入替换。
var highlightDiskFreeFn = fsutil.FreeSpace

// highlightDiskTight 录制盘是否已低于安全水位。
//
// 阈值取 min_free_gb 与 highlightClaimMinFreeGB 的较大者：前者是录制侧
// 「快满了要切备选盘」的口径，高光让路不能比它更晚。探测失败（返回 0）按
// 「不紧张」处理，避免因为一次 statfs 异常就停掉全部高光。
func highlightDiskTight() bool {
	roots := recorder.RecordRoots()
	if len(roots) == 0 {
		return false
	}
	free := highlightDiskFreeFn(roots[0])
	if free <= 0 {
		return false
	}
	return free < int64(highlightPressureMinFreeGB()*1073741824)
}

// highlightPressureMinFreeGB 让路阈值的实际 GB 数（min_free_gb 与下限取较大者）。
//
// 单独抽出来是因为日志必须报真实数值：只印常量下限会把「配了 10GB 因而 10GB 就让路」
// 说成「低于 5GB」，排查时按 5GB 去找磁盘水位永远对不上。
func highlightPressureMinFreeGB() float64 {
	minGB := AppCfg().Builtin.MinFreeGB
	if minGB < highlightClaimMinFreeGB {
		minGB = highlightClaimMinFreeGB
	}
	return minGB
}

var (
	highlightDiskWarnMu sync.Mutex
	highlightDiskWarnAt time.Time
)

// warnHighlightDiskPressure 磁盘告急日志节流：每 30 分钟最多一条，避免刷屏。
func warnHighlightDiskPressure() {
	highlightDiskWarnMu.Lock()
	defer highlightDiskWarnMu.Unlock()
	if time.Since(highlightDiskWarnAt) < highlightDiskWarnEvery {
		return
	}
	highlightDiskWarnAt = time.Now()
	log.Printf("[HIGHLIGHT] 💾 录制盘剩余空间低于 %.0fGB，暂停认领源片：优先保证录制，上传完成后直接删源",
		highlightPressureMinFreeGB())
}

// highlightClaim 供 uploader.Pipeline.BeforeRemove 调用：判断这个源文件能不能删。
//
// 返回 true = 放行删除；false = 高光接管，pipeline 不要删。
// 只有「落在开了高光的主播目录下、且还没分析过」的源文件才拦下来 ——
// 上传流程在切片封口后一两分钟内就完成转换+上传+删除，而高光的稳定期是 3 分钟，
// 不拦的话高光永远读不到文件（这正是此前 0 产出的原因）。
//
// 判定用「真定论」（highlightConcluded）而不是 highlightCanRetry：
// 失败达上限但还在冷却期的片要留给自动重试，放行删除就没得重了。
func highlightClaim(path string) bool {
	if path == "" {
		return true
	}
	// 只认领真正的录像切片；若同时开启了弹幕随片上传与高光弹幕融合，在原片高光未定论前
	// 暂保同名 .xml 不被提前删源，等原片定论后再放行。
	if strings.EqualFold(filepath.Ext(path), ".xml") {
		cfg := AppCfg().Builtin
		if cfg.HighlightDanmakuW > 0 && highlightOutDirFor(path) != "" {
			if e, ok := highlightStateGet(strings.TrimSuffix(path, filepath.Ext(path)) + ".ts"); !ok || !highlightConcluded(e) {
				if !highlightDiskTight() {
					return false
				}
			}
		}
		return true
	}
	if !isClipName(filepath.Base(path)) {
		return true
	}
	// 已有真定论的（已产出 / 未检出 / 重试轮数耗尽）没必要再留
	if e, ok := highlightStateGet(path); ok && highlightConcluded(e) {
		return true
	}
	if highlightOutDirFor(path) == "" {
		return true
	}
	// 转换残壳：这个 .ts 已经有同名 .mp4 了，高光不会再分析它（findStableClips 已跳过），
	// 除非此刻真有 worker 正在读它。没人读就放行删除 —— 否则它会变成「谁都不认领、
	// 谁都删不掉」的孤儿文件，只能等兜底清理按天数慢慢回收。
	if highlightIsConvertedShell(path) && !mapKeyExists(&highlightInFlight, highlightStateKey(path)) {
		return true
	}
	// 磁盘告急：不再认领，让上传流程上传成功后立刻删源。高光分析本身也要写临时
	// 文件，盘满时它必然失败 —— 继续认领只会把「既没高光、又没空间录制」两头都输掉。
	if highlightDiskTight() {
		warnHighlightDiskPressure()
		return true
	}
	// 只在首次认领时记录时刻。每次扫描都刷新时间戳会让 TTL 永远不到期，
	// 认领就退化成「永久保留」—— 线上 26G 源片堆到写满磁盘正是这么来的。
	highlightClaimed.LoadOrStore(path, time.Now())
	return false
}

// highlightCanRetry 判断某个切片是否还值得再分析一次。
//
// 「有定论」的两种情况不再重试：已产出高光、明确未检出（整段都很平，重跑结论一样）。
// 失败片走「冷却重试」：单轮内最多 maxHighlightAttempts 次；失败达上限进入
// highlightRetryCooldown 冷却期，期满自动复活开新一轮（最多 maxHighlightRetryRounds 轮）。
// 只有「从未分析过」「还有剩余次数」「冷却期满待复活」返回 true。
func highlightCanRetry(path string) bool {
	e, ok := highlightStateGet(path)
	if !ok {
		return true // 从未分析过
	}
	if e.Output != "" {
		return false // 已产出
	}
	if e.Err == "" {
		return false // 未检出，是有效结论
	}
	if e.Total >= maxHighlightTotalAttempts {
		return false // 累计失败到硬上限，不再浪费 CPU
	}
	if e.Rounds >= maxHighlightRetryRounds {
		return false // 重试轮数耗尽，彻底放弃
	}
	if e.Attempts < maxHighlightAttempts {
		return true // 本轮还有剩余次数
	}
	return !highlightCooldownActive(e) // 冷却期满 → 复活重试
}

// highlightConcluded 分析的「真定论」：产出、未检出、重试轮数耗尽。
// 与 highlightCanRetry=false 的差异：失败达上限但还在冷却期的片 canRetry=false
// 却不是定论 —— 删源/放行的判定必须用本函数，否则冷却片会被删掉没得重试。
func highlightConcluded(e highlightEntry) bool {
	if e.Output != "" {
		return true
	}
	if e.Err == "" && e.AnalyzedAt != "" {
		return true // 未检出
	}
	if e.Rounds >= maxHighlightRetryRounds {
		return true
	}
	// 累计失败硬上限：兜住 Rounds 涨不上去的异常路径（见 maxHighlightTotalAttempts）。
	return e.Err != "" && e.Total >= maxHighlightTotalAttempts
}

// highlightRetryCooldown 失败达上限后的冷却期：磁盘满/IO 抖动这类「时段性」故障
// 恢复后自动重试，而不是一次性判死（线上有一批片因换装重启撞上失败被永久跳过）。
const highlightRetryCooldown = 45 * time.Minute

// maxHighlightRetryRounds 冷却重试的最大轮数（每轮内最多 maxHighlightAttempts 次）。
// 真正损坏的文件每轮最多浪费 3 次快速失败，总上限 9 次后彻底放弃、源片照常处置。
const maxHighlightRetryRounds = 3

// highlightCooldownActive 失败片是否还在冷却期内（以最后一次失败时刻为基准）。
// AnalyzedAt 缺失或解析失败按「冷却中」处理（保守不复活，避免旧数据触发全量重跑）。
func highlightCooldownActive(e highlightEntry) bool {
	last, err := time.ParseInLocation("2006-01-02 15:04:05", e.AnalyzedAt, time.Local)
	if err != nil {
		return true
	}
	return time.Since(last) < highlightRetryCooldown
}

// highlightMaybeRevive 冷却期满时把失败片重置为可重试状态（attempts 清零、轮数+1）。
// 由 analyzeClip 入口调用：能走到这里的必然通过了 highlightCanRetry 的冷却判定。
func highlightMaybeRevive(src string) {
	e, ok := highlightStateGet(src)
	if !ok || e.Output != "" || e.Err == "" {
		return
	}
	if e.Attempts < maxHighlightAttempts || e.Rounds >= maxHighlightRetryRounds {
		return
	}
	if highlightCooldownActive(e) {
		return
	}
	e.Attempts = 0
	e.Rounds++
	highlightStateSet(src, e)
	log.Printf("[HIGHLIGHT] 🔁 %s 冷却期满，自动重试第 %d 轮", filepath.Base(src), e.Rounds)
}

// highlightRecordFailure 记录一次分析失败并累计尝试次数，返回累计次数。
//
// 必须「读旧值 → 改 → 写回」，不能直接覆盖整个 entry ——
// 那样 Attempts 永远是 1，重试就没了上限。
func highlightRecordFailure(src string, err error) int {
	return highlightRecordFailureSeg(src, 0, err)
}

// highlightRecordFailureSeg 记录失败并累计次数，segments 用于保留「检出 N 段」
// 这类展示信息（MkdirAll 失败等场景需要）。
func highlightRecordFailureSeg(src string, segments int, err error) int {
	prev, _ := highlightStateGet(src)
	prev.Segments = segments
	prev.Output = ""
	prev.Size = 0
	prev.Err = err.Error()
	prev.Attempts++
	prev.Total++
	highlightStateSet(src, prev)
	return prev.Attempts
}

// highlightPermanentFailure 识别「文件本身坏了」的 ffmpeg 报错。
//
// 这类错误重试多少次结果都一样（截断的 MP4 没有 moov，永远解不开），
// 必须一次性判死：否则每轮都重新分析同一个坏片，源片永远等不到「定论」，
// 于是一直占着磁盘 —— 实测单片被重试了 300+ 次。
func highlightPermanentFailure(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	for _, s := range []string{
		"moov atom not found",
		"Invalid data found when processing input",
		"could not find codec parameters",
	} {
		if strings.Contains(msg, s) {
			return true
		}
	}
	return false
}

// highlightLogFailure 记录失败并打日志，把「还会不会重试」说清楚。
func highlightLogFailure(stage, base, src string, err error) {
	if highlightPermanentFailure(err) {
		prev, _ := highlightStateGet(src)
		prev.Segments = 0
		prev.Output = ""
		prev.Size = 0
		prev.Err = err.Error()
		prev.Attempts = maxHighlightAttempts
		prev.Rounds = maxHighlightRetryRounds
		prev.Total = maxHighlightTotalAttempts
		highlightStateSet(src, prev)
		log.Printf("[HIGHLIGHT] ❌ %s失败 %s: %v（文件已损坏，永久跳过）", stage, base, err)
		return
	}
	n := highlightRecordFailure(src, err)
	if n >= maxHighlightAttempts {
		log.Printf("[HIGHLIGHT] ❌ %s失败 %s: %v（已试 %d 次，放弃重试）", stage, base, err, n)
		return
	}
	log.Printf("[HIGHLIGHT] ⚠️ %s失败 %s: %v（第 %d 次，稍后重试）", stage, base, err, n)
}

// highlightOutDirFor 判断路径是否落在某个高光目标的录像目录下，
// 是则返回该切片所在日期目录下的高光产物目录，否则返回空串。
func highlightOutDirFor(path string) string {
	p := filepath.ToSlash(filepath.Clean(path))
	highlightTargetDirsMu.RLock()
	dirs := highlightTargetDirs
	highlightTargetDirsMu.RUnlock()
	for _, dir := range dirs {
		if !strings.HasPrefix(p, dir+"/") {
			continue
		}
		// 高光产物自己（…/<日期>/高光/xxx_highlight.mp4）不算原片。
		// 只在主播目录之后的相对路径里找「高光/」，避免主播名本身叫「高光」时误判。
		if strings.Contains(p[len(dir)+1:], recorder.HighlightDirName+"/") {
			return ""
		}
		return filepath.Join(filepath.Dir(path), recorder.HighlightDirName)
	}
	return ""
}

// highlightDisposeSource 分析结束后的源文件处置。
//
// 判定的硬前提只有一个：**已经不需要这份原片了**。见 highlightShouldDeleteSource。
func highlightDisposeSource(src string) {
	_, claimed := highlightClaimed.LoadAndDelete(src)
	// 本机训练实例须保留有效原片，不能因主播开启了「只传高光」而删掉训练素材。
	if os.Getenv("POSE_LEARN_ROOT") != "" {
		return
	}
	// 定论 = 已产出 / 未检出 / 重试轮数耗尽（highlightConcluded）。
	// 失败但还在冷却期的片不是定论——留着等自动重试，删了就没得重了。
	e, _ := highlightStateGet(src)
	concluded := highlightConcluded(e)
	// 「只传高光」主播的原片从不进入上传流程，哈希库里永远不会有它的记录，
	// 所以这类文件只能靠「自己是否在名单里」判定；其余原片必须拿出上传凭证才敢删。
	onlyTarget := matchHighlightOnlyPrefix(src,
		recorder.HighlightOnlyPrefixes(AppCfg().Builtin.HighlightOnlyUpload), recorder.HighlightDirName)
	// 只有走到「未认领、有定论、又不是只传高光」这一步才值得查哈希库 —— FileHash 要通读整个文件。
	uploaded := false
	if !claimed && concluded && !onlyTarget {
		uploaded = highlightSourceUploaded(src)
	}
	if !highlightShouldDeleteSource(claimed, concluded, uploaded, onlyTarget) {
		return
	}
	if err := os.Remove(src); err != nil && !os.IsNotExist(err) {
		log.Printf("[HIGHLIGHT] ⚠️ 清理高光源文件失败 %s: %v", filepath.Base(src), err)
	}
}

// 高光分析可能早于上传完成。和上传管线使用同一份目标及远端校验规则。
func highlightSourceUploaded(src string) bool {
	if !IsRunning() || !AppCfg().EnableUpload {
		return false
	}
	root := DetectRoot(src)
	if root == "" {
		return false
	}
	p := ensurePipeline()
	_, target, ok := p.PreparePath(src, root)
	info, err := os.Stat(src)
	if !ok || err != nil {
		return false
	}
	uCtx := uploadContext()
	if uCtx.Err() != nil {
		return false
	}
	ctx, cancel := context.WithCancel(uCtx)
	defer cancel()
	if AppCtx != nil {
		detach := context.AfterFunc(AppCtx, cancel)
		defer detach()
	}
	return p.Confirmed(ctx, target, hashstore.FileHashContext(ctx, src), info.Size()) && IsRunning()
}

// highlightShouldDeleteSource 是删源判定的纯函数形式，便于单测。
//
// 口径（2026-09-23 调整）：不再要求主播必须在「只传高光」名单里才删 ——
// 只要「确定已经不需要留了」就删，本地不留原片：
//   - claimed：pipeline 已上传完成、把它从「上传后删除」流程里摘出来交给高光 → 必删
//   - onlyTarget：「只传高光」主播的原片压根不进上传流程，网盘上没有它的副本，
//     判定依据只能是「分析是否已有定论」，不能苛求上传凭证（否则永远删不掉）
//   - 其余：有定论 + 已上传（网盘确有副本）→ 删
//   - 还会重试 / 没传上去 → 保留，删了就没得传
func highlightShouldDeleteSource(claimed, concluded, uploaded, onlyTarget bool) bool {
	// 未定论（含「失败达上限但还在冷却期、等自动重试」的片）一律保留——
	// 删了就没得重了。claimed 的失败片同样保留：冷却期满后由常规扫描重新发现并投递。
	if !concluded {
		return false
	}
	// 删除凭证：pipeline 已把它交给高光（claimed）/ 从不上传的只传高光原片 / 网盘已有副本。
	return claimed || onlyTarget || uploaded
}

// highlightReapStaleClaims 回收超时未被处理的认领文件。
// 认领的前提是高光循环会来处理；若循环停摆，宁可漏一个高光也不要吃满磁盘。
func highlightReapStaleClaims() {
	if os.Getenv("POSE_LEARN_ROOT") != "" {
		return
	}
	now := time.Now()
	// 磁盘告急时缩短认领有效期：这时候「保住录制」比「多留一会儿等高光」重要。
	ttl := highlightClaimTTL()
	if highlightDiskTight() {
		ttl = highlightClaimPressureTTL
	}
	highlightClaimed.Range(func(k, v interface{}) bool {
		path, ok := k.(string)
		if !ok {
			highlightClaimed.Delete(k)
			return true
		}
		ts, _ := v.(time.Time)
		if now.Sub(ts) < ttl {
			return true
		}
		highlightClaimed.Delete(path)
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			log.Printf("[HIGHLIGHT] ⚠️ 清理超时认领文件失败 %s: %v", filepath.Base(path), err)
			return true
		}
		log.Printf("[HIGHLIGHT] 🧹 认领超时未处理，已清理 %s", filepath.Base(path))
		return true
	})
}

// 慢 CPU 只限制高光分析，并不限制同时录制多少个房间。
func highlightWorkerLimit(b config.BuiltinSettings) int {
	if g := b.HighlightPoseGate; g != nil && g.Enable && g.HeadFilterEnable && pose.LowCPU() {
		return 1
	}
	return b.HighlightAnalyzeWorkers
}

// EffectivePoseGate 返回实际生效的抽帧参数，不将慢 CPU 的运行时上限写回配置。
func EffectivePoseGate(g *config.HighlightPoseGateConfig) *config.HighlightPoseGateConfig {
	if g != nil && g.Enable && g.HeadFilterEnable && pose.LowCPU() {
		effective := *g
		effective.FPS = 1
		return &effective
	}
	return g
}

// highlightOptions 把全局配置映射成分析参数。
func highlightOptions(b config.BuiltinSettings) highlight.Options {
	o := highlight.DefaultOptions()
	o.MotionWeight = b.HighlightMotionW
	o.AudioWeight = b.HighlightAudioW
	o.DanmakuWeight = b.HighlightDanmakuW
	o.Threshold = b.HighlightThreshold
	o.MinDuration = b.HighlightMinDur
	o.MaxDuration = b.HighlightMaxDur
	o.MaxPerClip = b.HighlightPerClip
	o.MergeGap = b.HighlightMergeGap
	// 平滑窗口：仅 >0 时覆盖，否则沿用 DefaultOptions 的 5（与改动前行为一致）。
	// 调大它会压掉礼物特效/切场景那种几秒的孤立尖峰，但阈值必须同步调高，见 config.go 的注释。
	if b.HighlightSmoothWindow > 0 {
		o.SmoothWindow = b.HighlightSmoothWindow
	}
	// 迟滞：仅 (0,1) 时启用；0 = 纯阈值（历史行为）。
	if b.HighlightExitRatio > 0 && b.HighlightExitRatio < 1 {
		o.ExitRatio = b.HighlightExitRatio
	}
	if b.HighlightMinAC1 > 0 && b.HighlightMinAC1 < 1 {
		o.MinAC1 = b.HighlightMinAC1
	}
	// 姿态语义门：enable=true 才启用；参数已在 config applyDefaults 回落定标区间。
	if g := EffectivePoseGate(b.HighlightPoseGate); g != nil && g.Enable {
		o.PoseGate = &highlight.PoseGateParams{
			Enabled:   true,
			DetMin:    g.DetMin,
			VisMin:    g.VisMin,
			FaceMax:   g.FaceMax,
			KeepRatio: g.KeepRatio,
			FPS:       g.FPS,
			DllPath:   g.OnnxDll,
			ModelPath: g.OnnxModel,

			HeadFilterEnable: g.HeadFilterEnable,
			HeadModel:        g.HeadModel,
			HeadFrac:         g.HeadFrac,
		}
	}
	return o
}

func poseGateOptions(opts highlight.Options) pose.GateOptions {
	g := opts.PoseGate
	return pose.GateOptions{
		FPS:           g.FPS,
		Threads:       opts.Threads,
		DetMin:        g.DetMin,
		VisMin:        g.VisMin,
		FaceMax:       g.FaceMax,
		KeepRatio:     g.KeepRatio,
		HeadEnable:    g.HeadFilterEnable,
		HeadModelPath: g.HeadModel,
		HeadFrac:      g.HeadFrac,
		MinDuration:   opts.MinDuration,
	}
}

// findStableClips 列出目录下已写完的录像切片（savePath/主播/日期/*.ts），按修改时间**正序**。
//
// 正序（2026-09-23 起）：最老的切片排最前，先录的先分析。
//
// 此前是倒序，理由是「最新封口的才还没被上传流程删掉，先处理才有机会拿到高光」。
// 那个顾虑其实不成立 —— 本函数是实时列表，文件不在就不会被列出来；而真正的麻烦
// 出在另一头：倒序下每轮都从最新扫起，单轮预算又只有 highlightBatchSize 个，
// 于是只要录制速度 ≥ 分析吞吐，老切片就被新片无限插队、永远轮不到，
// 最终被兜底清理当垃圾删掉（线上实测因此积压 20+ GB 而高光几乎零产出）。
// 正序掐断这条无限积压：先录的先处理，队列不会越拖越长。
func findStableClips(root string) []string {
	days, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	now := time.Now()
	type clip struct {
		path string
		mod  time.Time
	}
	var clips []clip
	for _, day := range days {
		if !day.IsDir() {
			continue
		}
		dir := filepath.Join(root, day.Name())
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() || !isClipName(e.Name()) {
				continue
			}
			info, err := e.Info()
			if err != nil {
				continue
			}
			if info.Size() < highlightMinClipSize {
				continue
			}
			if now.Sub(info.ModTime()) < highlightStableAge {
				continue // 可能仍在写入
			}
			full := filepath.Join(dir, e.Name())
			// 转换残壳不分析：同名 .mp4 已存在，说明这份 .ts 已被上传流程封装过，
			// 内容会在 .mp4 上分析；再去解一遍 .ts 只是把产能白花一次
			// （而且 pipeline 随后就会删掉它，线上大量「No such file」失败正是这么来的）。
			if highlightIsConvertedShell(full) {
				continue
			}
			clips = append(clips, clip{path: full, mod: info.ModTime()})
		}
	}
	// 按 mtime **正序**排列：最老的切片排最前，优先被分析。
	//
	// 2026-09-23 由倒序改为正序。原因：倒序时每一轮都从最新的一片开始扫，而单轮预算
	// 只有 highlightBatchSize 个，于是只要「录制速度 ≥ 分析吞吐」，老切片就会被新片
	// 持续插队、永远轮不到 —— 线上实测因此积压了 20+ GB，那些片子最终被兜底清理
	// 当作垃圾删掉，高光一次都没提取过（分析吞吐约 13 片/小时，而单片要 4.5 分钟）。
	// 正序保证「先录的先分析」，积压不再无限增长。
	//
	// 代价：新切片排在队尾，积压多时高光产出会滞后。这是刻意选的取舍 ——
	// 宁可让高光晚一点出来，也不能让录制文件因为排不上队而被白删。
	sort.Slice(clips, func(i, j int) bool { return clips[i].mod.Before(clips[j].mod) })
	out := make([]string, len(clips))
	for i, c := range clips {
		out[i] = c.path
	}
	return out
}

// isClipName 判定是否为可分析的录像切片。
// 带 _highlight 的是本功能的产物，必须排除，否则会自我递归分析。
func isClipName(name string) bool {
	lower := strings.ToLower(name)
	if strings.Contains(lower, "_highlight") {
		return false
	}
	return strings.HasSuffix(lower, ".ts") || strings.HasSuffix(lower, ".mp4")
}

// clipTwinPath 返回同一份录像换封装后的孪生路径（.ts↔.mp4）；非录像切片返回空串。
func clipTwinPath(path string) string {
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".ts":
		return path[:len(path)-len(filepath.Ext(path))] + ".mp4"
	case ".mp4":
		return path[:len(path)-len(filepath.Ext(path))] + ".ts"
	}
	return ""
}

// highlightIsConvertedShell 判断这个 .ts 是否已是「转换残壳」：同名 .mp4 存在，
// 说明上传流程已经把它封装成 MP4（内容等价、且封装后 .ts 属于要清理的中间产物）。
func highlightIsConvertedShell(path string) bool {
	if !strings.HasSuffix(strings.ToLower(path), ".ts") {
		return false
	}
	twin := clipTwinPath(path)
	_, err := os.Stat(twin)
	return err == nil
}

// highlightOutputPath 生成高光产物路径：<原片所在目录>/高光/<原片名>_highlight.mp4。
//
// 放在原片同一个日期目录下（<主播>/<日期>/高光/）而不是 <主播>/高光/，
// 是为了让产物和原片一一对应，不把多天的高光混在一个目录里；
// 单独开一个「高光」子目录则是为了「只传高光」能按路径干净地做上传过滤。
func highlightOutputPath(outDir, src string) string {
	name := strings.TrimSuffix(filepath.Base(src), filepath.Ext(src))
	return filepath.Join(outDir, name+"_highlight.mp4")
}

// shouldSkipUpload 判定文件是否因「只传高光」而应当跳过上传。
//
// 放在 HandleFile 入口而不是扫描器里，是因为上传任务的来源不止扫描一处
// （录制结束、手动触发都会入队），入口收口才不会漏。
//
// ⚠️ 「跳过上传」的硬前提是**这份原片真的交到了高光手上**：只传高光意味着它不进
// 上传管线，也就没有第二个删源的人 —— 一旦高光没接手（或磁盘告急），原片既没人传
// 也没人删，只能无限占盘（线上单个主播因此堆过 14GB）。所以判据直接复用
// highlightClaim：它内含「非切片 / 已有定论 / 不在实际生效的高光目标目录 → 放行」，
// 以及磁盘告急时同样放行（优先保录制，走「上传成功即删源」）。
//
// 这里不再看全局 HighlightEnable：线上真实配置是「全局关 + 单主播 高光:1」，
// 只看全局开关会让只传高光整个失效（2026-11-08 实测：原片照传、高光产物零上传），
// 而实际生效面由 highlightClaim → highlightOutDirFor 按三态缓存给出。
func shouldSkipUpload(path string) bool {
	return shouldSkipUploadWith(path, recorder.HighlightOnlyPrefixes(AppCfg().Builtin.HighlightOnlyUpload))
}

// shouldSkipUploadWith 是 shouldSkipUpload 的纯函数形式（前缀表可注入，便于单测）。
//
// 两种「可以跳」：高光已经对这份原片出了定论（产出或未检出，留着只等清理，
// 上传它纯属白花带宽）；或高光当场认领了它（此后由分析结束的 dispose 删）。
// 剩下的是「高光根本没接手」——不在目标目录、不是录像切片、或磁盘告急让路：
// 这些必须照常上传，让「上传成功即删源」把空间收回去。
func shouldSkipUploadWith(path string, prefixes []string) bool {
	if !matchHighlightOnlyPrefix(path, prefixes, recorder.HighlightDirName) {
		return false
	}
	if e, ok := highlightStateGet(path); ok && highlightConcluded(e) {
		return true
	}
	return !highlightClaim(path)
}

// matchHighlightOnlyPrefix 是「只传高光」判定的纯函数形式，便于单测。
//
// 规则：文件属于某个「只传高光」的主播目录，且不在其高光产物 / 截图归档目录下 → 跳过。
// 前缀比较统一转正斜杠并补一个分隔符，避免「菜菜很忙」误匹配到「菜菜很忙2」。
func matchHighlightOnlyPrefix(path string, prefixes []string, hlDir string) bool {
	if len(prefixes) == 0 {
		return false
	}
	p := filepath.ToSlash(filepath.Clean(path))
	for _, prefix := range prefixes {
		base := filepath.ToSlash(filepath.Clean(prefix))
		if !strings.HasPrefix(p, base+"/") {
			continue
		}
		rest := p[len(base)+1:]
		// 截图归档（<主播>/<日期>/Screenshots/*.png）不是原片，照常上传 ——
		// 只传高光跳的是原片，不能把截屏功能一起跳没了。
		if strings.Contains(rest, recorder.ScreenshotDirName+"/") {
			return false
		}
		// 高光产物（<主播>/<日期>/高光/xxx）照常上传，其余（原片）一律跳过。
		// 只在主播目录之后的相对路径里找「高光/」—— 产物多了一层日期目录，
		// 所以不能再用 base+"/高光/" 这样的固定前缀判定。
		return !strings.Contains(rest, hlDir+"/")
	}
	return false
}

// —— 高光队列可视化状态（GET /api/v1/highlight/live 的数据源）——
// analyzeClip 在 N 个 worker 协程并行执行，快照由 HTTP 协程并发读，全部经 hlCurMu 串行化。

type hlCurInfo struct {
	stage   string // probe=解码采样+双因子打分 / gate=姿态语义门 / cut=裁切
	started time.Time
}

var hlCurMu sync.Mutex
var hlCurState = map[string]hlCurInfo{} // src → 阶段信息

var hlLastPassMu sync.Mutex
var hlLastPass time.Time

// hlCurrentBegin 标记一段源片开始分析（默认进入 probe 阶段）。
func hlCurrentBegin(src string) {
	hlCurMu.Lock()
	defer hlCurMu.Unlock()
	hlCurState[src] = hlCurInfo{stage: "probe", started: time.Now()}
}

// hlCurrentStage 推进某片的阶段（仅对仍在分析的该片生效）。
func hlCurrentStage(src, stage string) {
	hlCurMu.Lock()
	defer hlCurMu.Unlock()
	if e, ok := hlCurState[src]; ok {
		e.stage = stage
		hlCurState[src] = e
	}
}

// hlCurrentEnd 清除某片的标记（分析结束）。
func hlCurrentEnd(src string) {
	hlCurMu.Lock()
	defer hlCurMu.Unlock()
	delete(hlCurState, src)
}

// analyzeClip 分析单个切片并裁出高光。
// 失败与「未检出」都会记入状态，避免每轮重复重试同一个坏文件。
func analyzeClip(src, outDir string, opts highlight.Options) {
	start := time.Now()
	base := filepath.Base(src)

	// 队列可视化：标记当前片与阶段；退出时先清标记再处置源文件。
	hlCurrentBegin(src)
	highlightMaybeRevive(src)
	defer func() {
		hlCurrentEnd(src)
		// 源文件处置：认领过的（pipeline 已摘出上传流程）必删；「只传高光」主播的
		// 原片在已有定论时删（从不进管线，没人替它删）；详见 highlightDisposeSource。
		highlightDisposeSource(src)
	}()

	ctx, cancel := context.WithTimeout(context.Background(), highlightTimeout)
	defer cancel()

	// 阶段预算：解一遍码是 probe 的活，不该占用后面门与裁切的时间份。
	probeCtx, cancelProbe := context.WithTimeout(ctx, highlightProbeTimeout)
	defer cancelProbe()

	ffmpegBin := "ffmpeg"
	if FFmpegPathHook != nil {
		ffmpegBin = FFmpegPathHook()
	}

	series, err := highlight.Probe(probeCtx, ffmpegBin, src, opts.Threads)
	if err != nil {
		highlightLogFailure("分析", base, src, err)
		return
	}

	// 可选第三因子：弹幕爆发密度（要求权重 > 0 且同名 .xml 至少 10 条弹幕，防稀疏噪音）
	if opts.DanmakuWeight > 0 && series.Len() > 0 {
		xmlPath := danmaku.CompanionXMLPath(src)
		if dSeries, dCount, derr := danmaku.ReadDensitySeries(xmlPath, series.Len()); derr == nil && dCount >= 10 {
			series.Danmaku = dSeries
			log.Printf("[HIGHLIGHT] 💬 %s 已融合旁路弹幕曲线（%d 条，权重 %.2f）", base, dCount, opts.DanmakuWeight)
		}
	}

	segs := highlight.SelectWithBlocks(highlight.Score(series, opts), series.Motion, nil, opts)
	var links *pose.ClipLinks
	if g := opts.PoseGate; g != nil && g.Enabled && g.HeadFilterEnable && pose.SecondaryEnabled() {
		links = &pose.ClipLinks{Duration: series.Len(), MaxDuration: opts.MaxDuration, MaxPerClip: opts.MaxPerClip, LoadScan: posecache.ReadScan}
		links.Prev, links.PrevDuration, links.Next = highlightNeighbors(ctx, ffmpegBin, src, series.Len())
	}
	if len(segs) == 0 && links == nil {
		log.Printf("[HIGHLIGHT] ⚪ %s 未检出高光段（整段都很平）", base)
		highlightStateSet(src, highlightEntry{})
		return
	}

	// 姿态语义门（§19）：砍「近景聊天/连麦/无人特效」类误检段。
	// 纯 Go 构建或未启用时 FilterSegments 原样放行；异常时放行全部段（不误杀）。
	if opts.PoseGate != nil && opts.PoseGate.Enabled {
		hlCurrentStage(src, "gate")
		spans := make([][2]int, len(segs))
		for i, sg := range segs {
			spans[i] = [2]int{sg.Start, sg.End}
		}
		// 门单独一份预算：抽帧 + 逐帧推理是本链路最慢的一段，
		// 让它把总超时吃光就会饿死后面的裁切（见 highlightProbeTimeout 注释）。
		gateCtx, cancelGate := context.WithTimeout(ctx, highlightGateTimeout)
		gateOpts := poseGateOptions(opts)
		gateOpts.Links = links
		kept, dropped, gerr := pose.FilterSegments(gateCtx, ffmpegBin, src, spans, gateOpts,
			opts.PoseGate.DllPath, opts.PoseGate.ModelPath)
		cancelGate()
		if gerr != nil {
			if len(segs) == 0 {
				highlightLogFailure("全片姿态扫描", base, src, gerr)
				return
			}
			log.Printf("[HIGHLIGHT] ⚠️ %s 姿态门异常（放行全部段）: %v", base, gerr)
		} else {
			log.Printf("[HIGHLIGHT] 🧍 %s 姿态门: %d 段 → %d 段（砍 %d）", base, len(segs), len(kept), dropped)
			segs = segs[:0]
			for _, sp := range kept {
				segs = append(segs, highlight.Segment{Start: sp[0], End: sp[1]})
			}
		}
		if len(segs) == 0 {
			log.Printf("[HIGHLIGHT] ⚪ %s 姿态门后无残留段（判定为非舞蹈内容）", base)
			highlightStateSet(src, highlightEntry{})
			return
		}
	}

	if err := os.MkdirAll(outDir, 0o755); err != nil {
		log.Printf("[HIGHLIGHT] ⚠️ 创建高光目录失败 %s: %v", outDir, err)
		// 必须读旧值累加 Attempts：直接写全新 entry 会把重试计数清零，
		// 磁盘长期不可写时该片每轮都「第一次失败」，重试上限彻底失效。
		highlightRecordFailureSeg(src, len(segs), err)
		return
	}
	out := highlightOutputPath(outDir, src)
	hlCurrentStage(src, "cut")
	cutCtx, cancelCut := context.WithTimeout(ctx, highlightCutTimeout)
	defer cancelCut()
	if err := highlight.Cut(cutCtx, ffmpegBin, src, out, segs); err != nil {
		highlightLogFailure("裁切", base, src, err)
		return
	}

	var size int64
	if info, serr := os.Stat(out); serr == nil {
		size = info.Size()
	}
	total := 0
	for _, s := range segs {
		total += s.Duration()
	}
	log.Printf("[HIGHLIGHT] ✨ %s → %s | %d 段 / 共 %s | 耗时 %s",
		base, filepath.Base(out), len(segs), highlightFormatDur(total), time.Since(start).Truncate(time.Second))
	highlightStateSet(src, highlightEntry{
		Segments: len(segs),
		Output:   filepath.Base(out),
		Size:     size,
	})
	// 高光产物直接进上传队列，不等下一轮目录扫描（Cut 已收尾，文件是完整的；
	// 系统暂停时 worker 会丢弃任务，文件留在盘上由扫描兜底重新发现）。
	if TaskQueue.Enqueue(out) {
		atomic.AddInt64(&QueueCount, 1)
		log.Printf("[HIGHLIGHT] 📤 %s 已入上传队列", filepath.Base(out))
	}
}

// highlightStateKey 把切片路径归一为「同一份内容」的状态键：去掉 .ts/.mp4 扩展名。
//
// 录制落盘是 .ts，上传流程 TS→MP4 后就地换成同目录同名的 .mp4（内容等价）。
// 按完整路径记状态会让同一份录像分析两遍 —— 线上实测状态文件 5,861 条里有
// 839 组是这样成双的，等于把本就不足的分析产能再砍一半。
func highlightStateKey(path string) string {
	p := filepath.ToSlash(filepath.Clean(path))
	switch ext := strings.ToLower(filepath.Ext(p)); ext {
	case ".ts", ".mp4":
		return strings.TrimSuffix(p, filepath.Ext(p))
	}
	return p
}

// highlightEntryStronger 判断 a 是否比 b 更值得留档：已产出 > 已定论 > 分析时间更新。
// 只用于状态文件的历史折叠 —— 旧数据里同一份录像常有 .ts 与 .mp4 两条记录，
// 归一键后必须合成一条，且不能被「半途失败」盖掉「已经产出」。
func highlightEntryStronger(a, b highlightEntry) bool {
	if (a.Output != "") != (b.Output != "") {
		return a.Output != ""
	}
	if highlightConcluded(a) != highlightConcluded(b) {
		return highlightConcluded(a)
	}
	return a.AnalyzedAt > b.AnalyzedAt
}

// highlightStateGet 查询某切片是否已分析过（含失败与未检出，避免反复重试）。
func highlightStateGet(path string) (highlightEntry, bool) {
	highlightStateLoad()
	highlightMu.Lock()
	defer highlightMu.Unlock()
	e, ok := highlightState[highlightStateKey(path)]
	return e, ok
}

// highlightStateSet 记录分析结果并落盘。
//
// 并发约束：多个分析 worker 会同时写。序列化必须「取全量快照 → 写盘」整体串行，
// 否则后写盘的旧快照会把先写入的新条目覆盖掉（表现为切片被反复重新分析、
// Attempts/Rounds 丢失）。临时文件由 fsutil.AtomicWrite 生成唯一名，
// 避免固定 .tmp 名被并发 truncate 成半截 JSON。
func highlightStateSet(path string, e highlightEntry) {
	highlightStateLoad()
	e.AnalyzedAt = time.Now().Format("2006-01-02 15:04:05")

	highlightStateSaveMu.Lock()
	defer highlightStateSaveMu.Unlock()

	highlightMu.Lock()
	highlightState[highlightStateKey(path)] = e
	data, err := json.MarshalIndent(highlightState, "", "  ")
	pos := highlightStatePos
	highlightMu.Unlock()

	if err != nil || pos == "" {
		return
	}
	if werr := fsutil.AtomicWrite(pos, data, 0o644); werr != nil {
		log.Printf("[HIGHLIGHT] ⚠️ 写入高光状态失败: %v", werr)
	}
}

// highlightStateLoad 首次使用时从磁盘载入状态。
func highlightStateLoad() {
	highlightMu.Lock()
	if highlightLoaded {
		highlightMu.Unlock()
		return
	}
	highlightLoaded = true
	if highlightStatePos == "" {
		highlightStatePos = filepath.Join(AppCfg().DataDirPath(), highlightStatusName)
	}
	pos := highlightStatePos
	highlightMu.Unlock()

	data, err := os.ReadFile(pos)
	if err != nil {
		return
	}
	loaded := map[string]highlightEntry{}
	if json.Unmarshal(data, &loaded) != nil {
		return
	}
	// 旧文件里同一份录像可能同时留有 .ts 与 .mp4 两条：先按归一键折叠成一条，
	// 保留更值钱的那份（已产出 > 已定论 > 更新时间）。
	collapsed := make(map[string]highlightEntry, len(loaded))
	for rawPath, e := range loaded {
		key := highlightStateKey(rawPath)
		if prev, ok := collapsed[key]; ok && !highlightEntryStronger(e, prev) {
			continue
		}
		collapsed[key] = e
	}
	highlightMu.Lock()
	for key, v := range collapsed {
		// 内存里已有的条目更新（载入期间并发 worker 刚写入的结果），
		// 绝不能用磁盘旧值覆盖，否则那次分析结论会丢失、切片被重跑。
		if _, exists := highlightState[key]; !exists {
			highlightState[key] = v
		}
	}
	highlightMu.Unlock()
}

// resetHighlightState 在数据目录变更时重置状态路径与内存缓存。
// 由 ApplyDataDir 调用，避免状态写到旧目录。
func resetHighlightState(dataDir string) {
	highlightMu.Lock()
	defer highlightMu.Unlock()
	highlightStatePos = filepath.Join(dataDir, highlightStatusName)
	highlightState = map[string]highlightEntry{}
	highlightLoaded = false
}

// highlightFormatDur 把秒数格式化为人类可读时长。
func highlightFormatDur(sec int) string {
	if sec < 60 {
		return fmt.Sprintf("%ds", sec)
	}
	return fmt.Sprintf("%dm%02ds", sec/60, sec%60)
}

// —— 高光队列快照（控制台「高光判定 · 实时队列」卡的数据源）——

// HighlightQueueItem 队头待分析切片。
type HighlightQueueItem struct {
	Clip     string `json:"clip"`     // 源片文件名
	Streamer string `json:"streamer"` // 主播名（路径倒数第三段）
	AgeMin   int    `json:"age_min"`  // 距写完多少分钟（已过 3 分钟稳定期）
	Claimed  bool   `json:"claimed"`  // 已被上传流程认领，下轮优先分析
}

// HighlightCurrent 正在分析的切片与所处阶段。
type HighlightCurrent struct {
	Clip       string `json:"clip,omitempty"`
	Streamer   string `json:"streamer,omitempty"`
	Stage      string `json:"stage,omitempty"` // probe | gate | cut
	ElapsedSec int    `json:"elapsed_sec,omitempty"`
}

// HighlightDoneItem 最近一个有定论的切片（产出 / 未检出 / 失败）。
type HighlightDoneItem struct {
	Clip       string  `json:"clip"`
	Streamer   string  `json:"streamer"`
	Segments   int     `json:"segments"`
	Output     string  `json:"output,omitempty"` // 高光产物文件名；空 = 未产出
	SizeMB     float64 `json:"size_mb,omitempty"`
	Err        string  `json:"err,omitempty"`
	AnalyzedAt string  `json:"analyzed_at"`
}

// HighlightToday 当日判定统计（口径：highlight_status.json 里 AnalyzedAt 是今天的条目）。
type HighlightToday struct {
	Analyzed   int `json:"analyzed"`   // 已分析片数（含未检出与失败）
	Highlights int `json:"highlights"` // 产出高光的片数
	Segments   int `json:"segments"`   // 产出的高光段总数
	Failed     int `json:"failed"`     // 当前状态为失败的片数
}

// HighlightQueueSnapshot 一次快照的全部字段。
type HighlightQueueSnapshot struct {
	Enabled         bool                 `json:"enabled"`      // 高光是否生效（全局开，或任一单主播强制开）
	Running         bool                 `json:"running"`      // 系统运行中（暂停时不分析）
	GateEnabled     bool                 `json:"gate_enabled"` // 姿态语义门是否启用
	Pending         int                  `json:"pending"`      // 待分析积压（含认领优先片）
	QueueHead       []HighlightQueueItem `json:"queue_head"`   // 队头预览（认领片在最前）
	Current         HighlightCurrent     `json:"current"`      // 正在分析（最早开始的一片）
	Currents        []HighlightCurrent   `json:"currents"`     // 全部正在分析的片（并行时 >1 条）
	Today           HighlightToday       `json:"today"`        // 今日统计
	RecentDone      []HighlightDoneItem  `json:"recent_done"`  // 最近判定（新→旧）
	Workers         int                  `json:"workers"`      // 并行路数
	LastPass        string               `json:"last_pass"`    // 上轮扫描时刻（HH:MM，跨天带日期）
	ScanIntervalMin int                  `json:"scan_interval_min"`
}

// highlightSnapTTL 快照缓存时长：队头要 walk 全部目标目录，
// 前端 4s 级轮询不能每次都打目录 IO；10s 陈旧度对展示无感。
const highlightSnapTTL = 10 * time.Second

var hlSnapMu sync.Mutex
var hlSnapCache struct {
	at   time.Time
	snap HighlightQueueSnapshot
}

// HighlightQueueSnapshot 返回当前高光分析队列快照（带 10s 缓存）。
func HighlightLiveStatus() HighlightQueueSnapshot {
	hlSnapMu.Lock()
	defer hlSnapMu.Unlock()
	if !hlSnapCache.at.IsZero() && time.Since(hlSnapCache.at) < highlightSnapTTL {
		return hlSnapCache.snap
	}
	snap := highlightQueueSnapshotCompute()
	hlSnapCache.at = time.Now()
	hlSnapCache.snap = snap
	return snap
}

// highlightQueueSnapshotCompute 真正算一份快照。
// 待分析队列与 highlightPass 的消费口径完全一致：认领片优先，其余按
// findStableClips（mtime 正序，先录先分析）——页面看到的顺序就是处理顺序。
func highlightQueueSnapshotCompute() HighlightQueueSnapshot {
	cfg := AppCfg()
	// 「是否开启」按实际生效面算：单主播三态（高光:1）优先于全局开关，线上就是
	// 「全局关 + 单主播 高光:1」—— 只看全局开关会把正在跑的分析显示成「高光未开启」，
	// 连待分析积压都不计算。这里只读缓存、不触发重建：全局关且没有强制开的主播时
	// 缓存恒为空，重建必然落空，每份快照（10s）都去 walk 一遍主播目录。
	highlightTargetDirsMu.RLock()
	hasTarget := len(highlightTargetDirs) > 0
	highlightTargetDirsMu.RUnlock()
	snap := HighlightQueueSnapshot{
		Enabled:         cfg.Builtin.HighlightEnable || hasTarget,
		Running:         IsRunning(),
		GateEnabled:     cfg.Builtin.HighlightPoseGate != nil && cfg.Builtin.HighlightPoseGate.Enable,
		ScanIntervalMin: int(highlightScanInterval / time.Minute),
		Workers:         highlightWorkerLimit(cfg.Builtin),
		QueueHead:       []HighlightQueueItem{},
		Currents:        []HighlightCurrent{},
		RecentDone:      []HighlightDoneItem{},
	}
	if snap.Enabled {
		snap.Pending, snap.QueueHead = highlightPendingList(highlightTargetDirsSnapshot(), 6)
	}
	snap.Currents = highlightCurrentsSnapshot()
	snap.Current = highlightCurrentSnapshot()
	state := highlightStateCopy()
	snap.Today = highlightTodayStats(state, time.Now())
	snap.RecentDone = highlightRecentDone(state, 6)

	hlLastPassMu.Lock()
	last := hlLastPass
	hlLastPassMu.Unlock()
	if !last.IsZero() {
		if last.Format("2006-01-02") == time.Now().Format("2006-01-02") {
			snap.LastPass = last.Format("15:04")
		} else {
			snap.LastPass = last.Format("01-02 15:04")
		}
	}
	return snap
}

// highlightCurrentSnapshot 取最早开始分析的那片（兼容单槽字段，无则零值结构）。
func highlightCurrentSnapshot() HighlightCurrent {
	items := highlightCurrentsSnapshot()
	if len(items) == 0 {
		return HighlightCurrent{}
	}
	return items[0]
}

// highlightCurrentsSnapshot 列出全部正在分析的片（started 升序，多路并行时 >1 条）。
func highlightCurrentsSnapshot() []HighlightCurrent {
	hlCurMu.Lock()
	items := make([]hlCurInfo, 0, len(hlCurState))
	srcs := make([]string, 0, len(hlCurState))
	for src, e := range hlCurState {
		srcs = append(srcs, src)
		items = append(items, e)
	}
	hlCurMu.Unlock()

	out := make([]HighlightCurrent, 0, len(srcs))
	now := time.Now()
	for i, src := range srcs {
		elapsed := 0
		if !items[i].started.IsZero() {
			elapsed = int(now.Sub(items[i].started).Seconds())
		}
		out = append(out, HighlightCurrent{
			Clip:       filepath.Base(src),
			Streamer:   highlightStreamerOf(src),
			Stage:      items[i].stage,
			ElapsedSec: elapsed,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ElapsedSec > out[j].ElapsedSec })
	return out
}

// highlightTargetDirsSnapshot 取「开了高光的主播录像目录」缓存；服务刚起还没建缓存时补建一次
// （highlightRefreshTargets 自带加锁，开销大但仅此一次，之后走缓存）。
func highlightTargetDirsSnapshot() []string {
	highlightTargetDirsMu.RLock()
	dirs := highlightTargetDirs
	highlightTargetDirsMu.RUnlock()
	if len(dirs) > 0 {
		return dirs
	}
	highlightRefreshTargets()
	highlightTargetDirsMu.RLock()
	dirs = highlightTargetDirs
	highlightTargetDirsMu.RUnlock()
	return dirs
}

// highlightPendingList 按消费口径列出待分析队列：认领片（上传完等分析）排最前，
// 其余为各目标目录里「已写完且还有分析价值」的切片（mtime 正序）。
// 返回积压总数与前 headCap 个队头预览。抽成不依赖目录缓存的函数便于单测。
func highlightPendingList(dirs []string, headCap int) (int, []HighlightQueueItem) {
	head := make([]HighlightQueueItem, 0, headCap)
	addHead := func(item HighlightQueueItem) {
		if len(head) < headCap {
			head = append(head, item)
		}
	}
	// 认领片：上传流程已处理完、专门留给高光分析，调度轮次里它们先入队。
	claimedSet := map[string]bool{}
	type claimedItem struct {
		path string
		at   time.Time
	}
	var claimed []claimedItem
	highlightClaimed.Range(func(k, v interface{}) bool {
		path, ok := k.(string)
		if !ok {
			return true
		}
		if _, err := os.Stat(path); err != nil {
			return true // 已不在盘上，循环自己会清
		}
		if !highlightCanRetry(path) {
			return true
		}
		ts, _ := v.(time.Time)
		claimed = append(claimed, claimedItem{path, ts})
		return true
	})
	sort.Slice(claimed, func(i, j int) bool { return claimed[i].at.Before(claimed[j].at) })
	pending := len(claimed)
	for _, c := range claimed {
		claimedSet[c.path] = true
		addHead(newHighlightQueueItem(c.path, true))
	}
	// 常规队列：与 highlightPass 相同的口径（稳定 + 可重试），mtime 正序。
	for _, dir := range dirs {
		for _, src := range findStableClips(dir) {
			if claimedSet[src] {
				continue
			}
			if !highlightCanRetry(src) {
				continue
			}
			pending++
			addHead(newHighlightQueueItem(src, false))
		}
	}
	return pending, head
}

// newHighlightQueueItem 由源片路径构造队头条目（age 取 mtime，仅队头几片会 stat）。
func newHighlightQueueItem(src string, claimed bool) HighlightQueueItem {
	age := 0
	if info, err := os.Stat(src); err == nil {
		age = int(time.Since(info.ModTime()).Minutes())
	}
	return HighlightQueueItem{
		Clip:     filepath.Base(src),
		Streamer: highlightStreamerOf(src),
		AgeMin:   age,
		Claimed:  claimed,
	}
}

// highlightStateCopy 复制一份分析状态（今日统计与最近判定在锁外算，避免占着锁遍历）。
func highlightStateCopy() map[string]highlightEntry {
	highlightStateLoad()
	highlightMu.Lock()
	defer highlightMu.Unlock()
	out := make(map[string]highlightEntry, len(highlightState))
	for k, v := range highlightState {
		out[k] = v
	}
	return out
}

// highlightTodayStats 统计今天的判定结论（纯函数，便于单测）。
func highlightTodayStats(state map[string]highlightEntry, now time.Time) HighlightToday {
	today := now.Format("2006-01-02")
	var st HighlightToday
	for _, e := range state {
		if !strings.HasPrefix(e.AnalyzedAt, today) {
			continue
		}
		st.Analyzed++
		if e.Err != "" && e.Output == "" {
			st.Failed++
		}
		if e.Output != "" {
			st.Highlights++
			st.Segments += e.Segments
		}
	}
	return st
}

// highlightRecentDone 取最近 n 个有定论的切片，按分析时间倒序（纯函数，便于单测）。
// AnalyzedAt 是固定格式 "2006-01-02 15:04:05"，字符串比较即时间比较。
func highlightRecentDone(state map[string]highlightEntry, n int) []HighlightDoneItem {
	type kv struct {
		path string
		e    highlightEntry
	}
	items := make([]kv, 0, len(state))
	for p, e := range state {
		if e.AnalyzedAt == "" {
			continue
		}
		items = append(items, kv{p, e})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].e.AnalyzedAt > items[j].e.AnalyzedAt })
	if len(items) > n {
		items = items[:n]
	}
	out := make([]HighlightDoneItem, 0, len(items))
	for _, it := range items {
		out = append(out, HighlightDoneItem{
			Clip:       filepath.Base(it.path),
			Streamer:   highlightStreamerOf(it.path),
			Segments:   it.e.Segments,
			Output:     it.e.Output,
			SizeMB:     float64(it.e.Size) / 1048576,
			Err:        it.e.Err,
			AnalyzedAt: it.e.AnalyzedAt,
		})
	}
	return out
}

// highlightStreamerOf 从源片绝对路径（…/<主播>/<日期>/<片>）取主播名。
// 目录形状见 findStableClips：主播目录下直接是日期目录。
func highlightStreamerOf(src string) string {
	streamer := filepath.Base(filepath.Dir(filepath.Dir(src)))
	if streamer == "" || streamer == "." || streamer == "/" || streamer == string(filepath.Separator) {
		return ""
	}
	return streamer
}

// —— 源片缩略图（高光判定卡的传送带小车 / 最近判定条用）——

// highlightThumbDirName 缩略图缓存目录名（位于 dataDir 下）。
const highlightThumbDirName = "hlq_thumbs"

// highlightThumbMu 缩略图抽取串行化：ffmpeg 抽帧是秒级开销，
// 并发请求同一片时第二方命中前方的缓存即可，不值得为它建 per-clip 锁。
var highlightThumbMu sync.Mutex

// HighlightThumb 返回源片缩略图（jpg 路径）：在开启高光的主播目录下查找同名源片，
// 抽取距开头 60s 处的一帧（失败回退第 1 秒）。命中磁盘缓存直接返回——
// 缓存命中在源片存在性检查之前，源片已删的片仍能出图（缓存即历史快照）。
func HighlightThumb(clip string) (string, error) {
	if clip == "" {
		return "", os.ErrNotExist
	}
	highlightThumbMu.Lock()
	defer highlightThumbMu.Unlock()

	dir := filepath.Join(AppCfg().DataDirPath(), highlightThumbDirName)
	thumbOf := func(src string) string {
		return filepath.Join(dir, fmt.Sprintf("%x.jpg", sha1.Sum([]byte(src))))
	}
	// 查源片：固定两层（<主播目录>/<日期目录>/<片名>），与 findStableClips 的目录形状一致。
	src, cached := highlightFindSource(clip, highlightTargetDirsSnapshot(), thumbOf)
	if cached != "" {
		return cached, nil // 缓存命中
	}
	if src == "" {
		return "", os.ErrNotExist
	}
	pos := thumbOf(src)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}

	ff := "ffmpeg"
	if FFmpegPathHook != nil {
		ff = FFmpegPathHook()
	}
	// 先取 60s 处（躲开开头可能的加载黑屏/转场）；片长不足 60s 时回退第 1 秒。
	tmp := pos + ".part"
	err := highlightExtractFrame(ff, src, 60, tmp)
	if err != nil {
		os.Remove(tmp)
		tmp = pos + ".part"
		err = highlightExtractFrame(ff, src, 1, tmp)
	}
	if err != nil {
		os.Remove(tmp)
		return "", err
	}
	if rerr := os.Rename(tmp, pos); rerr != nil {
		os.Remove(tmp)
		return "", rerr
	}
	return pos, nil
}

// highlightFindSource 在各高光目标目录（<主播>/<日期>/）下按文件名定位源片，
// 返回源片路径与它已缓存的缩略图路径（都没有则均为空串）；thumbOf 由源片路径给出缩略图缓存路径。
//
// 缓存先于源片存在性：认领片分析完就删，等它出现在「最近判定」里时源片已经不在了，
// 只有先查缓存，分析期间（传送带小车）抽过的图才还能出。
//
// clip 可以不带扩展名：「最近判定」的片名取自状态键，而状态键已归一为去扩展名的切片标识
// （highlightStateKey），此时补试 .ts / .mp4 —— 录制落盘与 TS→MP4 封装只可能是这两种后缀。
// 目录与缓存路径都可注入，便于单测。
func highlightFindSource(clip string, dirs []string, thumbOf func(string) string) (src, thumb string) {
	isFile := func(p string) bool {
		info, err := os.Stat(p)
		return err == nil && !info.IsDir()
	}
	names := []string{clip}
	if filepath.Ext(clip) == "" {
		names = append(names, clip+".ts", clip+".mp4")
	}
	for _, dir := range dirs {
		days, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, day := range days {
			if !day.IsDir() {
				continue
			}
			for _, name := range names {
				p := filepath.Join(dir, day.Name(), name)
				if t := thumbOf(p); isFile(t) {
					return p, t
				}
				if isFile(p) {
					return p, ""
				}
			}
		}
	}
	return "", ""
}

// highlightExtractTimeout 单次抽帧的时间上限。
//
// 抽帧跑在 HighlightThumb 的全局锁里：ffmpeg 一旦卡住（坏片、磁盘 IO 挂死），
// 锁就永不释放，之后所有缩略图请求连同它们的协程一起永久挂起。
// 单帧抽取正常只要一两秒，60 秒足够重负载下 seek 大文件。
const highlightExtractTimeout = 60 * time.Second

// highlightExtractFrame 用 ffmpeg 抽 video 在 sec 秒处的一帧存成 jpg（outPath）。
//
// 原先住在投稿模块里（高光队列卡与封面预览共用一个抽帧口子）；投稿功能移除后
// 只剩源片缩略图用它，故随调用方搬来这里。失败时带上 stderr 尾部 ——
// ffmpeg 的报错压在末尾，不透传就只剩一个 exit status 1，无法诊断。
func highlightExtractFrame(ffmpegBin, video string, sec int, outPath string) error {
	ctx, cancel := context.WithTimeout(context.Background(), highlightExtractTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, ffmpegBin,
		"-hide_banner", "-nostdin", "-y",
		"-ss", strconv.Itoa(sec),
		"-i", video,
		"-frames:v", "1", "-q:v", "3",
		"-f", "image2", outPath,
	)
	procutil.HideWindow(cmd)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return fmt.Errorf("抽帧超时（上限 %s）: %w", highlightExtractTimeout, ctx.Err())
		}
		tail := strings.TrimSpace(stderr.String())
		if r := []rune(tail); len(r) > 200 {
			tail = string(r[len(r)-200:])
		}
		return fmt.Errorf("%v | %s", err, tail)
	}
	if info, serr := os.Stat(outPath); serr != nil || info.Size() == 0 {
		return fmt.Errorf("抽帧输出为空（时间点可能超出视频长度）")
	}
	return nil
}
