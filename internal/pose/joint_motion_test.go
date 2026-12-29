package pose

import (
	"math"
	"testing"
)

func TestJointActivity(t *testing.T) {
	for _, tc := range []struct {
		name  string
		edit  func(*FrameFeatures, float64)
		still bool
	}{
		{"hands only", func(f *FrameFeatures, d float64) {
			f.Kpts[kRWri].X += 40 * d
			f.Kpts[kLElb].Y -= 20 * d
		}, true},
		{"lean", func(f *FrameFeatures, d float64) {
			f.Kpts[kLSho].X += 12 * d
			f.Kpts[kRSho].X += 12 * d
		}, false},
		{"shoulder twist", func(f *FrameFeatures, d float64) {
			f.Kpts[kLSho].Y += 8 * d
			f.Kpts[kRSho].Y -= 8 * d
		}, false},
		{"hip twist", func(f *FrameFeatures, d float64) {
			f.Kpts[kLHip].Y += 8 * d
			f.Kpts[kRHip].Y -= 8 * d
		}, false},
		{"left flexion", func(f *FrameFeatures, d float64) { f.Kpts[kLKne].X += 20 * (1 + d) }, false},
		{"right flexion", func(f *FrameFeatures, d float64) { f.Kpts[kRKne].X += 20 * (1 + d) }, false},
		{"mirror seam", func(f *FrameFeatures, d float64) {
			f.Kpts[kLSho].Y += d
			for i := range f.Kpts {
				f.Kpts[i].X = 320 - f.Kpts[i].X
			}
		}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			frames := motionSequence(0)
			for i := range frames {
				tc.edit(&frames[i], math.Sin(float64(i)*math.Pi/5))
			}
			for _, scaled := range []bool{false, true} {
				if scaled {
					for i := range frames {
						zoom := 1 + .4*math.Cos(float64(i))
						for j := range frames[i].Kpts {
							p := &frames[i].Kpts[j]
							p.X = p.X*zoom + float64(i)*4
							p.Y = p.Y*zoom + float64(i)*2
						}
					}
				}
				for _, n := range []int{39, 40} {
					still, valid := jointActivity(frames[:n])
					if !valid || still != tc.still {
						t.Fatalf("n=%d scaled=%v still=%v valid=%v", n, scaled, still, valid)
					}
				}
			}
		})
	}
}

func TestJointActivityInvalid(t *testing.T) {
	for _, n := range []int{0, 20, 38, 41} {
		if still, valid := jointActivity(make([]FrameFeatures, n)); still || valid {
			t.Fatalf("错误接受 %d 帧", n)
		}
	}
	for _, tc := range []struct {
		name string
		edit func(*FrameFeatures)
	}{
		{"undetected", func(f *FrameFeatures) { f.Detected = false }},
		{"no landmarks", func(f *FrameFeatures) { f.HasKpts = false }},
		{"weak knee", func(f *FrameFeatures) { f.Kpts[kLKne].Conf = .39 }},
		{"invalid ankle", func(f *FrameFeatures) { f.Kpts[kRAnk].X = math.NaN() }},
		{"invalid hip", func(f *FrameFeatures) { f.Kpts[kRHip].Y = math.Inf(1) }},
		{"invalid shoulder", func(f *FrameFeatures) { f.Kpts[kRSho].Conf = math.NaN() }},
		{"side", func(f *FrameFeatures) { f.Kpts[kLHip].X = f.Kpts[kRHip].X - 1 }},
		{"crossed", func(f *FrameFeatures) { f.Kpts[kLSho].X = f.Kpts[kRSho].X + 30 }},
		{"short torso", func(f *FrameFeatures) { f.Kpts[kLSho].Y = 205; f.Kpts[kRSho].Y = 205 }},
		{"collapsed thigh", func(f *FrameFeatures) { f.Kpts[kRKne] = f.Kpts[kRHip] }},
		{"collapsed calf", func(f *FrameFeatures) { f.Kpts[kLAnk] = f.Kpts[kLKne] }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			frames := motionSequence(0)
			for i := range frames {
				tc.edit(&frames[i])
			}
			if still, valid := jointActivity(frames); still || valid {
				t.Fatalf("still=%v valid=%v", still, valid)
			}
		})
	}
}

func TestJointActivityGaps(t *testing.T) {
	for _, tc := range []struct {
		name    string
		key     int
		missing []int
		valid   bool
	}{
		{"short gaps", kLSho, []int{0, 1, 2, 37, 38, 39}, true},
		{"three internal", kRKne, []int{8, 9, 10}, true},
		{"leading", kRHip, []int{0, 1, 2, 3}, false},
		{"trailing", kLAnk, []int{36, 37, 38, 39}, false},
		{"internal", kRKne, []int{8, 9, 10, 11}, false},
		{"torso coverage", kLSho, []int{1, 3, 5, 7, 9, 11, 13}, false},
		{"knee boundary", kLKne, []int{1, 3, 5, 7, 9, 11, 13, 15}, true},
		{"knee coverage", kLKne, []int{1, 3, 5, 7, 9, 11, 13, 15, 17}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			frames := motionSequence(0)
			for _, i := range tc.missing {
				frames[i].Kpts[tc.key].Conf = 0
			}
			still, valid := jointActivity(frames)
			if still != tc.valid || valid != tc.valid {
				t.Fatalf("still=%v valid=%v", still, valid)
			}
		})
	}
}

func TestJointActivityTrace(t *testing.T) {
	var trace jointTrace
	trace.add(1, 3)
	trace.add(4, 12)
	if !trace.complete(6, 30) {
		t.Fatal("缺帧率边界")
	}
	for i, want := range []float64{3, 3, 6, 9, 12, 12} {
		if trace.values[i] != want {
			t.Fatalf("第 %d 帧插值 %v", i, trace.values[i])
		}
	}
	// 平滑后为 [3,3.75,6,9,11.25,12]。
	if got := trace.spread(6); got != 8.25 {
		t.Fatalf("分位差 %v", got)
	}
	for i := range trace.values {
		if i < 20 {
			trace.values[i] = 0
		} else {
			trace.values[i] = 5
		}
	}
	if got := trace.spread(40); got != 5 {
		t.Fatalf("临界幅度 %v", got)
	}
}

func BenchmarkJointActivity(b *testing.B) {
	frames := motionSequence(0)
	b.ReportAllocs()
	for b.Loop() {
		still, valid := jointActivity(frames)
		if !still || !valid {
			b.Fatal("静止窗未通过")
		}
	}
}
