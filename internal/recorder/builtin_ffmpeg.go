package recorder

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"upload/internal/procutil"
)

type builtinTailBuffer struct {
	buf []byte
	mu  sync.Mutex
}

// Write (builtinTailBuffer) 实现一个固定长度的循环尾部日志记录缓冲区，避免长期运行消耗过多机器内存
func (t *builtinTailBuffer) Write(p []byte) (n int, err error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, p...)
	if len(t.buf) > 4096 {
		copy(t.buf, t.buf[len(t.buf)-2048:])
		t.buf = t.buf[:2048]
	}
	return len(p), nil
}

// String 线程安全地返回缓冲区当前内容快照。
func (t *builtinTailBuffer) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return string(t.buf)
}

// extractBuiltinCoverFromLocalFile 旁路抽帧大法：只读取本地录像尾部少量字节流交由内存端 ffmpeg 解析。
// 此方案避免了全量读取大文件导致的 I/O 阻塞，极大降低系统 CPU 负担，并安全处理了动态水印的烧录。
// 返回值：bool 表示是否成功提取并生成封面图。
// ✨ 修改内容：增加 anchorName 参数，当未配置全局水印文本时，自动回退使用主播名称作为水印。
// watermarkOn 由调用方按「单主播水印覆盖 or 全局开关」计算，便于单任务热生效。
func extractBuiltinCoverFromLocalFile(dir, prefix, coverPath, anchorName string, watermarkOn bool) bool {
	// 复用 latestBuiltinSegment（内部走 os.Stat 而非 DirEntry.Info），
	// 规避 Windows 上对正在写入分片报 size=0 导致封面迟迟抽不出来的缓存坑。
	latestFile := latestBuiltinSegment(dir, prefix, 512*1024)
	if latestFile == "" {
		return false
	}

	// 性能优化核心：仅截取文件尾部少量字节流数据，防范大文件 I/O 卡死。
	// 12MB 足以覆盖高码率（10Mbps+ 原画流）约 1~2 个 GOP，确保尾部几乎必有干净 I 帧可抽
	buf, err := readTail(latestFile, 12*1024*1024)
	if err != nil || len(buf) == 0 {
		if err != nil {
			log.Printf("[BUILTIN] ⚠️ 读取录像尾部失败 %s: %v", latestFile, err)
		}
		return false
	}

	// 基础视频滤镜：精准抓取第一个关键帧 (I-frame)，避免花屏和解码黑屏
	vfFilter := "select='eq(pict_type,I)'"

	// 截图水印：复用 PrepareDrawtextFilter
	if watermarkOn {
		drawtext, textFile, werr := prepareBuiltinDrawtextFilter(anchorName, "shot", false)
		if werr != nil {
			log.Printf("[BUILTIN] ⚠️ 截图水印准备失败，跳过水印: %v", werr)
		} else {
			defer os.Remove(textFile)
			vfFilter += "," + drawtext
		}
	}

	// 构建 FFmpeg 执行指令，通过 pipe:0 读取内存流，直接输出 png 图片
	// +genpts/igndts：TS 尾部切片时间戳常不连续，避免 exit 69
	cmd := exec.Command(builtinFfmpegPath,
		"-y",
		"-fflags", "+genpts+igndts",
		"-i", "pipe:0",
		"-vf", vfFilter,
		"-frames:v", "1",
		"-c:v", "png",
		"-f", "image2",
		coverPath,
	)
	procutil.HideWindow(cmd)

	// 挂载错误日志捕获缓冲池
	var stderrBuf bytes.Buffer
	cmd.Stderr = &stderrBuf

	// 获取管道输入口
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return false
	}

	// 启动 FFmpeg 进程
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		log.Printf("[BUILTIN] ❌ FFmpeg 启动失败: %v", err)
		return false
	}

	// 高速将内存字节注入 FFmpeg 管道，写完立即关闭 stdin 触发 EOF 处理。
	// 必须异步写：管道缓冲只有几十 KB，ffmpeg 卡在读入时 Write 会阻塞，
	// 而本函数跑在截图协程里，阻塞即意味着任务永远收不了尾（wg.Wait 卡死）。
	go func() {
		_, _ = stdin.Write(buf)
		_ = stdin.Close()
	}()

	// 等待底层图像渲染和编码结束（超时强杀，避免坏流把进程挂死）
	err = waitWithKill(cmd, 30*time.Second)

	// TS 尾部可能没有 I 帧导致 select 0 帧退出；此时不能直接按 null 从 GOP 中段起解
	//（参考帧缺失会造成花屏/糊块，正是截图发糊的元凶之一）。
	// 先用 -skip_frame nokey 只解码关键帧重试（出图同样来自干净 I 帧），
	// 仍取不到关键帧时再去掉 skip_frame 抽首帧兜底
	if err != nil {
		// 诊断日志：抽帧失败绝不静默——把 ffmpeg stderr 尾部打出来，否则排障只能靠猜
		log.Printf("[BUILTIN] ⚠️ 抽帧首试失败 %s: %v | ffmpeg: %s",
			coverPath, err, tailStr(stderrBuf.String(), 240))
		vfRetry := "null"
		if watermarkOn {
			if drawtext, textFile, werr := prepareBuiltinDrawtextFilter(anchorName, "shot2", false); werr == nil {
				defer os.Remove(textFile)
				vfRetry = drawtext
			}
		}
		for _, extra := range [][]string{{"-skip_frame", "nokey"}, {}} {
			retryArgs := []string{"-y", "-fflags", "+genpts+igndts"}
			retryArgs = append(retryArgs, extra...)
			retryArgs = append(retryArgs,
				"-i", "pipe:0",
				"-vf", vfRetry,
				"-frames:v", "1",
				"-c:v", "png",
				"-f", "image2",
				coverPath,
			)
			retry := exec.Command(builtinFfmpegPath, retryArgs...)
			procutil.HideWindow(retry)
			var retryErr bytes.Buffer
			retry.Stderr = &retryErr
			stdin2, pipeErr := retry.StdinPipe()
			if pipeErr != nil {
				continue
			}
			if startErr := retry.Start(); startErr != nil {
				_ = stdin2.Close()
				continue
			}
			go func() {
				_, _ = stdin2.Write(buf)
				_ = stdin2.Close()
			}()
			if waitWithKill(retry, 15*time.Second) == nil {
				return true
			}
		}
	}

	// ✨ 核心追踪日志：只要开启了水印，就强行把 FFmpeg 的底层报错池抖出来！
	// 无论截帧成功与否，只要检测到 "No such filter" 或滤镜相关的错误，立即高亮暴露问题
	if watermarkOn {
		stderrStr := stderrBuf.String()
		if strings.Contains(stderrStr, "No such filter") {
			log.Printf("[BUILTIN-ERROR] 💀 致命错误：你的 FFmpeg 未编译 drawtext 滤镜 (缺少 libfreetype)！请重新安装完整版 FFmpeg！")
		} else if strings.Contains(stderrStr, "Parsed_drawtext") || strings.Contains(stderrStr, "Error") || err != nil {
			//log.Printf("[BUILTIN-DEBUG] ⚠️ FFmpeg 水印滤镜执行追踪：\n%s", stderrStr)
		}
	}

	if err != nil {
		log.Printf("[BUILTIN] ❌ FFmpeg 截图底层进程异常崩溃: %v\n", err)
		return false
	}

	return true
}

