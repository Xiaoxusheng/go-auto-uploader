package pose

import (
	"context"
	"encoding/binary"
	"io"
	"math"
	"os"
	"os/exec"
	"strconv"
	"time"

	"upload/internal/procutil"
)

const rhythmRate = 8000

// segmentRhythm 仅从本地短窗提取节奏证据。无声、缺轨、超时都不改变原判断。
// motion 每秒 5 点，首点为占位零值。返回 0..1 同步强度，不是舞蹈概率。
func segmentRhythm(ctx context.Context, ffmpegBin, src string, start, duration int, motion []float64) (float64, bool) {
	if ctx.Err() != nil || start < 0 || duration < 4 || duration > 8 || len(motion) < duration*5-1 {
		return 0, false
	}
	if fi, err := os.Stat(src); err != nil || !fi.Mode().IsRegular() {
		return 0, false
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, ffmpegBin, "-nostdin", "-v", "error", "-filter_threads", "1", "-protocol_whitelist", "file",
		"-ss", strconv.Itoa(start), "-threads", "1", "-i", src, "-t", strconv.Itoa(duration),
		"-map", "0:a:0", "-ac", "1", "-ar", strconv.Itoa(rhythmRate), "-f", "s16le", "pipe:1")
	procutil.HideWindow(cmd)
	stdout, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		return 0, false
	}
	size := duration * rhythmRate * 2
	// 多读 1 字节作越界检查，正常有数据且未越界时 ReadFull 返回 ErrUnexpectedEOF。
	pcm := make([]byte, size+1)
	n, err := io.ReadFull(stdout, pcm)
	if err != io.ErrUnexpectedEOF {
		cancel() // 输出越界时先终止生产者，避免 Wait 阻塞在写满的管道上。
	}
	if cmd.Wait() != nil || ctx.Err() != nil || n < size-rhythmRate/2 {
		return 0, false
	}
	return rhythmScore(pcm[:n], motion[1:min(len(motion), duration*5)])
}

// rhythmScore 每 10ms 计算低频能量的上升量。只在音频中找拍速，再独立检查
// 动作强度能否以该拍速或每两拍一次重复，避免把背景音乐本身当成舞蹈。
func rhythmScore(pcm []byte, motion []float64) (float64, bool) {
	const step = rhythmRate / 100 * 2
	if len(pcm) < 375*step || len(motion) < 18 {
		return 0, false
	}
	onsets := make([]float64, len(pcm)/step)
	var bass, prev, sum float64
	for i := range onsets {
		var energy float64
		for j := i * step; j < (i+1)*step; j += 2 {
			x := float64(int16(binary.LittleEndian.Uint16(pcm[j:]))) / 32768
			bass += 0.14 * (x - bass) // 约 190 Hz 的一阶低通
			energy += bass * bass
		}
		level := math.Log1p(energy * 1000)
		onsets[i] = max(0, level-prev)
		sum += onsets[i]
		prev = level
	}
	if sum < 1 {
		return 0, false
	}
	avg := sum / float64(len(onsets))
	var power float64
	for i := range onsets {
		onsets[i] -= avg
		power += onsets[i] * onsets[i]
	}
	if power < 1e-6 {
		return 0, false
	}
	// 约 73–143 BPM，在 5fps 骨架采样的可辨范围内。一拍和两拍均有重复才有高分。
	var peak, hz float64
	for lag := 42; lag <= 82; lag++ {
		var corr float64
		for i, v := range onsets[2*lag:] {
			corr += v * (onsets[i+lag] + onsets[i])
		}
		if r := corr / (2 * power); r > peak {
			peak, hz = r, 100/float64(lag)
		}
	}
	if peak < 0.1 {
		return 0, true
	}
	sync := max(motionBeatPower(motion, hz), motionBeatPower(motion, hz/2))
	if math.IsNaN(sync) {
		return 0, false
	}
	return min(1, peak/0.4) * min(1, sync/0.35), true
}

// motionBeatPower 用拍速对应的正弦和余弦投影估计能量占比，允许肢体动作有固定相位差。
func motionBeatPower(motion []float64, hz float64) float64 {
	var mean, re, im, power float64
	for _, v := range motion {
		mean += v / float64(len(motion))
	}
	for i, v := range motion {
		v -= mean
		s, c := math.Sincos(2 * math.Pi * hz * float64(i) / 5)
		re += v * c
		im += v * s
		power += v * v
	}
	if power < 1e-8 {
		return 0
	}
	return 2 * (re*re + im*im) / (power * float64(len(motion)))
}
