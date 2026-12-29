package pose

import (
	"context"
	"testing"
)

func TestSelectiveJointReview(t *testing.T) {
	for _, tc := range []struct {
		name         string
		p, next      float64
		ev           motionEvidence
		fail, reject bool
	}{
		{"low isolated", .52, .1, motionEvidence{jointStill: true, score: .1}, false, true},
		{"higher isolated", .61, .1, motionEvidence{jointStill: true, score: .1}, false, true},
		{"clear dance", .70, .1, motionEvidence{jointStill: true, score: .1}, false, false},
		{"adjacent dance", .58, .6, motionEvidence{jointStill: true, score: .1}, false, false},
		{"follow beat", .53, .1, motionEvidence{jointStill: true, score: .1, beat: true}, false, false},
		{"strong motion", .61, .1, motionEvidence{jointStill: true, score: motionFloor}, false, false},
		{"missing evidence", .52, .1, motionEvidence{score: .1}, false, false},
		{"failed check", .63, .1, motionEvidence{jointStill: true, score: .1}, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			seg := [2]int{0, 16}
			v := segmentVotes{dance: 1, probs: []float64{tc.p, tc.next}}
			if tc.next >= .5 {
				v.dance++
			}
			calls := 0
			check := func(context.Context, int, int) (motionEvidence, bool) {
				calls++
				return tc.ev, !tc.fail
			}
			before := SecondarySnapshot()
			rejected, n := tightenSegment(t.Context(), seg, v, .5, 1, check)
			if !rejected {
				rejected, _ = checkHighVotes(t.Context(), seg, v, .5, 1-n, false, check)
			}
			after := SecondarySnapshot()
			if rejected != tc.reject || (after.JointFiltered > before.JointFiltered) != tc.reject || calls > 1 {
				t.Fatalf("rejected=%v calls=%d filtered=%d", rejected, calls, after.JointFiltered-before.JointFiltered)
			}
		})
	}
}

func TestJointReviewFlagAndCoverage(t *testing.T) {
	t.Setenv("UPLOADER_POSE_SECONDARY", "1")
	t.Setenv("UPLOADER_POSE_JOINTS", "0")
	frames := motionSequence(0)
	for i := range frames {
		frames[i].VisRatio = .95
		frames[i].FaceFrac = .03
	}
	o := GateOptions{VisMin: .7, FaceMax: .12, DetMin: .3, KeepRatio: .3}
	before := SecondarySnapshot()
	ev, _, ok := windowMotion(frames, o)
	if !ok || ev.jointStill || SecondarySnapshot().JointChecked != before.JointChecked {
		t.Fatal("关闭时应沿用原复判")
	}
	t.Setenv("UPLOADER_POSE_JOINTS", "1")
	if !SecondaryEnabled() {
		if jointReviewEnabled() {
			t.Fatal("无 CGO 不应启用复判")
		}
		return
	}
	ev, _, ok = windowMotion(frames, o)
	if !ok || !ev.jointStill || !SecondarySnapshot().JointEnabled || stableJoints(frames, true, motionFloor) {
		t.Fatal("静止全身可复判，原始动作达标时不可降票")
	}
	for i := range frames {
		frames[i].Kpts[kLKne].Conf = 0
	}
	ev, _, ok = windowMotion(frames, o)
	if !ok || ev.jointStill || SecondarySnapshot().JointUnclear != before.JointUnclear+1 {
		t.Fatal("腿部不清晰须沿用原判")
	}
	t.Setenv("UPLOADER_POSE_SECONDARY", "0")
	if SecondarySnapshot().JointEnabled {
		t.Fatal("必须跟随复判总开关")
	}
}