// waitWithKill 等待子进程退出；超时直接 Kill 并回收，避免 ffmpeg 卡在
// 坏流/半开管道上时 Wait 永不返回。Kill 后 Wait 仍会正常返回（进程被回收）。
func waitWithKill(cmd *exec.Cmd, timeout time.Duration) error {
	t := time.AfterFunc(timeout, func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
	})
	defer t.Stop()
	return cmd.Wait()
}

// tailStr 取字符串尾部若干字符，用于压缩超长的 ffmpeg stderr 输出（保留最贴近退出原因的行）
func tailStr(s string, n int) string {
	s = strings.TrimSpace(s)
	s = strings.ReplaceAll(s, "\r\n", " | ")
	s = strings.ReplaceAll(s, "\n", " | ")
	if len(s) <= n {
		return s
	}
	return "…" + s[len(s)-n:]
}

// normalizeFFmpegFontColor 将前端十六进制色（含 #RRGGBB / #RRGGBBAA）归一为 drawtext 可识别的 0x 形式
func normalizeFFmpegFontColor(c string) string {
	c = strings.TrimSpace(c)
	if c == "" {
		return "white@0.95"
	}
	if strings.HasPrefix(c, "#") {
		return "0x" + strings.TrimPrefix(c, "#")
	}
	return c
}

// findBuiltinFontPath 按可执行文件目录 → 工作目录的顺序寻找中文字体
func findBuiltinFontPath() string {
	return FindFontPath()
}

// buildBuiltinWatermarkText 组装「前缀（默认主播名）+ 动态时间」水印文本
func buildBuiltinWatermarkText(anchorName string) string {
	return BuildWatermarkText(watermarkStyleFromConfig(), anchorName)
}

func watermarkStyleFromConfig() WatermarkStyle {
	cfg := Config()
	return StyleFrom(
		cfg.WatermarkText,
		cfg.WatermarkFormat,
		cfg.WatermarkPosition,
		cfg.WatermarkFontColor,
		cfg.WatermarkFontSize,
	)
}

