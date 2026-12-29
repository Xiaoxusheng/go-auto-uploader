package pose

import (
	"context"
	"crypto/sha256"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func TestFocusProfileMatching(t *testing.T) {
	const name = "sample_a"
	key := fmt.Sprintf("%x", sha256.Sum256([]byte(name)))
	profiles := readFocusProfiles(strings.NewReader(fmt.Sprintf("[%q,%q]", key, key)))
	path := filepath.Join("downloads", name, "2026-12-29", name+"_2026-12-29_10-00-00_000.ts")
	if len(profiles) != 1 || !focusSource(path, profiles) || focusSource(strings.Replace(path, name, "other", 1), profiles) {
		t.Fatal("名单须同时匹配主播和文件前缀")
	}
	for _, v := range []string{"", "[123]", `["bad"]`, strings.Repeat(" ", 65537) + "[]"} {
		if got := readFocusProfiles(strings.NewReader(v)); got != nil {
			t.Fatal("无效名单须回退")
		}
	}
}

func TestFocusHighVotes(t *testing.T) {
	for _, tc := range []struct {
		name                         string
		motion, n, budget, wantCalls int
		near, profile, fail, reject  bool
	}{
		{"active near", 40, 1, 2, 1, true, true, false, false},
		{"short movement", 6, 1, 2, 1, true, true, false, false},
		{"stationary", 0, 1, 2, 1, false, false, false, true},
		{"two positive", 0, 2, 2, 1, false, false, false, false},
		{"near", 0, 2, 2, 2, true, false, false, true},
		{"calibrated", 0, 2, 2, 2, false, true, false, true},
		{"missing", 0, 1, 2, 1, true, true, true, false},
		{"insufficient budget", 0, 2, 1, 0, true, true, false, false},
		{"long dance", 0, 6, 2, 0, true, true, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := motionSequence(tc.motion)
			for i := range f {
				f[i].VisRatio, f[i].FaceFrac, f[i].ExtH = .95, .04, .65
				if tc.near {
					f[i].FaceFrac, f[i].ExtH = .08, .4
				}
			}
			v := segmentVotes{dance: tc.n}
			for i := 0; i < tc.n; i++ {
				v.probs = append(v.probs, .82)
			}
			calls := 0
			got, n := checkHighVotes(t.Context(), [2]int{8, 8 + tc.n*8}, v, .5, tc.budget, tc.profile, func(ctx context.Context, at, dur int) (motionEvidence, bool) {
				if at != 8+calls*8 || dur != 8 {
					t.Fatal("复查越界")
				}
				calls++
				ev, _, ok := windowMotion(f, GateOptions{VisMin: .60, FaceMax: .12, DetMin: .3, KeepRatio: .3})
				return ev, ok && !tc.fail
			})
			if got != tc.reject || n != tc.wantCalls || calls != n {
				t.Fatalf("reject=%t checks=%d want=%d", got, n, tc.wantCalls)
			}
		})
	}
}

func TestFocusSkipIncomplete(t *testing.T) {
	v := segmentVotes{probs: []float64{.9}, dance: 1}
	if r, n := checkHighVotes(t.Context(), [2]int{0, 7}, v, .5, 1, true, nil); r || n != 0 {
		t.Fatal("短尾窗不改票")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if r, n := checkHighVotes(ctx, [2]int{0, 8}, v, .5, 1, true, nil); r || n != 0 {
		t.Fatal("取消后不改票")
	}
}
