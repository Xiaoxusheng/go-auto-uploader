package cmd

import (
	"fmt"
	"math"
	"strings"
	"time"

	"upload/internal/cli/client"
	"upload/internal/cli/theme"
)

// —— 数值与时间格式化 ——

// FormatBytes 把字节数格式化成 2.61 GB / 312.00 MB / 0 B。
func FormatBytes(b int64) string {
	f, unit := float64(b), "B"
	for _, next := range []string{"KB", "MB", "GB", "TB", "PB"} {
		if math.Abs(f) < 1024 {
			break
		}
		f /= 1024
		unit = next
	}
	if unit == "B" {
		return fmt.Sprintf("%d B", int64(f))
	}
	return fmt.Sprintf("%.2f %s", f, unit)
}

// FormatSpeed 把「字节每秒」格式化成 18.40 MB/s。
func FormatSpeed(bps int64) string {
	if bps <= 0 {
		return "0 B/s"
	}
	return FormatBytes(bps) + "/s"
}

// FormatMBPerSec 把以 MB/s 计的限速值带上单位；0 表示不限速。
func FormatMBPerSec(mb int) string {
	if mb <= 0 {
		return "不限速"
	}
	return fmt.Sprintf("%d MB/s", mb)
}

// FormatDurationSec 把秒数格式化成 3d 4h / 02h05m41s / 05m41s / 41s。
func FormatDurationSec(sec int64) string {
	if sec < 0 {
		sec = 0
	}
	d, h := sec/86400, sec%86400/3600
	m, s := sec%3600/60, sec%60
	switch {
	case d > 0:
		return fmt.Sprintf("%dd %dh", d, h)
	case h > 0:
		return fmt.Sprintf("%02dh%02dm%02ds", h, m, s)
	case m > 0:
		return fmt.Sprintf("%02dm%02ds", m, s)
	}
	return fmt.Sprintf("%ds", s)
}

// FormatDuration 把时间段格式化成带单位的短文案。
func FormatDuration(d time.Duration) string {
	if d < time.Second {
		return fmt.Sprintf("%dms", d.Milliseconds())
	}
	if d < time.Minute {
		return fmt.Sprintf("%.1fs", d.Seconds())
	}
	return FormatDurationSec(int64(d.Seconds()))
}

// FormatTime 把 Unix 毫秒时间戳格式化成 2006-01-02 15:04:05；0 显示为 -。
func FormatTime(ms int64) string {
	if ms <= 0 {
		return "-"
	}
	return time.UnixMilli(ms).Format("2006-01-02 15:04:05")
}

// FormatTimeSec 把 Unix 秒时间戳格式化成 2006-01-02 15:04:05；0 显示为 -。
func FormatTimeSec(sec int64) string {
	if sec <= 0 {
		return "-"
	}
	return time.Unix(sec, 0).Format("2006-01-02 15:04:05")
}

// FormatCountdown 把「距今多少秒」格式化成 04m 18s 后；已到点显示「即将」。
func FormatCountdown(sec int64) string {
	if sec <= 0 {
		return "即将"
	}
	if sec >= 3600 {
		return FormatDurationSec(sec) + " 后"
	}
	return fmt.Sprintf("%02dm %02ds 后", sec/60, sec%60)
}

// FormatScanCountdown 格式化服务端返回的 nextScanTime：
// 服务端运行中写 UnixMilli 毫秒时间戳，正在扫描中写 -1，未排期写 0；兼容按秒传入的旧测试值。
func FormatScanCountdown(nextScan int64, now time.Time) string {
	switch {
	case nextScan == -1:
		return "扫描中"
	case nextScan <= 0:
		return "未排期"
	}
	targetSec := nextScan
	if targetSec > 1_000_000_000_000 {
		targetSec /= 1000
	}
	return FormatCountdown(targetSec - now.Unix())
}

// FormatAgo 把 Unix 毫秒时间戳格式化成「多久以前」；超过一周的改给日期时间。0 显示为 -。
func FormatAgo(ms int64) string {
	if ms <= 0 {
		return "-"
	}
	d := time.Since(time.UnixMilli(ms))
	switch {
	case d < 0:
		return time.UnixMilli(ms).Format("15:04:05")
	case d < 10*time.Second:
		return "刚刚"
	case d < time.Minute:
		return fmt.Sprintf("%d 秒前", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%d 分钟前", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%d 小时前", int(d.Hours()))
	case d < 7*24*time.Hour:
		return fmt.Sprintf("%d 天前", int(d.Hours()/24))
	}
	return time.UnixMilli(ms).Format("2006-01-02 15:04")
}

// FormatPct 把 0~1 的比例格式化成带 % 的整数。
func FormatPct(ratio float64) string {
	return fmt.Sprintf("%d%%", int(math.Round(theme.Clamp(ratio)*100)))
}

// FormatETA 按已上传量与速度估算剩余时间。
func FormatETA(uploaded, size, speed int64) string {
	if speed <= 0 || size <= uploaded {
		return "-"
	}
	return FormatDuration(time.Duration((size-uploaded)/speed) * time.Second)
}

// ProgressRatio 由上传任务算出 0~1 的进度。
func ProgressRatio(t client.UploadTask) float64 {
	if t.Size <= 0 {
		return 0
	}
	return theme.Clamp(float64(t.Uploaded) / float64(t.Size))
}

// Mask 把密钥类字符串脱敏成「前 6 位…后 4 位」并带上长度；过短的只透露长度。
func Mask(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	r := []rune(s)
	if len(r) <= 12 {
		return fmt.Sprintf("（已设置，%d 字符）", len(r))
	}
	return fmt.Sprintf("%s…%s（%d 字符）", string(r[:6]), string(r[len(r)-4:]), len(r))
}
