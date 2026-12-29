package pose

import (
	"context"
	"slices"
	"testing"
	"time"
)

func TestSecondaryVote(t *testing.T) {
	for _, tc := range []struct {
		name                    string
		probs                   []float64
		length, minimum, budget int
		motion                  float64
		beat, failed            bool
		wantStarts              []int
		want                    [2]int
	}{
		{name: "already passed", probs: []float64{.5, .31}, length: 16, budget: 2},
		{name: "too low", probs: []float64{.299, .1}, length: 16, budget: 2},
		{name: "cannot reach majority", probs: []float64{.4, .1, .1}, length: 24, budget: 2},
		{name: "budget exhausted", probs: []float64{.4, .4, .4}, length: 24, budget: 1},
		{name: "two confirmations", probs: []float64{.32, .48, .43}, length: 24, budget: 4, motion: .3, wantStarts: []int{18, 26}, want: [2]int{10, 34}},
		{name: "stop when impossible", probs: []float64{.32, .48, .43}, length: 24, budget: 4, motion: .01, wantStarts: []int{18}},
		{name: "two checks maximum", probs: []float64{.32, .48, .43, .6}, length: 32, budget: 4, motion: .01, wantStarts: []int{18, 26}},
		{name: "strong movement", probs: []float64{.3, .1}, length: 16, budget: 1, motion: .25, wantStarts: []int{10}, want: [2]int{10, 26}},
		{name: "music alone", probs: []float64{.48, .1}, length: 16, budget: 1, motion: .03, beat: true, wantStarts: []int{10}},
		{name: "beat with motion", probs: []float64{.48, .1}, length: 16, budget: 1, motion: .18, beat: true, wantStarts: []int{10}, want: [2]int{10, 26}},
		{name: "weak evidence", probs: []float64{.48, .1}, length: 16, budget: 1, motion: .18, wantStarts: []int{10}},
		{name: "unusable evidence", probs: []float64{.48, .1}, length: 16, budget: 1, motion: .9, failed: true, wantStarts: []int{10}},
		{name: "trim chat", probs: []float64{.1, .45, .9, .1}, length: 32, budget: 2, motion: .18, wantStarts: []int{18}, want: [2]int{18, 34}},
		{name: "short tail context", probs: []float64{.1, .1, .1, .85, .45}, length: 34, minimum: 15, budget: 2, motion: .2, wantStarts: []int{36}, want: [2]int{29, 44}},
		{name: "no double vote", probs: []float64{.1, .1, .1, .85, .45}, length: 34, minimum: 20, budget: 2, motion: .25},
		{name: "isolated tail", probs: []float64{.1, .44}, length: 15, budget: 1, motion: .8},
		{name: "minimum duration", probs: []float64{.42, .1}, length: 16, minimum: 20, budget: 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := segmentVotes{probs: tc.probs}
			for _, p := range v.probs {
				if p >= .5 {
					v.dance++
				}
			}
			var starts []int
			got, n := reviewSegment(t.Context(), [2]int{10, 10 + tc.length}, v, GateOptions{HeadFrac: .5, MinDuration: tc.minimum}, tc.budget,
				func(ctx context.Context, start, length int) (motionEvidence, bool) {
					if length != 8 || ctx.Err() != nil {
						t.Fatal("窗口长度或上下文无效")
					}
					starts = append(starts, start)
					return motionEvidence{score: tc.motion, beat: tc.beat}, !tc.failed
				})
			if got != tc.want || n != len(starts) || !slices.Equal(starts, tc.wantStarts) {
				t.Fatalf("span=%v checked=%d starts=%v", got, n, starts)
			}
		})
	}
}

func TestSecondaryTimeBudget(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	for i := 0; i < 2; i++ {
		span, n := reviewSegment(ctx, [2]int{0, 16}, segmentVotes{probs: []float64{.4, .1}}, GateOptions{HeadFrac: .5}, 1,
			func(context.Context, int, int) (motionEvidence, bool) {
				t.Fatal("剩余时间不足，不能启动复判")
				return motionEvidence{}, false
			})
		if n != 0 || span[1] != 0 {
			t.Fatal("超时改变了原判")
		}
		cancel()
	}
}

func TestSecondaryInsufficientFrames(t *testing.T) {
	if ev, _, ok := windowMotion(motionSequence(16), GateOptions{}); !ok || ev.supportsDance(true) {
		t.Fatal("单次动作不能靠邻窗补票")
	}
	fr := motionSequence(40)
	for i := 0; i < 21; i++ {
		fr[i].Detected = false
	}
	if _, _, ok := windowMotion(fr, GateOptions{}); ok {
		t.Fatal("缺失帧不能给运动加分")
	}
}