// builtinDrawtextPosStr 根据配置返回九宫格坐标
func builtinDrawtextPosStr() string {
	return DrawtextPos(Config().WatermarkPosition)
}

// prepareBuiltinDrawtextFilter 生成 drawtext 滤镜串，并落盘临时 textfile。
// live=true：视频烧录，时间每帧更新；false：截图，静态时刻。
func prepareBuiltinDrawtextFilter(anchorName, tag string, live bool) (filter string, textFile string, err error) {
	return PrepareDrawtextFilter(watermarkStyleFromConfig(), anchorName, tag, live)
}

// BuiltinRecordStream 调动底层 FFmpeg 进程并将推流直通本地文件，增加了高度强化的上下文状态管控防止僵尸进程
// flags 控制本任务是否落盘录像 / 是否旁路截屏。
// segmentTime 为本会话的切片时长（分钟），0 表示整场不切片。
// 返回 hitMax：是否因达到单主播最长录制时长（录制时长:n 分钟）而主动结束本次会话。
func RecordStream(ctx context.Context, streamURL, platformName, roomID, anchorName, avatar, quality string, segmentTime int, flags BuiltinTaskFlags) (hitMax bool) {
	// 配置热重载可能已在进入前取消上下文，此时不要空转拉起 ffmpeg
	if ctx.Err() != nil {
		return
	}

	if !flags.Record && !flags.Screenshot {
		log.Printf("⚪ [空转模式] %s | %s 录屏与截屏均已关闭，仅保持开播探测", platformName, anchorName)
		updateBuiltinStatus(platformName, roomID, anchorName, avatar, quality, "监控中")
		// 等待 ctx 取消或短暂休眠，避免外层循环疯狂打流
		select {
		case <-ctx.Done():
		case <-time.After(30 * time.Second):
		}
		return
	}

	statusLabel := "录制中"
	if !flags.Record && flags.Screenshot {
		statusLabel = "截屏中"
	}
	updateBuiltinStatus(platformName, roomID, anchorName, avatar, quality, statusLabel)

	safeName := sanitizeBuiltinFileName(anchorName)
	if safeName == "" {
		safeName = roomID
	}

	// 存储溢出护栏：主目录快满时自动切备选目录（只在白名单内选，不乱找）
	baseDir := ResolveRecordRoot()

	// ✨ 修改内容：提取当前日期并构建日期命名的子文件夹作为落盘根目录
	dateStr := time.Now().Format("2006-01-02")
	outDir := filepath.Join(baseDir, safeName, dateStr)
	// 目录建不出来（磁盘满 / 权限 / Windows 保留名）时必须中止本轮：
	// 原实现丢掉错误继续拉流，ffmpeg 秒退又被当「断流」每轮重试，日志里只剩噪音。
	if err := os.MkdirAll(outDir, os.ModePerm); err != nil {
		log.Printf("[BUILTIN] ❌ 创建录制目录失败 %s: %v（检查磁盘空间/目录权限）", outDir, err)
		updateBuiltinStatus(platformName, roomID, anchorName, avatar, quality, "目录创建失败")
		return
	}

	timestamp := time.Now().Format("2006-01-02_15-04-05")

	var args []string
	var outPath string

	ua := "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36"
	args = append(args, "-y", "-user_agent", ua)

	if platformName == "Douyin" {
		args = append(args, "-headers", "Referer: https://live.douyin.com/\r\n")
	} else if platformName == "Soop" {
		args = append(args, "-headers", "Referer: https://play.sooplive.com/\r\nOrigin: https://play.sooplive.com\r\n")
		if proxy := overseasProxyURL(); proxy != "" {
			args = append(args, "-http_proxy", proxy)
		}
	} else if platformName == "Kuaishou" {
		args = append(args, "-headers", "Referer: https://live.kuaishou.com/\r\n")
	} else if platformName == "Bilibili" {
		args = append(args, "-headers", "Referer: https://live.bilibili.com/\r\nOrigin: https://live.bilibili.com\r\n")
	} else if platformName == "Twitch" {
		// 国内环境需经代理访问 Twitch：优先使用控制台海外代理配置，留空回退标准代理环境变量
		if proxy := overseasProxyURL(); proxy != "" {
			args = append(args, "-http_proxy", proxy)
		}
		// 注意：服务器 ffmpeg 可能是 3.4 老版本，勿使用 4.4+ 才有的
		// -reconnect_on_http_error 等新选项；断流韧性依赖上层快速重开
	}

	// 抖音 FLV 节点抖动常见：放宽读超时到 60s，并开启 HTTP 断线重连
	args = append(args,
		"-rw_timeout", "60000000",
		"-reconnect", "1",
		"-reconnect_streamed", "1",
		"-reconnect_delay_max", "30",
		"-analyzeduration", "5000000",
		"-probesize", "5000000",
		"-i", streamURL,
	)
	args = append(args, "-map", "0:v?", "-map", "0:a?", "-ignore_unknown")

	// 仅截屏：强制短分片，抽帧后删片，磁盘不长期保留视频
	effectiveSegment := segmentTime
	if !flags.Record && flags.Screenshot {
		if effectiveSegment <= 0 || effectiveSegment > 2 {
			effectiveSegment = 2
		}
	}

	// 视频烧录水印：开启时必须重编码（libx264），关闭则零拷贝 copy
	// 单主播「水印:1/0」优先于全局开关（会话启动快照；变更靠 set_flags 重开会话）
	useVideoWM := flags.Record && builtinWatermarkOn(flags, Config().VideoWatermarkEnable)
	var videoCodecArgs []string
	if useVideoWM {
		vf, textFile, werr := prepareBuiltinDrawtextFilter(anchorName, "vid", true)
		if werr != nil {
			log.Printf("[BUILTIN] ⚠️ 视频水印准备失败，回退为无水印 copy 录制: %v", werr)
			videoCodecArgs = []string{"-c:v", "copy"}
		} else {
			defer os.Remove(textFile)
			// ultrafast + 限线程：直播烧录实时性优先，单路可从 ~300% 降到 ~100–150%；
			// crf 23 兼顾清晰度：截图直接取自重编码后的分片，量化过狠（旧值 26）会让截图同步发糊
			videoCodecArgs = []string{
				"-vf", vf,
				"-c:v", "libx264",
				"-preset", "ultrafast",
				"-tune", "zerolatency",
				"-crf", "23",
				"-threads", "2",
			}
			log.Printf("   🎬 视频画面烧录水印已启用（%s）", WatermarkWallClockNote)
		}
	} else {
		videoCodecArgs = []string{"-c:v", "copy"}
	}

	if effectiveSegment > 0 {
		outPath = filepath.Join(outDir, fmt.Sprintf("%s_%s_%%03d.ts", safeName, timestamp))
		args = append(args, videoCodecArgs...)
		args = append(args, "-c:a", "copy", "-f", "segment", "-segment_time", fmt.Sprintf("%d", effectiveSegment*60), "-reset_timestamps", "1", outPath)
	} else {
		outPath = filepath.Join(outDir, fmt.Sprintf("%s_%s.ts", safeName, timestamp))
		args = append(args, videoCodecArgs...)
		args = append(args, "-c:a", "copy", "-f", "mpegts", outPath)
	}

	// roomID 允许非 URL 手填（API 不做格式校验），拼进封面路径前必须清洗：
	// 否则 `..\..\x` 这类值会把封面写到 covers 目录之外。
	fileName := fmt.Sprintf("%s_%s.png", platformName, sanitizeBuiltinFileName(roomID))
	coverDir := filepath.Join(".", "covers")
	os.MkdirAll(coverDir, os.ModePerm)
	coverPath := filepath.Join(coverDir, fileName)

	modeDesc := fmt.Sprintf("录屏=%v 截屏=%v", flags.Record, flags.Screenshot)
	maxDesc := ""
	if flags.MaxDuration > 0 {
		maxDesc += fmt.Sprintf(" | 最长录制: %d 分钟", flags.MaxDuration)
	}
	if w := strings.TrimSpace(flags.Window); w != "" {
		maxDesc += fmt.Sprintf(" | 时段: %s", w)
	}
	log.Printf("\n🟢 [开始录制] 平台: %s | 主播: %s | 画质: %s | %s%s\n   📂 TS视频存至: %s", platformName, anchorName, formatBuiltinQualityName(quality), modeDesc, maxDesc, outPath)
	if flags.Screenshot {
		log.Printf("   📸 旁路截图机制已启动（间隔 %ds）", int(effectiveShotInterval(flags).Seconds()))
	}

	startTime := time.Now()
	key := platformName + "_" + roomID
	clearLastError(key)
	clearLiveBitrate(key)

	// 引入派生 Context 与 WaitGroup 强化协程与进程生命周期管理
	recordCtx, cancelRecord := context.WithCancel(ctx)
	defer cancelRecord()

	cmd := exec.Command(builtinFfmpegPath, args...)
	procutil.HideWindow(cmd)

	var stderrBuf builtinTailBuffer
	cmd.Stderr = &stderrBuf

	stdin, err := cmd.StdinPipe()
	if err != nil {
		log.Printf("获取ffmpeg stdin失败: %v", err)
		return
	}

	if err := cmd.Start(); err != nil {
		log.Printf("\n🔴 [启动录制失败] %s | %s: %v\n", platformName, anchorName, err)
		updateBuiltinStatus(platformName, roomID, anchorName, avatar, quality, "未开播等待中")
		return
	}

	// 使用 WaitGroup 精确实阻塞与释放旁路抽帧、弹幕采集与花屏探测子协程
	var wg sync.WaitGroup
	if flags.Record && builtinDanmakuOn(flags, Config().DanmakuEnable) {
		firstTS := fmt.Sprintf("%s_%s.ts", safeName, timestamp)
		if effectiveSegment > 0 {
			firstTS = fmt.Sprintf("%s_%s_000.ts", safeName, timestamp)
		}
		startDanmakuSidecar(recordCtx, &wg, platformName, roomID, anchorName, outDir, fmt.Sprintf("%s_%s", safeName, timestamp), firstTS, startTime)
	}
	if flags.Screenshot {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var lastModTime time.Time
			tickerInterval := effectiveShotInterval(flags)
			ticker := time.NewTicker(tickerInterval)
			defer ticker.Stop()

			coverCount := 1
			filePrefix := fmt.Sprintf("%s_%s", safeName, timestamp)

			// 抽帧成功后的统一收尾：归档截图 + 刷新任务头像并广播
			// （ticker 与起步快速重试两条路径共用，保证行为一致）
			onExtracted := func(extracted bool) {
				if !extracted {
					return
				}
				info, err := os.Stat(coverPath)
				if err != nil || info.Size() == 0 {
					return
				}
				modTime := info.ModTime()
				if !modTime.After(lastModTime) {
					return
				}
				lastModTime = modTime

				data, readErr := os.ReadFile(coverPath)
				if readErr == nil && len(data) > 0 {
					imgArchiveDir := filepath.Join(outDir, ScreenshotDirName)
					os.MkdirAll(imgArchiveDir, os.ModePerm)

					archiveCoverPath := filepath.Join(imgArchiveDir, fmt.Sprintf("%s_%s_cover_%04d.png", safeName, timestamp, coverCount))
					_ = os.WriteFile(archiveCoverPath, data, 0644)
					coverCount++
				}

				key := platformName + "_" + roomID
				if existing, ok := builtinStatusMap.Load(key); ok {
					task := *(existing.(*BuiltinTaskStatus))
					task.Avatar = fmt.Sprintf("/covers/%s?t=%d", fileName, time.Now().UnixMilli())
					builtinStatusMap.Store(key, &task)
					triggerBuiltinBroadcast()
				}
			}

			time.Sleep(5 * time.Second)
			// 起步快速重试：新录制分片的尾部暂时抽不出干净 I 帧，常规 20s 节拍下
			// 头几张会静默失败，前端要等 3~5 分钟才见到首图。这里改为每 5s 重试
			// 直至首张成功（上限 60s），成功后交由下方 ticker 按常规节拍续拍
			for i := 0; i < 12; i++ {
				if recordCtx.Err() != nil {
					return
				}
				onExtracted(extractBuiltinCoverFromLocalFile(outDir, filePrefix, coverPath, anchorName, builtinWatermarkOn(flags, Config().WatermarkEnable)))
				if !lastModTime.IsZero() {
					break
				}
				time.Sleep(5 * time.Second)
			}

			for {
				select {
				case <-recordCtx.Done(): // 收到严格终止指令，立刻结束旁路监测
					return
				case <-ticker.C:
					// 间隔与水印设置热生效：每轮重读该主播最新 flags，
					// 全局或单主播值变更后从下一轮起按新间隔/水印抽帧
					curFlags := getBuiltinTaskFlags(platformName, roomID)
					if want := effectiveShotInterval(curFlags); want != tickerInterval {
						tickerInterval = want
						ticker.Reset(want)
					}
					watermarkOn := builtinWatermarkOn(curFlags, Config().WatermarkEnable)
					extracted := extractBuiltinCoverFromLocalFile(outDir, filePrefix, coverPath, anchorName, watermarkOn)
					onExtracted(extracted)

					// 仅截屏模式：抽帧后清理已冷却的临时 TS（无论本次抽帧成败）
					if !flags.Record {
						cleanupScreenshotTempSegments(outDir, filePrefix, false)
					}
				}
			}
		}()
	}

	done := make(chan error, 1)
	go func() {
		done <- cmd.Wait()
	}()

	// 最长录制时长/时段窗口巡检：每 5 秒重读该主播最新 flags，
	// 时长上限与时段窗口中途修改都能热生效（调小立即收尾，调大/清零立即解除）
	maxTicker := time.NewTicker(5 * time.Second)
	defer maxTicker.Stop()

	// 统一收尾门闩与强杀定时器：确保只向 ffmpeg stdin 发一次 q、关一次管道，
	// 且进程正常退出后立刻回收强杀 timer，不留延迟 Kill 隐患。
	var stopSent bool
	var killTimer *time.Timer
	gracefulStopFFmpeg := func() {
		if stopSent {
			return
		}
		stopSent = true
		if stdin != nil {
			_, _ = io.WriteString(stdin, "q\n")
			_ = stdin.Close()
		}
		killTimer = time.AfterFunc(10*time.Second, func() {
			if cmd.Process != nil {
				_ = cmd.Process.Kill()
			}
		})
	}
	defer func() {
		if killTimer != nil {
			killTimer.Stop()
		}
	}()

	// 花屏（色度丢失）检测巡检：录制中周期性从当前分片尾部抽样帧判定。
	// 探测放到受 recordCtx 控制的单飞协程异步执行，避免慢探测阻塞 selectLoop 与优雅停机。
	segPrefix := fmt.Sprintf("%s_%s", safeName, timestamp)
	type flawProbeMsg struct {
		seg     string
		verdict FlawVerdict
	}
	var flawTicker *time.Ticker
	var flawTick <-chan time.Time
	flawResultCh := make(chan flawProbeMsg, 1)
	flawProbing := false
	flawInterval := time.Duration(Config().FlawDetectInterval) * time.Second
	if flawInterval <= 0 {
		flawInterval = 30 * time.Second
	}
	if flags.Record {
		flawTicker = time.NewTicker(flawInterval)
		defer flawTicker.Stop()
		flawTick = flawTicker.C
	}
	var flawBadSegment string // 命中的坏分片，收尾后改名标记
	var lastFlawRestart time.Time

	// 假死流（零增长）看门狗与录制中途磁盘巡检（仅录屏会话启用）
	var stallTicker *time.Ticker
	var stallTick <-chan time.Time
	var diskTicker *time.Ticker
	var diskTick <-chan time.Time
	watchdog := newStallWatchdog(stallMaxZeroTicks)
	lastSampleAt := startTime
	if flags.Record {
		si := stallCheckInterval
		if si <= 0 {
			si = 30 * time.Second
		}
		stallTicker = time.NewTicker(si)
		defer stallTicker.Stop()
		stallTick = stallTicker.C

		di := diskCheckInterval
		if di <= 0 {
			di = 60 * time.Second
		}
		diskTicker = time.NewTicker(di)
		defer diskTicker.Stop()
		diskTick = diskTicker.C
	}

	var sessionErr error

	// 核心生命周期管控模型（hitMax 为命名返回值：录满主动收尾时通知监控循环，本场不再续录）
