package pose

import (
	"context"
	"testing"
)

func TestAdaptiveThreshold(t *testing.T) {
	previous := .50
	for i := 0; i <= 100; i++ {
		ev := motionEvidence{score: float64(i) / 100}
		got := ev.danceThreshold(false)
		if got > previous || got < .30 || got > .50 || ev.danceThreshold(true) > got {
			t.Fatalf("score %.2f: threshold %.4f after %.4f", ev.score, got, previous)
		}
		previous = got
	}
	ev := motionEvidence{score: .20}
	if ev.confirms(.40, false) || !ev.confirms(.46, false) || !ev.confirms(.40, true) {
		t.Fatal("同一动作强度下，原始概率或相邻证据没有参与判定")
	}
	ev.beat = true
	if !ev.confirms(.40, false) {
		t.Fatal("同步节拍未参与判定")
	}
	if (motionEvidence{beat: true}).confirms(.49, true) {
		t.Fatal("静止时不应因邻片或音乐降低阈值")
	}
}

func TestAdaptiveTighten(t *testing.T) {
	s := motionSequence(0)
	for i := range s {
		s[i].VisRatio = .9
	}
	quiet, _, ok := windowMotion(s, GateOptions{VisMin: .7, FaceMax: .12})
	if !ok || !quiet.quiet || quiet.danceThreshold(false) != .56 || quiet.danceThreshold(true) != .5 {
		t.Fatal("仅清晰、静止的孤立窗可以提高门槛")
	}
	for _, tc := range []struct {
		name          string
		v             segmentVotes
		valid, reject bool
		checks        int
	}{
		{"isolated", segmentVotes{[]float64{.52, .1}, 1}, true, true, 1},
		{"unavailable", segmentVotes{[]float64{.52, .1}, 1}, false, false, 1},
		{"adjacent", segmentVotes{[]float64{.52, .71}, 2}, true, false, 0},
		{"high confidence", segmentVotes{[]float64{.56, .1}, 1}, true, false, 0},
		{"unchanged outcome", segmentVotes{[]float64{.52, .1, .7, .8}, 3}, true, false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reject, n := tightenSegment(t.Context(), [2]int{0, 8 * len(tc.v.probs)}, tc.v, .5, 2,
				func(context.Context, int, int) (motionEvidence, bool) { return quiet, tc.valid })
			if reject != tc.reject || n != tc.checks {
				t.Fatalf("reject=%v checks=%d", reject, n)
			}
		})
	}
}

func TestLinkBoundarySpan(t *testing.T) {
	links := ClipLinks{Duration: 60, MaxDuration: 45, MaxPerClip: 2}
	for _, tc := range []struct {
		name          string
		kept, blocked [][2]int
		first         bool
		want          [2]int
		replace       int
	}{
		{"start", nil, nil, true, [2]int{0, 16}, -1},
		{"end", nil, nil, false, [2]int{44, 60}, -1},
		{"extend left", [][2]int{{6, 30}}, nil, true, [2]int{0, 30}, 0},
		{"extend right", [][2]int{{2, 20}, {34, 55}}, nil, false, [2]int{34, 60}, 1},
		{"occupied", [][2]int{{0, 19}}, nil, true, [2]int{}, 0},
		{"blocked", nil, [][2]int{{44, 54}}, false, [2]int{}, 0},
		{"duration cap", [][2]int{{5, 48}}, nil, true, [2]int{}, 0},
		{"count cap", [][2]int{{17, 32}, {39, 59}}, nil, true, [2]int{}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, i, ok := boundarySpan(tc.kept, tc.blocked, links, 15, tc.first)
			if ok != (tc.want[1] > 0) || ok && (got != tc.want || i != tc.replace) {
				t.Fatalf("got=%v replace=%d ok=%t", got, i, ok)
			}
		})
	}
}

func TestLinkBoundaryVote(t *testing.T) {
	// 以可见度 0.85 分界的合成分类头，检验方向、窗序和硬门。
	m := &HeadModel{LearningRate: 1, Trees: []headTree{{
		Feature: []int{1, 1, 1}, Threshold: []float64{.85, 0, 0},
		ChildrenLeft: []int{1, -1, -1}, ChildrenRight: []int{2, -1, -1}, LeafValue: []float64{0, -10, 10},
	}}}
	o := GateOptions{VisMin: .7, FaceMax: .12}
	for _, first := range []bool{true, false} {
		current, neighbor := make([]FrameFeatures, 16), make([]FrameFeatures, 16)
		for i := range current {
			current[i] = FrameFeatures{Detected: true, VisRatio: .9, FaceFrac: .08}
			neighbor[i] = current[i]
		}
		if _, ok := boundaryVote(m, current, neighbor, first, 16, o); !ok {
			t.Fatal("强证据被拒")
		}
		if _, ok := boundaryVote(m, current, neighbor[:15], first, 8, o); ok {
			t.Fatal("截断的邻片被接受")
		}
		other := 0
		if first {
			other = 8
		}
		for i := other; i < other+8; i++ {
			neighbor[i].VisRatio = .8
		}
		if _, ok := boundaryVote(m, current, neighbor, first, 16, o); ok {
			t.Fatal("反向读取了相邻片段")
		}
		for i := other; i < other+8; i++ {
			neighbor[i] = current[i]
			neighbor[i].Detected = false
		}
		if _, ok := boundaryVote(m, current, neighbor, first, 16, o); ok {
			t.Fatal("无人的邻片被接受")
		}
	}
}
