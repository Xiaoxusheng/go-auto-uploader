package pose

import (
	"context"
	"math"
	"slices"
	"testing"
	"time"
)

func TestBridgeSegments(t *testing.T) {
	const (
		missingGate = iota + 1
		weakSecond
		cancelFirst
		cancelLast
	)
	for _, tc := range []struct {
		name               string
		gap, limit, budget int
		bad                int
		wantStarts         []int
		join               bool
	}{
		{"short centered", 1, 0, 1, 0, []int{17}, true},
		{"exact window", 8, 48, 1, 0, []int{20}, true},
		{"merge gap 20 minus both pads", 10, 50, 2, 0, []int{20, 22}, true},
		{"full coverage", 16, 0, 2, 0, []int{20, 28}, true},
		{"gap too long", 17, 0, 2, 0, nil, false},
		{"overlap", -1, 0, 2, 0, nil, false},
		{"touching", 0, 0, 2, 0, nil, false},
		{"over maximum", 10, 49, 2, 0, nil, false},
		{"insufficient budget", 10, 0, 1, 0, nil, false},
		{"missing hard gate", 10, 0, 2, missingGate, []int{20}, false},
		{"weak second window", 10, 0, 2, weakSecond, []int{20, 22}, false},
		{"cancel first window", 10, 0, 2, cancelFirst, []int{20}, false},
		{"cancel last window", 10, 0, 2, cancelLast, []int{20, 22}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			kept := [][2]int{{0, 20}, {20 + tc.gap, 40 + tc.gap}}
			original := slices.Clone(kept)
			edges := map[[2]int][2]float64{kept[0]: {0, .7}, kept[1]: {.7, 0}}
			var starts []int
			got, n := bridgeSegments(ctx, kept, edges, tc.limit, tc.budget, func(child context.Context, start, dur int) (motionEvidence, bool) {
				if _, ok := child.Deadline(); !ok || child.Err() != nil || dur != 8 {
					t.Fatal("复查窗时限或长度异常")
				}
				starts = append(starts, start)
				if tc.bad == cancelFirst || tc.bad == cancelLast && len(starts) == 2 {
					cancel()
				}
				if tc.bad == weakSecond && len(starts) == 2 {
					return motionEvidence{beat: true}, true
				}
				return motionEvidence{score: motionStrong}, tc.bad != missingGate
			})
			want := original
			if tc.join {
				want = [][2]int{{0, 40 + tc.gap}}
			}
			if !slices.Equal(got, want) || !slices.Equal(kept, original) || !slices.Equal(starts, tc.wantStarts) || n != len(starts) {
				t.Fatalf("got=%v input=%v checked=%d starts=%v", got, kept, n, starts)
			}
		})
	}
}

func TestBridgeNeedsBothAnchors(t *testing.T) {
	kept := [][2]int{{0, 20}, {30, 50}}
	check := func(context.Context, int, int) (motionEvidence, bool) {
		t.Fatal("缺少有效锚点或剩余时间不足时仍然复查")
		return motionEvidence{}, false
	}
	for _, p := range [][2]float64{{.69, 1}, {.95, .6}, {0, 1}, {math.NaN(), 1}, {1, 1.2}} {
		edges := map[[2]int][2]float64{kept[0]: {1, p[0]}, kept[1]: {p[1], 1}}
		if p[0] == 0 {
			delete(edges, kept[0])
		}
		if got, n := bridgeSegments(t.Context(), kept, edges, 0, 2, check); n != 0 || !slices.Equal(got, kept) {
			t.Fatalf("edges=%v got=%v checked=%d", edges, got, n)
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), reviewTimeout()+time.Second)
	defer cancel()
	edges := map[[2]int][2]float64{kept[0]: {1, 1}, kept[1]: {1, 1}}
	if got, n := bridgeSegments(ctx, kept, edges, 0, 2, check); n != 0 || !slices.Equal(got, kept) {
		t.Fatal("没有为两次复查保留足够时间")
	}
}

func TestBridgeNoChaining(t *testing.T) {
	kept := [][2]int{{0, 20}, {30, 50}, {60, 80}, {90, 110}, {120, 140}}
	edges := make(map[[2]int][2]float64)
	for _, sg := range kept {
		edges[sg] = [2]float64{1, 1}
	}
	var starts []int
	got, n := bridgeSegments(t.Context(), kept, edges, 0, 5, func(_ context.Context, start, _ int) (motionEvidence, bool) {
		starts = append(starts, start)
		return motionEvidence{score: motionFloor}, true
	})
	if !slices.Equal(got, [][2]int{{0, 50}, {60, 110}, {120, 140}}) || n != 4 || !slices.Equal(starts, []int{20, 22, 80, 82}) {
		t.Fatalf("got=%v checked=%d starts=%v", got, n, starts)
	}
}
