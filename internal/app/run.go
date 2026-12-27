package app

import (
	"context"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"upload/internal/config"
	"upload/internal/logx"
	"upload/internal/naming"
	"upload/internal/ratelimit"
	"upload/internal/recorder"
	"upload/internal/remote"
	"upload/internal/storage"
	"upload/internal/uploader"
)

// CLI 启动参数。
type CLI struct {
	Dirs               string
	Server             string
	RemoteBasePath     string
	Workers            int
	Rate               int
	DayRate            int
	NightRate          int
	ScanInterval       int
	ReportMinutes      int
	WebPort            int
	LiveConfigPath     string
	RecorderContainer  string
	RecorderConfigPath string
}

// Options Run 的注入项。
type Options struct {
	CLI      CLI
	StartWeb func(port int)
	InitBots func()
	// BuiltinActiveNames 返回内置引擎正在录制的主播名（清洗后）
	BuiltinActiveNames func() []string
	// FFmpegPath 返回 ffmpeg 路径
	FFmpegPath func() string
}

// SaveConfigToFile 保存配置并打日志。
func SaveConfigToFile() {
	if err := CfgStore.Save(); err != nil {
		log.Printf("[CONFIG][ERR] 无法保存配置文件 config.json: %v", err)
	}
}

// AddLog 投递业务日志。
func AddLog(level, message, errorMsg string) {
	if !AppCfg().EnableLogs {
		return
	}
	AppLogs.Add(level, message, errorMsg)
}

