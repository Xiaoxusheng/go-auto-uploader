package pose

import (
	"math"
	"testing"
)

func motionSequence(danceFrames int) []FrameFeatures {
	frames := make([]FrameFeatures, 40)
	for i := range frames {
		f := &frames[i]
		f.Detected, f.HasKpts = true, true
		phase := float64(i) * math.Pi * 2 / 5
		sway, step := 0.0, 0.0
		if i < danceFrames {
			sway, step = 16*math.Sin(phase), 22*math.Cos(phase)
		}
		for j := 0; j < 2; j++ {
			side := float64(j*2 - 1)
			x := 160 + side*30
			f.Kpts[kLSho+j] = Landmark{x + sway, 110, .95}
			f.Kpts[kLHip+j] = Landmark{x, 210, .95}
			f.Kpts[kLElb+j] = Landmark{x + sway + side*step, 145, .95}
			f.Kpts[kLWri+j] = Landmark{x + sway + side*2*step, 160 + side*sway, .95}
			f.Kpts[kLKne+j] = Landmark{x - sway, 285 + side*step, .95}
			f.Kpts[kLAnk+j] = Landmark{x - step, 350, .95}
		}
	}
	return frames
}

func TestMeasureMotion(t *testing.T) {
	for _, tc := range []struct {
		name        string
		danceFrames int
		lo, hi      float64
	}{
		{"sustained", 40, .65, 1},
		{"brief", 6, 0, .16},
		{"wave", 0, 0, 0},
		{"still", 0, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			frames := motionSequence(tc.danceFrames)
			if tc.name == "wave" {
				for i := range frames {
					frames[i].Kpts[kLWri].X += 60 * math.Sin(float64(i))
					frames[i].Kpts[kLElb].Y += 35 * math.Cos(float64(i))
				}
			}
			score, env, ok := measureMotion(frames)
			if !ok || !(score >= tc.lo && score <= tc.hi) || len(env) != len(frames) || env[0] != 0 {
				t.Fatalf("score=%.3f ok=%v envelope=%v", score, ok, env)
			}
			for i := range frames {
				for j := range frames[i].Kpts {
					p := &frames[i].Kpts[j]
					zoom := 1 + .3*math.Sin(float64(i))
					p.X = p.X*zoom + float64(i*20)
					p.Y = p.Y*zoom + float64(i*5)
				}
			}
			s, shifted, ok := measureMotion(frames)
			if !ok || math.Abs(s-score) > 1e-9 {
				t.Fatalf("镜头平移缩放后分数 %.3f，原分数 %.3f", s, score)
			}
			for i, v := range shifted {
				if !(v >= 0 && v <= 1) || math.Abs(v-env[i]) > 1e-9 {
					t.Errorf("第 %d 帧强度 %.3f，原强度 %.3f", i, v, env[i])
				}
			}
		})
	}
}

func TestMeasureMotionMissing(t *testing.T) {
	frames := motionSequence(40)
	if _, _, ok := measureMotion(frames[:14]); ok {
		t.Fatal("短窗不应给出判断")
	}
	frames[8].Detected = false
	frames[12].HasKpts = false
	frames[17].Kpts[kLSho].X = math.NaN()
	_, env, ok := measureMotion(frames)
	if !ok || env[8]+env[9]+env[12]+env[13]+env[17]+env[18] != 0 {
		t.Fatalf("少量缺帧应保留时间轴且不跨越补算，ok=%v envelope=%v", ok, env)
	}
	for i := range frames {
		frames[i].Kpts[kLHip].Conf = .1
	}
	if score, _, ok := measureMotion(frames); ok || score != 0 {
		t.Fatal("关键点置信度不足时应回退")
	}
}

func TestMeasureMotionPartialView(t *testing.T) {
	frames := motionSequence(40)
	full, _, _ := measureMotion(frames)
	for i := range frames {
		for j := kLKne; j <= kRAnk; j++ {
			frames[i].Kpts[j].Conf = .1
		}
	}
	if upper, _, ok := measureMotion(frames); !ok || !(upper > 0 && upper < full) {
		t.Fatalf("缺失腿部时应保留较弱的肩髋和手臂配合证据，upper=%v full=%v ok=%v", upper, full, ok)
	}
	for i := range frames {
		for j := kLElb; j <= kRWri; j++ {
			frames[i].Kpts[j].Conf = .1
		}
	}
	if _, _, ok := measureMotion(frames); ok {
		t.Fatal("只剩躯干时应回退")
	}
}
