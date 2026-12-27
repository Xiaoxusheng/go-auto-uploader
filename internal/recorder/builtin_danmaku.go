package recorder

import (
	"bytes"
	"context"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"upload/internal/danmaku"
	"upload/internal/procutil"
)

// builtinDanmakuOn 计算单主播弹幕录制生效值：0=跟随全局，1=强制开，2=强制关。
func builtinDanmakuOn(f BuiltinTaskFlags, globalOn bool) bool {
	switch f.Danmaku {
	case 1:
		return true
	case 2:
		return false
	}
	return globalOn
}

// danmakuSupportedPlatform 返回当前内置弹幕采集支持的平台。
func danmakuSupportedPlatform(platform string) bool {
	return platform == "Douyin" || platform == "Bilibili" || platform == "Twitch"
}

// startDanmakuSidecar 在独立旁路协程启动弹幕采集并按分片自动写入同名 .xml。
// 全程受 recordCtx 与 wg 管控，且任何采集异常都只在旁路内部消化，绝不影响主录制。
func startDanmakuSidecar(ctx context.Context, wg *sync.WaitGroup, platformName, roomID, anchorName, outDir, segPrefix, firstTSName string, startTime time.Time) {
	if !danmakuSupportedPlatform(platformName) {
		return
	}
	key := platformName + "_" + roomID
	writer := danmaku.NewSegmentWriter(outDir, segPrefix, firstTSName, startTime)
	writer.SetVideoSizeProber(probeVideoDimensions)
	writer.SetOnASSGenerated(func(assPath string, count int, err error) {
		if err != nil {
			log.Printf("   ⚠️ [弹幕字幕] 生成 %s 失败: %v", filepath.Base(assPath), err)
			return
		}
		if count > 0 {
			log.Printf("   💬 [弹幕字幕] 已自动生成 %s（%d 条弹幕）", filepath.Base(assPath), count)
		}
	})

	var writeWarning sync.Once
	onEvent := func(ev danmaku.Event) {
		if err := writer.Write(ev); err == nil {
			addDanmakuCount(key, 1)
		} else {
			writeWarning.Do(func() {
				log.Printf("[DANMAKU] %s 弹幕写入失败: %v", anchorName, err)
			})
		}
	}

	// 切片时独立记录新 TS 的首次落盘时间，不能等下一条弹幕才去读已被反复更新的 mtime。
	done := make(chan struct{})
	if strings.HasSuffix(firstTSName, "_000.ts") {
		wg.Go(func() {
			ticker := time.NewTicker(500 * time.Millisecond)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-done:
					return
				case <-ticker.C:
					if err := writer.RefreshSegment(); err != nil {
						log.Printf("[DANMAKU] %s 弹幕切片失败: %v", anchorName, err)
					}
				}
			}
		})
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		defer func() {
			close(done)
			if err := writer.Close(); err != nil {
				log.Printf("[DANMAKU] %s 弹幕收尾失败: %v", anchorName, err)
			}
			if total := writer.Total(); total > 0 {
				log.Printf("   💬 [弹幕收尾] %s | %s 本段共记录 %d 条弹幕", platformName, anchorName, total)
			}
		}()

		switch platformName {
		case "Douyin":
			realID := getRealRoomID(key)
			if realID == "" && isAllDigits(roomID) {
				realID = roomID
			}
			if realID == "" {
				log.Printf("[DANMAKU][Douyin] %s 缺少真实 room_id，跳过本次弹幕采集", anchorName)
				return
			}
			ck := platformCookie("Douyin")
			if ck == "" {
				ck = "ttwid=" + douyinAnonTTWID(ctx)
			}
			log.Printf("   💬 旁路弹幕采集已启动（抖音 room_id=%s）", realID)
			_ = danmaku.RunDouyin(ctx, danmaku.DouyinOptions{
				RoomID:     realID,
				Cookie:     ck,
				SignABogus: builtinGenerateABogus,
				HTTPClient: builtinHTTPClient,
			}, onEvent)

		case "Bilibili":
			realIDStr := getRealRoomID(key)
			if realIDStr == "" {
				realIDStr = bilibiliNormalizeRoomID(roomID)
			}
			rid, err := strconv.ParseInt(realIDStr, 10, 64)
			if err != nil || rid <= 0 {
				log.Printf("[DANMAKU][Bilibili] %s 房间号无效(%q)，跳过本次弹幕采集", anchorName, realIDStr)
				return
			}
			log.Printf("   💬 旁路弹幕采集已启动（B站 room_id=%d）", rid)
			_ = danmaku.RunBilibili(ctx, danmaku.BilibiliOptions{
				RoomID:     rid,
				Cookie:     bilibiliCookie(),
				HTTPClient: builtinHTTPClient,
			}, onEvent)

		case "Twitch":
			log.Printf("   💬 旁路弹幕采集已启动（Twitch #%s）", roomID)
			_ = danmaku.RunTwitch(ctx, danmaku.TwitchOptions{
				Channel:  roomID,
				ProxyURL: overseasProxyURL(),
			}, onEvent)
		}
	}()
}