// Login 远端 OpenList 登录。
func Login() error {
	cfg := AppCfg()
	if RemoteCli == nil {
		RemoteCli = remote.NewOpenListClient(cfg.RemoteServer, cfg.RemoteUser, cfg.RemotePass, HTTPCli)
	} else {
		RemoteCli.SetCredentials(cfg.RemoteServer, cfg.RemoteUser, cfg.RemotePass)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return RemoteCli.Login(ctx)
}

// CurrentRate 当前限速：手动 Rate>0 时覆盖日夜表。
func CurrentRate() int {
	cfg := AppCfg()
	if cfg.Rate > 0 {
		return cfg.Rate
	}
	return ratelimit.Select(cfg.DayRate, cfg.NightRate, time.Now())
}

// BroadcastWS 广播到控制台。
func BroadcastWS(msgType string, payload interface{}) {
	if WSHub != nil {
		WSHub.PublishTyped(msgType, payload)
	}
}

// EffectiveSafeBaseDir 动态返回当前配置生效的 OpenList 远端安全上传前缀（热生效）。
func EffectiveSafeBaseDir() string {
	return AppCfg().SafeBaseDir()
}

// VerifyRemoteBasePath 校验当前配置的 OpenList 远端挂载根目录是否存在；
// 若未挂载，输出明确告警与排查指引（非阻塞，不中断主流程）。
func VerifyRemoteBasePath(ctx context.Context) {
	cfg := AppCfg()
	if !cfg.EnableUpload || RemoteCli == nil {
		return
	}
	base := cfg.RemoteBaseDir()
	checkCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	exists, mountOK, detail, err := RemoteCli.VerifyBasePath(checkCtx, base)
	if err != nil {
		log.Printf("[CONFIG][WARN] ⚠️ 预检 OpenList 远端根目录 %q 失败（暂不拦截上传）: %v", base, err)
		return
	}
	if exists || mountOK {
		log.Printf("[CONFIG] ✅ OpenList 远端上传根目录校验通过: %s（上传前缀: %s）", detail, cfg.SafeBaseDir())
		return
	}
	msg := fmt.Sprintf("%s。请在「系统设置 → 远端上传根目录」或 config.json 的 remoteBasePath 中填写 OpenList 实际的存储挂载路径（如 /百度网盘、/115网盘）。", detail)
	log.Printf("[CONFIG][WARN] ❌ %s", msg)
	SendAlert("warning", "OpenList 远端根目录不存在", msg)
}

// ensurePipeline 为每个任务绑定一次上传目标，避免多个 worker 首次调用时并发写入单例。
func ensurePipeline() *uploader.Pipeline {
	if Pipeline != nil {
		return Pipeline
	}
	ff := "ffmpeg"
	if FFmpegPathHook != nil {
		ff = FFmpegPathHook()
	}
	cfg := AppCfg()
	client := RemoteCli
	if client == nil {
		client = remote.NewOpenListClient(cfg.RemoteServer, cfg.RemoteUser, cfg.RemotePass, HTTPCli)
	}
	bound, server, account := client.Bound()
	return &uploader.Pipeline{
		Server: server, Account: account,
		SafeBaseDir: cfg.SafeBaseDir(),
		ConvertMP4:  func() bool { return cfg.ConvertMP4 },
		CanUpload: func() bool {
			now := AppCfg()
			return now.EnableUpload && now.RemoteServer == cfg.RemoteServer && now.RemoteUser == cfg.RemoteUser &&
				now.RemotePass == cfg.RemotePass && now.SafeBaseDir() == cfg.SafeBaseDir()
		},
		VerifyRemote: func(ctx context.Context, path, digest string, size int64) bool {
			if digest == "" {
				return false
			}
			checkCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
			defer cancel()
			res, err := bound.CheckPath(checkCtx, path)
			return err == nil && res.Exists && !res.IsDir && res.Size == size && res.SHA256 != "" && strings.EqualFold(res.SHA256, digest)
		},
		FFmpegPath: func() string { return ff },
		HashDB:     HashDB,
		History:    HistoryStore,
		Success:    SuccessStore,
		DirStatus:  DirStatusStore,
		MarkDirty:  MarkDirty,
		OnUpload: func(ctx context.Context, local, remotePath string, size int64) bool {
			return upload(ctx, bound, local, remotePath, size)
		},
		RecordSuccess: RecordSuccess,
		Broadcast:     BroadcastWS,
		// 删源前先问高光：开了高光的主播，其原片要留给高光分析，
		// 否则「上传成功即删」会让高光永远读不到文件（详见 highlightClaim）。
		BeforeRemove: highlightClaim,
	}
}

// HandleFile 处理单个本地文件。
func HandleFile(path string) {
	handleFile(uploadContext(), path)
}

func handleFile(ctx context.Context, path string) {
	// 入队和真正开始上传可能相隔很久，以出队时的开关为准。
	if ctx.Err() != nil || !IsRunning() || !AppCfg().EnableUpload {
		return
	}
	// 「只传高光」的主播：原片直接跳过，只放行其「高光」子目录下的产物。
	if shouldSkipUpload(path) {
		return
	}
	ensurePipeline().HandleFile(ctx, path, ScanRoots())
}

// RecordSuccess 记录上传成功。
func RecordSuccess(remotePath, name string, size int64) {
	SuccessStore.Add(storage.UploadRecord{
		Time:     time.Now(),
		Streamer: naming.DetectStreamer(remotePath),
		Name:     name,
		Remote:   remotePath,
		Size:     size,
	})
}

// shutdownGrace 优雅停机时等待录制收尾的上限。
// RecordStream 对 ffmpeg 的最长收尾等待是 10s（向 stdin 发 q，超时才强杀），
// 再加监控协程退出与在途探测的余量，取 15s。必须显著大于 10s。
const shutdownGrace = 15 * time.Second

// Run 启动完整应用生命周期（阻塞直到 SIGINT/SIGTERM）。
func Run(opts Options) {
	cli := opts.CLI

	log.SetFlags(log.LstdFlags | log.Lmicroseconds)
	log.SetOutput(&logx.Interceptor{Original: os.Stdout, Store: AppLogs})

	if opts.BuiltinActiveNames != nil {
		BuiltinActiveNamesHook = opts.BuiltinActiveNames
	}
	if opts.FFmpegPath != nil {
		FFmpegPathHook = opts.FFmpegPath
	}

	InitHubs()

	if err := CfgStore.LoadFromDisk(config.CLI{
		Dirs:               cli.Dirs,
		Server:             cli.Server,
		RemoteBasePath:     cli.RemoteBasePath,
		Workers:            cli.Workers,
		Rate:               cli.Rate,
		DayRate:            cli.DayRate,
		NightRate:          cli.NightRate,
		ScanInterval:       cli.ScanInterval,
		ReportMinutes:      cli.ReportMinutes,
		LiveConfigPath:     cli.LiveConfigPath,
		RecorderContainer:  cli.RecorderContainer,
		RecorderConfigPath: cli.RecorderConfigPath,
	}); err != nil {
		log.Fatalf("[CONFIG][ERR] 加载配置失败，保留原文件并停止启动: %v", err)
	}

	// 合并历史散落配置文件（builtin_config / builtin_cookies / bilibili_config）到 config.json
	if migrated, err := CfgStore.MigrateLegacy(); err != nil {
		log.Printf("[CONFIG][ERR] 合并历史配置文件失败: %v", err)
	} else if len(migrated) > 0 {
		log.Printf("[CONFIG] 🔄 已合并历史配置文件到 config.json: %v（原文件已备份为 .bak）", migrated)
	}

	if cli.Rate > 0 {
		CfgStore.Update(func(c *config.Config) { c.Rate = cli.Rate })
	}

	if len(AppCfg().Dirs) == 0 {
		log.Println("[CONFIG] ⚠️ 未配置扫描目录：可通过 -dirs 参数指定，或在 config.json / Web 控制台中配置 dirs 后再启动扫描")
	}

	// 存储溢出护栏告警出口：录制引擎落盘空间不足时下发控制台告警
	// （recorder 不可反向 import app，只能由 app 注入）
	recorder.AlertHook = SendAlert

	// 运行时数据统一落到 config.dataDir，并迁移启动目录里的历史数据文件
	ApplyDataDir()
	SuccessStore.Load()
	HashDB.Load()
	DirStatusStore.Load()

	DashUser = "admin"
	DashPass = "admin"
	if AppCfg().DashboardUser != "" {
		DashUser = AppCfg().DashboardUser
	}
	if AppCfg().DashboardPass != "" {
		DashPass = AppCfg().DashboardPass
	}
	if DashUser == "admin" && DashPass == "admin" {
		log.Println("[AUTH] 🚨 高危告警：控制台仍在使用默认弱口令 admin/admin，请立即在 config.json 中配置 dashboardUser 与 dashboardPass！")
	}

	SaveConfigToFile()
	AddLog("info", "系统初始化完成，启动中...", "")

	// 在 Web 和工作协程启动前发布客户端，后续只热更新内部凭据。
	cfg := AppCfg()
	RemoteCli = remote.NewOpenListClient(cfg.RemoteServer, cfg.RemoteUser, cfg.RemotePass, HTTPCli)

	if opts.StartWeb != nil {
		// 端口预检：StartWeb 跑在独立 goroutine 里，端口被占用时它会 log.Fatalf → os.Exit(1)。
		// 若那时录制已经拉起（下面的 RunOnce），ffmpeg 子进程会被丢成孤儿——它们会继续录
		// 同一路流、持续写盘且永远不会被上传。所以必须在拉起任何录制之前先把端口探一遍，
		// 冲突就直接退出（此时进程还没派生任何 ffmpeg，退出是干净的）。
		if err := probeListenPort(cli.WebPort); err != nil {
			log.Fatalf("[WEB] 端口 %d 不可用，拒绝启动（避免第二个实例拉起录制后退出、把 ffmpeg 丢成孤儿）: %v", cli.WebPort, err)
		}
		go opts.StartWeb(cli.WebPort)
	}
	// 应用上下文必须在启动任何依赖它的 goroutine 之前同步创建。
	// 原实现把赋值放在 manageWorkers 协程里，而 dirStatusPersistLoop /
	// successLogPersistLoop 在另一个协程读 AppCtx —— 调度顺序不定时读到 nil，
	// stop 通道永不关闭：持久化协程泄漏，停机时最近一批成功记录/目录状态丢失。
	AppCtx, AppCancel = context.WithCancel(context.Background())

	go queueStatusLoop()
	go reportLoop()
	go dirStatusPersistLoop()
	go successLogPersistLoop()
	go manageWorkers()
	go highlightLoop()
	if opts.InitBots != nil {
		opts.InitBots()
	}

	go func() {
		sigCh := make(chan os.Signal, 1)
		signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
		sig := <-sigCh
		log.Printf("[SYSTEM] 收到退出信号 %v，正在优雅停机…", sig)
		SetRunning(false)
		if AppCancel != nil {
			AppCancel()
		}
		// ⚠️ AppCancel 管不到内置录制：监控协程的 ctx 是 context.Background() 自建的，
		// AppCtx 只传给了上传池。必须显式停录制，否则 os.Exit 会把 ffmpeg 子进程
		// 丢成孤儿——它们会继续录制同一路流、持续写盘且永远不会被上传。
		// （历史 bug：这里原来只 Sleep(2s)，而录制收尾最长需要 10s。）
		if n := recorder.StopAllRecordings(); n > 0 {
			log.Printf("[SYSTEM] 已通知 %d 路录制收尾，等待中（最多 %s）…", n, shutdownGrace)
		}
		if recorder.WaitActiveTasks(shutdownGrace) {
			log.Printf("[SYSTEM] ✅ 录制已全部收尾，安全退出")
		} else {
			log.Printf("[SYSTEM] ⚠️ 仍有 %d 路录制未收尾，强制退出", recorder.ActiveTaskCount())
		}
		os.Exit(0)
	}()

	baseInterval := AppCfg().ScanInterval
	currentDynamicInterval := baseInterval
	atomic.StoreInt64(&DynInterval, int64(currentDynamicInterval))

	if IsRunning() {
		if err := Login(); err == nil {
			go VerifyRemoteBasePath(AppCtx)
		}
		activeCount := RunOnce("auto", currentDynamicInterval)
		currentDynamicInterval = adjustInterval(baseInterval, activeCount, currentDynamicInterval)
	}

	for {
		running := IsRunning()
		delay := 5 * time.Second
		if running {
			targetTime := time.Now().Add(time.Duration(currentDynamicInterval) * time.Minute)
			atomic.StoreInt64(&NextScanUnix, targetTime.UnixMilli())
			delay = time.Until(targetTime)
		} else {
			atomic.StoreInt64(&NextScanUnix, 0)
		}
		reason := "auto"
		select {
		case <-time.After(delay):
		case reason = <-TriggerScanCh:
		}
		// 暂停期间不发起登录。恢复信号和重扫合并时，也要立即执行一轮扫描。
		if !IsRunning() {
			continue
		}
		if !running {
			reason = "start"
		}
		_ = Login()
		baseInterval = AppCfg().ScanInterval
		activeCount := RunOnce(reason, currentDynamicInterval)
		currentDynamicInterval = adjustInterval(baseInterval, activeCount, currentDynamicInterval)
	}
}

// probeListenPort 试绑端口后立即释放，用于在拉起任何录制之前发现端口冲突。
// 与随后真正的 ListenAndServe 之间存在极小的 TOCTOU 窗口，但足以挡住
// "第二个实例抢同一端口"这类场景——那是孤儿 ffmpeg 的主要来源。
func probeListenPort(port int) error {
	ln, err := net.Listen("tcp", fmt.Sprintf(":%d", port))
	if err != nil {
		return err
	}
	return ln.Close()
}

func adjustInterval(base, activeCount, current int) int {
	if activeCount > 0 {
		newInterval := base / (activeCount + 1)
		if newInterval < 3 {
			newInterval = 3
		}
		if newInterval != current {
			log.Printf("[SCAN][DYNAMIC] 🔥 当前有 %d 个主播处于录制写入状态，按比例调整下次扫描为 %d 分钟后", activeCount, newInterval)
		}
		atomic.StoreInt64(&DynInterval, int64(newInterval))
		return newInterval
	}
	if current != base {
		log.Printf("[SCAN][DYNAMIC] 🟢 当前暂无录制任务，扫描间隔回归省电模式: %d 分钟", base)
	}
	atomic.StoreInt64(&DynInterval, int64(base))
	return base
}

func manageWorkers() {
	// AppCtx/AppCancel 由 Run 在启动 goroutine 前创建（见调用点注释）。
	UploadPool = uploader.NewWorkerPool(TaskQueue, func(ctx context.Context, path string) {
		atomic.AddInt64(&ActiveWorker, 1)
		defer atomic.AddInt64(&ActiveWorker, -1)
		// 运行开关和 Worker 池停机都能取消任务。缩容不会取消在途传输。
		taskCtx, cancel := context.WithCancel(uploadContext())
		defer cancel()
		detach := context.AfterFunc(ctx, cancel)
		defer detach()
		if ctx.Err() == nil {
			handleFile(taskCtx, path)
		}
	}, func() bool {
		return !waitForUpload(AppCtx) || !AppCfg().EnableUpload
	})
	UploadPool.Start(AppCtx, func() int { return AppCfg().Workers })

	go func() {
		t := time.NewTicker(time.Second)
		defer t.Stop()
		for {
			select {
			case <-AppCtx.Done():
				return
			case <-t.C:
				atomic.StoreInt64(&QueueCount, pendingUploads())
			}
		}
	}()
}

func queueStatusLoop() {
	start := time.Now()
	ticker := time.NewTicker(10 * time.Second)
	for range ticker.C {
		log.Printf("[QUEUE][STATUS] 运行时长:%s | 等待任务:%d | 活动Worker:%d | 并发设定:%d",
			time.Since(start).Truncate(time.Second),
			atomic.LoadInt64(&QueueCount),
			atomic.LoadInt64(&ActiveWorker),
			AppCfg().Workers,
		)
	}
}

func dirStatusPersistLoop() {
	stop := make(chan struct{})
	if AppCtx != nil {
		go func() { <-AppCtx.Done(); close(stop) }()
	}
	DirStatusStore.PersistLoop(5*time.Second, stop)
}

func successLogPersistLoop() {
	stop := make(chan struct{})
	if AppCtx != nil {
		go func() { <-AppCtx.Done(); close(stop) }()
	}
	SuccessStore.PersistLoop(15*time.Second, stop)
}

// PauseOnFailure 熔断挂起。
func PauseOnFailure(reason string) {
	wasRunning := IsRunning()
	SetRunning(false)

	if wasRunning {
		log.Printf("[SYSTEM][AUTO-PAUSE] 🚨 触发安全熔断机制: %s", reason)
		SendAlert("error", "🛑 触发系统熔断保护", reason+"\n为防止本地任务大量报错，上传引擎已自动挂起！请检查远端服务器状态后，手动点击【启动扫描】恢复运行。")
		SendWeChatNotify("异常通知", fmt.Sprintf("系统已触发自动保护熔断并挂起队列上传。异常原因：\n%s", reason))
	}
}

// ScanRoots 上传扫描与文件归属判定的根目录集合：config.dirs + 录制备选落盘目录。
// 存储溢出护栏切换后，备选目录里的录制文件必须能被扫描上传、被 DetectRoot 归属
// （否则 pipeline 会按 NO_ROOT_MATCH 直接跳过），并参与源片兜底清理。
// cfg.Dirs 各项保持原样返回（兼容既有 dir_status 键），备选目录以归一化形式追加。
func ScanRoots() []string {
	cfg := AppCfg()
	out := make([]string, 0, len(cfg.Dirs)+4)
	seen := make(map[string]bool, len(cfg.Dirs)+4)
	for _, d := range cfg.Dirs {
		key := filepath.Clean(strings.TrimSpace(d))
		if key == "" || key == "." || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, d)
	}
	for _, fb := range recorder.FallbackRoots() {
		if seen[fb] {
			continue
		}
		seen[fb] = true
		out = append(out, fb)
	}
	return out
}

