package pose

import (
	"context"
	"math"
	"slices"
	"testing"
)

func scanTestSeconds(n int) []FrameFeatures {
	secs := make([]FrameFeatures, n)
	for i := range secs {
		// 等幅的连续动作没有相对画面运动峰值。
		secs[i] = FrameFeatures{Detected: true, VisRatio: .90, FaceFrac: .08, ExtH: .7, Aspect: .45 + .15*float64(i%2)}
	}
	return secs
}

func scanTestOptions() GateOptions {
	return GateOptions{VisMin: .7, FaceMax: .12, KeepRatio: .30, DetMin: .30, MinDuration: 15, HeadFrac: .50,
		Links: &ClipLinks{Duration: 60, MaxDuration: 180, MaxPerClip: 3}}
}

func TestScanContinuous(t *testing.T) {
	o := scanTestOptions()
	m := &HeadModel{InitLogodds: 2, layout: headLayoutCtx30}
	for _, n := range []int{15, 16, 17, 31, 60, 61} {
		candidates := scanCandidates(scanTestSeconds(n), m, o, false)
		if len(candidates) == 0 || candidates[0].span[0] != 0 || candidates[len(candidates)-1].span[1] != n {
			t.Fatalf("未覆盖片头片尾 %ds", n)
		}
	}
	for _, tc := range []struct {
		name string
		edit func(int, *FrameFeatures)
	}{
		{"still", func(_ int, f *FrameFeatures) { f.Aspect = .45 }},
		{"cut", func(i int, f *FrameFeatures) {
			f.Aspect = .45
			if i >= 20 {
				f.Aspect = .8
			}
		}},
		{"closeup", func(_ int, f *FrameFeatures) { f.FaceFrac = .2 }},
		{"empty", func(_ int, f *FrameFeatures) { f.Detected = false }},
		{"low visibility", func(_ int, f *FrameFeatures) { f.VisRatio = .4 }},
		{"missing frames", func(i int, f *FrameFeatures) { f.Detected = i%2 == 0 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			secs := scanTestSeconds(60)
			for i := range secs {
				tc.edit(i, &secs[i])
			}
			if got := scanCandidates(secs, m, o, true); len(got) > 0 {
				t.Fatal("不应生成动作候选")
			}
		})
	}
	if len(scanCandidates(scanTestSeconds(14), m, o, true)) > 0 {
		t.Fatal("绕过最短时长")
	}
	for _, pos := range []int{0, 8} {
		secs := scanTestSeconds(16)
		clear(secs[pos : pos+8])
		if len(scanCandidates(secs, m, o, true)) != 0 {
			t.Fatal("补留了半段无人画面")
		}
	}
}

func TestScanRescueRequiresCorroboration(t *testing.T) {
	o := scanTestOptions()
	m := &HeadModel{InitLogodds: math.Log(.40 / .60)}
	secs := scanTestSeconds(32)
	if len(scanCandidates(secs, m, o, false)) != 0 {
		t.Fatal("初筛有结果时不能放宽")
	}
	list := scanCandidates(secs, m, o, true)
	if len(list) == 0 || list[0].strongNeighbor {
		t.Fatal("低分邻窗不能互相当强证据")
	}
	for _, tc := range []struct {
		name       string
		ev         motionEvidence
		ok, accept bool
	}{
		{"decode fail", motionEvidence{score: .8}, false, false},
		{"music only", motionEvidence{beat: true}, true, false},
		{"weak", motionEvidence{score: .17}, true, false},
		{"coordinated", motionEvidence{score: .28}, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			n := 0
			keep, added := recoverDance(t.Context(), list, nil, nil, *o.Links, 1, func(ctx context.Context, start, duration int) (motionEvidence, bool) {
				n++
				if start < 0 || duration != 8 || start+duration > len(secs) {
					t.Fatal("复判窗口越界")
				}
				return tc.ev, tc.ok
			})
			if n != 1 || (len(keep) > 0) != tc.accept || added != len(keep) {
				t.Fatalf("checks %d result %v added %d", n, keep, added)
			}
		})
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got, n := recoverDance(ctx, list, nil, nil, *o.Links, 4, nil); n != 0 || len(got) > 0 {
		t.Fatal("取消后仍补留")
	}
	m.InitLogodds = math.Log(.55 / .45)
	list = scanCandidates(secs, m, o, true)
	got, _ := recoverDance(t.Context(), list, nil, nil, *o.Links, 1, func(context.Context, int, int) (motionEvidence, bool) {
		return motionEvidence{score: .17}, true
	})
	if len(list) == 0 || len(got) != 0 {
		t.Fatal("低强度动作且无节拍、无强邻窗时不能补留")
	}
}

func TestScanMerge(t *testing.T) {
	for _, tc := range []struct {
		name              string
		span              [2]int
		blocked, expected [][2]int
	}{
		{"extend", [2]int{20, 36}, nil, [][2]int{{8, 36}, {45, 60}}},
		{"duplicate", [2]int{9, 24}, nil, nil},
		{"hard reject", [2]int{20, 36}, [][2]int{{28, 31}}, nil},
		{"count limit", [2]int{26, 42}, nil, nil},
		{"length limit", [2]int{23, 47}, nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			kept := [][2]int{{8, 25}, {45, 60}}
			before := slices.Clone(kept)
			got, ok := mergeScanSpan(kept, tc.blocked, tc.span, ClipLinks{MaxDuration: 30, MaxPerClip: 2})
			if !slices.Equal(before, kept) || ok != (tc.expected != nil) || ok && !slices.Equal(got, tc.expected) || !ok && !slices.Equal(got, before) {
				t.Fatalf("got=%v added=%v", got, ok)
			}
		})
	}
}