// probeVideoDimensions 快速探测录像分片宽高（3s 超时），供 .ass 自动匹配横屏 16:9 / 竖屏 9:16 画布。
// 探测失败或无 ffprobe 时返回 (0, 0)，由转换器回退默认 1920×1080，绝不阻断流程。
func probeVideoDimensions(tsPath string) (int, int) {
	if tsPath == "" {
		return 0, 0
	}
	if _, err := os.Stat(tsPath); err != nil {
		return 0, 0
	}
	ffprobeBin := ""
	if builtinFfmpegPath != "" && builtinFfmpegPath != "ffmpeg" {
		dir := filepath.Dir(builtinFfmpegPath)
		base := "ffprobe"
		if strings.HasSuffix(strings.ToLower(builtinFfmpegPath), ".exe") {
			base = "ffprobe.exe"
		}
		cand := filepath.Join(dir, base)
		if _, err := os.Stat(cand); err == nil {
			ffprobeBin = cand
		}
	}
	if ffprobeBin == "" {
		if p, err := exec.LookPath("ffprobe"); err == nil {
			ffprobeBin = p
		}
	}
	if ffprobeBin == "" {
		return 0, 0
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, ffprobeBin,
		"-v", "error",
		"-select_streams", "v:0",
		"-show_entries", "stream=width,height",
		"-of", "csv=p=0",
		tsPath,
	)
	procutil.HideWindow(cmd)
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return 0, 0
	}
	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		parts := strings.Split(strings.TrimSpace(line), ",")
		if len(parts) < 2 {
			continue
		}
		w, err1 := strconv.Atoi(strings.TrimSpace(parts[0]))
		h, err2 := strconv.Atoi(strings.TrimSpace(parts[1]))
		if err1 == nil && err2 == nil && w > 0 && h > 0 {
			return w, h
		}
	}
	return 0, 0
}

// sweepExpiredDanmakuXML 清理本地超过保留期的 .xml/.ass 弹幕文件（仅未开启弹幕上传时执行，
// 防止长期本地留存的弹幕与字幕文件无限堆积）。
func sweepExpiredDanmakuXML(roots []string, cutoff time.Time) (removed int, freed int64) {
	for _, root := range roots {
		anchors, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, a := range anchors {
			if !a.IsDir() {
				continue
			}
			anchorDir := filepath.Join(root, a.Name())
			days, err := os.ReadDir(anchorDir)
			if err != nil {
				continue
			}
			for _, d := range days {
				if !d.IsDir() {
					continue
				}
				dayDir := filepath.Join(anchorDir, d.Name())
				entries, err := os.ReadDir(dayDir)
				if err != nil {
					continue
				}
				for _, e := range entries {
					lower := strings.ToLower(e.Name())
					if e.IsDir() || (!strings.HasSuffix(lower, ".xml") && !strings.HasSuffix(lower, ".ass")) {
						continue
					}
					full := filepath.Join(dayDir, e.Name())
					info, err := os.Stat(full)
					if err != nil || !info.ModTime().Before(cutoff) {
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