// DetectRoot 根目录反推。
func DetectRoot(path string) string {
	return naming.DetectRoot(path, ScanRoots())
}

// ApplyDataDir 解析 dataDir、迁移历史数据文件，并把各持久化 store 重定向过去。
//
// 关键：只 Repath，绝不重建实例。internal/bots 在包 init 阶段就捕获了
// SuccessStore 的引用，若这里替换全局指针，bots 会拿到一个永不加载、
// 路径也错的僵尸 store（图表/趋势数据全空，且会往错误位置写文件）。
// 返回生效的数据目录。
func ApplyDataDir() string {
	dataDir := setupDataDir()
	SuccessStore.Repath(filepath.Join(dataDir, successLogName))
	DirStatusStore.Repath(filepath.Join(dataDir, dirStatusName))
	HashDB.Repath(filepath.Join(dataDir, hashName))
	resetHighlightState(dataDir)
	return dataDir
}

// setupDataDir 解析并创建运行时数据目录（config.dataDir），并把历史散落数据文件搬进去。
func setupDataDir() string {
	dir := AppCfg().DataDirPath()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		log.Printf("[CONFIG] ⚠️ 无法创建数据目录 %s: %v，回退到当前目录", dir, err)
		return "."
	}
	migrateLegacyDataFiles(dir)
	abs, err := filepath.Abs(dir)
	if err != nil {
		abs = dir
	}
	log.Printf("[CONFIG] 📁 运行时数据目录: %s", abs)
	return dir
}

// migrateLegacyDataFiles 把启动目录里的历史数据文件搬进 dataDir（仅当目标不存在且源存在）。
// 不迁移会导致换目录后 hash 库为空、已上传文件被全部重传。
func migrateLegacyDataFiles(dataDir string) {
	if filepath.Clean(dataDir) == "." {
		return
	}
	for _, name := range []string{hashName, successLogName, dirStatusName} {
		dst := filepath.Join(dataDir, name)
		if _, err := os.Stat(dst); err == nil {
			continue // 目标已存在，保留
		}
		if _, err := os.Stat(name); err != nil {
			continue // 源不存在
		}
		if err := moveFile(name, dst); err != nil {
			log.Printf("[CONFIG] ⚠️ 迁移数据文件 %s → %s 失败: %v", name, dst, err)
			continue
		}
		log.Printf("[CONFIG] 🔄 已迁移数据文件 %s → %s", name, dst)
	}
}

// moveFile 优先 rename，跨盘时回退为复制+删除。
func moveFile(src, dst string) error {
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Remove(src)
}
