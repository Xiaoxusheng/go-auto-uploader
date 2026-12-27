// Package convert 在上传前将直播 TS 切片无损 remux 为 MP4。
package convert

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"upload/internal/procutil"
)

// ErrMP4Exists 表示目标已存在，不能推定它一定由当前 TS 生成。
var ErrMP4Exists = errors.New("同名 MP4 已存在")

// IsTS 判断是否为 .ts 直播切片（大小写不敏感）。
func IsTS(path string) bool {
	return strings.EqualFold(filepath.Ext(path), ".ts")
}

// IsArtifact 中间产物（.part/.tmp）及花屏坏分片（.flaw）不得进入上传链路。
func IsArtifact(path string) bool {
	lower := strings.ToLower(path)
	return strings.HasSuffix(lower, ".part") || strings.HasSuffix(lower, ".tmp") || strings.HasSuffix(lower, ".flaw")
}

// TSToMP4 将 tsPath 无损封装为同名 .mp4。
// ffmpegBin 为空时走 PATH。已有同名文件时返回 ErrMP4Exists。
func TSToMP4(tsPath, ffmpegBin string) (string, error) {
	return TSToMP4Context(context.Background(), tsPath, ffmpegBin)
}

// TSToMP4Context 只操作本次创建的临时文件，成功后以不可覆盖方式发布。
func TSToMP4Context(ctx context.Context, tsPath, ffmpegBin string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	mp4Path := strings.TrimSuffix(tsPath, filepath.Ext(tsPath)) + ".mp4"
	if _, err := os.Lstat(mp4Path); err == nil {
		return "", fmt.Errorf("%w: %s", ErrMP4Exists, mp4Path)
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("检查 MP4 目标: %w", err)
	}
	if ffmpegBin == "" || ffmpegBin == "ffmpeg" {
		if p, err := exec.LookPath("ffmpeg"); err == nil {
			ffmpegBin = p
		}
	}
	if ffmpegBin == "" {
		return "", fmt.Errorf("未找到 ffmpeg")
	}

	tmp, err := os.CreateTemp(filepath.Dir(mp4Path), ".remux-*.mp4.part")
	if err != nil {
		return "", fmt.Errorf("创建 MP4 临时文件: %w", err)
	}
	partPath := tmp.Name()
	defer os.Remove(partPath)
	if err := tmp.Close(); err != nil {
		return "", fmt.Errorf("关闭 MP4 临时文件: %w", err)
	}

	// 必须显式 -f mp4：输出扩展名是 .mp4.part，ffmpeg 无法识别格式
	attempts := [][]string{
		{"-y", "-i", tsPath, "-c", "copy", "-bsf:a", "aac_adtstoasc", "-f", "mp4", "-movflags", "+faststart", partPath},
		{"-y", "-i", tsPath, "-c", "copy", "-f", "mp4", "-movflags", "+faststart", partPath},
	}

	var lastErr error
	for i, args := range attempts {
		start := time.Now()
		cmd := exec.CommandContext(ctx, ffmpegBin, args...)
		procutil.HideWindow(cmd)
		if _, err := cmd.Output(); err != nil {
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			var detail string
			var exit *exec.ExitError
			if errors.As(err, &exit) {
				detail = strings.TrimSpace(string(exit.Stderr))
			}
			lastErr = fmt.Errorf("尝试#%d失败: %w / %s", i+1, err, detail)
			continue
		}
		info, err := os.Stat(partPath)
		if err != nil || info.Size() == 0 {
			lastErr = fmt.Errorf("输出为空: %v", err)
			continue
		}
		if err := ctx.Err(); err != nil {
			return "", err
		}
		if err := publishMP4(partPath, mp4Path); err != nil {
			return "", err
		}
		log.Printf("[CONVERT] ✅ TS→MP4 成功: %s → %s (%.2f MB, 耗时 %s)",
			filepath.Base(tsPath), filepath.Base(mp4Path), float64(info.Size())/1024/1024, time.Since(start).Truncate(time.Millisecond))
		return mp4Path, nil
	}
	return "", fmt.Errorf("TS 转 MP4 失败: %w", lastErr)
}

// 同目录硬链接一次性完成「目标不存在」判断和发布，避免检查到改名之间
// 其它任务新建了同名 MP4 又被覆盖。不支持硬链接时保留 TS，不做覆盖式改名。
func publishMP4(partPath, mp4Path string) error {
	if err := os.Link(partPath, mp4Path); err != nil {
		if errors.Is(err, os.ErrExist) {
			return fmt.Errorf("%w: %s", ErrMP4Exists, mp4Path)
		}
		return fmt.Errorf("发布 MP4 失败: %w", err)
	}
	return nil
}