selectLoop:
	for {
		select {
		case <-recordCtx.Done():
			log.Printf("\n⚠️ [终止信号] 收到任务中止信号，正在安全结束 %s | %s ...\n", platformName, anchorName)
			gracefulStopFFmpeg()

			select {
			case <-done:
				log.Printf("\n✅ [手动停止] %s | %s | 录像已安全保存完毕\n", platformName, anchorName)
			case <-time.After(10 * time.Second):
				if cmd.Process != nil {
					_ = cmd.Process.Kill() // 10秒不退则毫不留情强杀，断绝僵尸进程
				}
				log.Printf("\n🔴 [超时强杀] %s | %s | FFmpeg卡死已回收内存\n", platformName, anchorName)
			}
			break selectLoop
		case err := <-done:
			sessionErr = err
			duration := time.Since(startTime)
			if hitMax {
				log.Printf("\n🏁 [录制完成] %s | %s | 时长: %s（已达设定录制上限）\n", platformName, anchorName, formatBuiltinDuration(duration))
			} else if err != nil {
				log.Printf("\n🔴 [录制异常/断流] %s | %s | 时长: %s | 错误: %v\n🔥 FFmpeg 底层真实报错:\n%s\n", platformName, anchorName, formatBuiltinDuration(duration), err, stderrBuf.String())
			} else {
				log.Printf("\n🟢 [录制结束] %s | %s | 时长: %s (自然完成)\n", platformName, anchorName, formatBuiltinDuration(duration))
			}
			break selectLoop
		case <-maxTicker.C:
			if stopSent {
				continue
			}
			curFlags := getBuiltinTaskFlags(platformName, roomID)
			// 定时窗口：录制中途跨出时段则优雅收尾；窗口重开后由监控循环自动续录
			if !inRecordingWindow(curFlags.Window, time.Now()) {
				log.Printf("\n⏰ [时段结束] %s | %s | 已超出录制时段 %s，正在安全收尾...\n", platformName, anchorName, strings.TrimSpace(curFlags.Window))
				gracefulStopFFmpeg()
				continue
			}
			if curFlags.MaxDuration <= 0 {
				continue
			}
			if time.Since(startTime) >= time.Duration(curFlags.MaxDuration)*time.Minute {
				hitMax = true
				log.Printf("\n⏹️ [录满上限] %s | %s | 已达最长录制时长 %d 分钟，正在安全收尾...\n", platformName, anchorName, curFlags.MaxDuration)
				gracefulStopFFmpeg()
			}
		case <-stallTick:
			if stopSent {
				continue
			}
			now := time.Now()
			elapsed := now.Sub(lastSampleAt)
			lastSampleAt = now
			totalBytes := sessionSegmentBytes(outDir, segPrefix)
			rate, stalled := watchdog.Sample(totalBytes, elapsed)
			if rate != "" {
				setLiveBitrate(key, rate)
			}
			if !stalled {
				continue
			}
			n := stallCount(key)
			if n >= stallMaxRestarts {
				msg := fmt.Sprintf("持续零写入且本场假死重连已达上限 %d 次", stallMaxRestarts)
				setLastError(key, msg)
				log.Printf("\n🚨 [假死看门狗] %s | %s | %s，停止自动重连\n", platformName, anchorName, msg)
				continue
			}
			setStallCount(key, n+1)
			incReconnectCount(key)
			markStallRestart(key)
			log.Printf("\n🔄 [假死看门狗] %s | %s | 连续多次采样零字节写入（第 %d/%d 次），安全收尾后立即重连...\n",
				platformName, anchorName, n+1, stallMaxRestarts)
			gracefulStopFFmpeg()
		case <-diskTick:
			if stopSent {
				continue
			}
			action, targetRoot, curFree := EvaluateMidRecordDisk(baseDir)
			switch action {
			case diskActionSwitch:
				markDiskSwitchRestart(key)
				log.Printf("\n💾 [换盘重录] %s | %s | 当前目录 %s 剩余 %.1fGB，将切段并转至 %s...\n",
					platformName, anchorName, baseDir, gb(curFree), targetRoot)
				gracefulStopFFmpeg()
			case diskActionHardStop:
				setLastError(key, fmt.Sprintf("录制盘剩余仅 %.2fGB（低于硬红线），已保护性停止", gb(curFree)))
				log.Printf("\n🛑 [磁盘硬红线] %s | %s | 当前目录 %s 剩余仅 %.2fGB 且无可用备选盘，安全收尾！\n",
					platformName, anchorName, baseDir, gb(curFree))
				gracefulStopFFmpeg()
			}
		case <-flawTick:
			// 花屏（色度丢失）巡检：每次重读配置，开关/动作/阈值/间隔都可热改。
			if stopSent || flawProbing {
				continue
			}
			cfg := Config()
			if !cfg.FlawDetectEnable {
				continue
			}
			if want := time.Duration(cfg.FlawDetectInterval) * time.Second; want > 0 && want != flawInterval {
				flawInterval = want
				flawTicker.Reset(want)
			}
			// 冷却：距上次花屏重录不足冷却期时跳过，避免刚重开就再次判定造成抖动
			if !lastFlawRestart.IsZero() && time.Since(lastFlawRestart) < flawRestartCooldown {
				continue
			}
			seg := latestBuiltinSegment(outDir, segPrefix, flawMinSegBytes)
			if seg == "" {
				continue
			}
			flawProbing = true
			ratio := cfg.FlawDetectRatio
			wg.Add(1)
			go func(segPath string, th float64) {
				defer wg.Done()
				v := probeChromaFlawCtx(recordCtx, segPath, flawProbeFrames, th)
				flawResultCh <- flawProbeMsg{seg: segPath, verdict: v}
			}(seg, ratio)
		case res := <-flawResultCh:
			flawProbing = false
			if stopSent || recordCtx.Err() != nil {
				continue
			}
			v := res.verdict
			if v.Err != nil {
				// 分片刚切出来时数据不够属正常，不刷日志；取消也不算错误；其它错误必须暴露出来
				if !errors.Is(v.Err, errFlawSegmentTooSmall) && !errors.Is(v.Err, context.Canceled) {
					log.Printf("⚠️ [花屏检测] %s | %s | 探测失败: %v", platformName, anchorName, v.Err)
				}
				continue
			}
			if !v.Flawed {
				continue
			}

			cfg := Config()
			n := flawCount(key)
			if cfg.FlawDetectAction != "restart" {
				log.Printf("\n⚠️ [花屏告警] %s | %s | %s（动作=log，仅记录不中断）\n", platformName, anchorName, v.String())
				continue
			}
			if n >= cfg.FlawMaxRestarts {
				log.Printf("\n🚨 [花屏] %s | %s | %s，本场自动重录已达上限 %d 次，停止重录（画面可能持续异常）\n",
					platformName, anchorName, v.String(), cfg.FlawMaxRestarts)
				continue
			}

			setFlawCount(key, n+1)
			lastFlawRestart = time.Now()
			flawBadSegment = res.seg
			// 打「花屏重录」标记：监控循环据此立即重开，不报下播、不走 30 秒断流退避
			markFlawRestart(key)
			log.Printf("\n🔄 [花屏重录] %s | %s | %s，第 %d/%d 次自动重录，安全收尾后重新拉流...\n",
				platformName, anchorName, v.String(), n+1, cfg.FlawMaxRestarts)
			gracefulStopFFmpeg()
		}
	}

	cancelRecord()
	clearLiveBitrate(key)

	wg.Wait() // 彻底等待旁路抽帧与花屏探测协程销毁

	// 花屏重录：ffmpeg 已退出、文件句柄已释放，此时才能安全改名
	//（录制中文件被占用，Windows 上 os.Rename 会失败）。
	markBadSegment(flawBadSegment)

	// 仅截屏：结束后强制清空本场全部残留临时 TS（含 2 分钟内的在写文件）
	if !flags.Record {
		cleanupScreenshotTempSegments(outDir, fmt.Sprintf("%s_%s", safeName, timestamp), true)
	}

	// 自动清理小于 1KB 的失效封面图残余
	if info, err := os.Stat(coverPath); err == nil && info.Size() < 1024 {
		os.Remove(coverPath)
	}

	// 录制稳定超过 60s 视为当前路线健康，清零短时闪断计数；
	// 20s 内异常退出（非主动停止/非录满）记为短时闪断，供下次重连轮换 CDN 或切 HLS 兜底。
	sessionDur := time.Since(startTime)
	if sessionDur >= 60*time.Second {
		resetShortFailStreak(key)
	} else if sessionErr != nil && !hitMax && !stopSent && ctx.Err() == nil && !isSilentRestart(key) && sessionDur < 20*time.Second {
		incShortFailStreak(key)
	}

	if sessionErr != nil && !hitMax && !stopSent && ctx.Err() == nil && !isSilentRestart(key) {
		detail := tailStr(stderrBuf.String(), 120)
		if detail != "" {
			setLastError(key, "断流退出: "+detail)
		} else {
			setLastError(key, "断流退出: "+sessionErr.Error())
		}
	}

	switch {
	case isConfigRestart(key):
		updateBuiltinStatus(platformName, roomID, anchorName, avatar, quality, "配置重载中")
	case isFlawRestart(key):
		updateBuiltinStatus(platformName, roomID, anchorName, avatar, quality, "花屏重录中")
	case isStallRestart(key):
		updateBuiltinStatus(platformName, roomID, anchorName, avatar, quality, "假死重连中")
	case isDiskSwitchRestart(key):
		updateBuiltinStatus(platformName, roomID, anchorName, avatar, quality, "切换存储中")
	default:
		updateBuiltinStatus(platformName, roomID, anchorName, avatar, quality, "未开播等待中")
	}

	return hitMax
}

