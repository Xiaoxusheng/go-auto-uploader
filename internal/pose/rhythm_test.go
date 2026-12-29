package pose

import (
	"context"
	"encoding/binary"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// 120 BPM 测试脉冲，起点偏移 100ms。
func rhythmTestPCM() []byte {
	pcm := make([]byte, 8*rhythmRate*2)
	for i := range len(pcm) / 2 {
		if i%(rhythmRate/2) == rhythmRate/10 {
			binary.LittleEndian.PutUint16(pcm[i*2:], 24000)
		}
	}
	return pcm
}

func rhythmTestMotion(hz float64) []float64 {
	motion := make([]float64, 40)
	for i := 1; i < len(motion); i++ {
		motion[i] = 1 + math.Sin(2*math.Pi*hz*float64(i)/5+0.7)
	}
	return motion
}

func TestRhythmEvidence(t *testing.T) {
	pcm := rhythmTestPCM()
	for _, tc := range []struct {
		hz   float64
		sync bool
	}{{2, true}, {1, true}, {1.5, false}, {0, false}} {
		score, ok := rhythmScore(pcm, rhythmTestMotion(tc.hz)[1:])
		if !ok || score < 0 || score > 1 || math.IsNaN(score) || (score >= 0.5) != tc.sync {
			t.Errorf("hz=%.2f score=%.3f ok=%t", tc.hz, score, ok)
		}
	}
	if score, ok := rhythmScore(pcm[:rhythmRate*2], rhythmTestMotion(2)[1:]); score != 0 || ok {
		t.Fatalf("truncated input assigned %.3f, ok=%v", score, ok)
	}
	clear(pcm)
	if score, ok := rhythmScore(pcm, rhythmTestMotion(2)[1:]); score != 0 || ok {
		t.Fatalf("silent input assigned %.3f, ok=%v", score, ok)
	}
}

func TestSegmentRhythm(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg unavailable")
	}
	// 临时 WAV 前 8 秒静音，后 8 秒脉冲，验证 ffmpeg 只采集请求窗口。
	src := filepath.Join(t.TempDir(), "test pulse.wav")
	pcm := rhythmTestPCM()
	wav := make([]byte, 44+len(pcm)*2)
	copy(wav, "RIFF....WAVEfmt ")
	binary.LittleEndian.PutUint32(wav[4:], uint32(len(wav)-8))
	binary.LittleEndian.PutUint32(wav[16:], 16)
	binary.LittleEndian.PutUint16(wav[20:], 1)
	binary.LittleEndian.PutUint16(wav[22:], 1)
	binary.LittleEndian.PutUint32(wav[24:], rhythmRate)
	binary.LittleEndian.PutUint32(wav[28:], rhythmRate*2)
	binary.LittleEndian.PutUint16(wav[32:], 2)
	binary.LittleEndian.PutUint16(wav[34:], 16)
	copy(wav[36:], "data")
	binary.LittleEndian.PutUint32(wav[40:], uint32(len(wav)-44))
	copy(wav[44+len(pcm):], pcm)
	if err := os.WriteFile(src, wav, 0600); err != nil {
		t.Fatal(err)
	}
	motion := rhythmTestMotion(2)
	if score, ok := segmentRhythm(t.Context(), ffmpeg, src, 8, 8, motion); !ok || score < .5 {
		t.Fatalf("pulse score=%.3f ok=%t", score, ok)
	}
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	for _, tc := range []struct {
		ctx        context.Context
		start, dur int
	}{{t.Context(), 0, 8}, {t.Context(), 14, 8}, {t.Context(), 8, 3}, {cancelled, 8, 8}} {
		if score, ok := segmentRhythm(tc.ctx, ffmpeg, src, tc.start, tc.dur, motion); score != 0 || ok {
			t.Errorf("start=%d dur=%d score=%.3f ok=%t", tc.start, tc.dur, score, ok)
		}
	}
	// 无音轨的单帧 PGM 不应影响舞蹈判断。
	frame := filepath.Join(t.TempDir(), "frame.pgm")
	if err := os.WriteFile(frame, []byte("P5\n1 1\n255\n\x00"), 0600); err != nil {
		t.Fatal(err)
	}
	if score, ok := segmentRhythm(t.Context(), ffmpeg, frame, 0, 8, motion); score != 0 || ok {
		t.Fatalf("missing audio track assigned %.3f, ok=%v", score, ok)
	}
}