// screenshotInterval 返回全局定期截图间隔（秒），配置非法时回落默认 20 秒。
func screenshotInterval() time.Duration {
	if n := Config().ScreenshotInterval; n > 0 {
		return time.Duration(n) * time.Second
	}
	return 20 * time.Second
}

// effectiveShotInterval 返回该任务实际生效的截图间隔：
// 主播行里显式配置了「截图间隔:n」时优先用单任务值，否则跟随全局。
func effectiveShotInterval(flags BuiltinTaskFlags) time.Duration {
	if flags.ShotInterval > 0 {
		return time.Duration(flags.ShotInterval) * time.Second
	}
	return screenshotInterval()
}

// builtinWatermarkOn 计算单任务水印生效值：主播强制指定（水印:1/0）优先，
// 否则跟随全局开关。同时用于截图水印与视频烧录水印。
// f.Watermark：0=跟随全局，1=强制开，2=强制关。
func builtinWatermarkOn(f BuiltinTaskFlags, globalOn bool) bool {
	switch f.Watermark {
	case 1:
		return true
	case 2:
		return false
	}
	return globalOn
}

// cleanupScreenshotTempSegments 删除仅截屏模式下的临时 TS。
// force=false：仅删除已冷却（>2 分钟）的分片，避免误删仍在写入的文件；
// force=true：会话结束时强制清空该前缀下全部残留，防止泄漏。
func cleanupScreenshotTempSegments(dir, filePrefix string, force bool) {
	files, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, f := range files {
		if f.IsDir() || !strings.HasPrefix(f.Name(), filePrefix) || !strings.HasSuffix(f.Name(), ".ts") {
			continue
		}
		if !force {
			info, err := f.Info()
			if err != nil || time.Since(info.ModTime()) < 2*time.Minute {
				continue
			}
		}
		_ = os.Remove(filepath.Join(dir, f.Name()))
	}
}

// wrapperStartMonitorIfNotRunning 将单个监控目标封入守护协程，并实现任务防重载冲突及心跳检测重连功能
