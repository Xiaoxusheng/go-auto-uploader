package pose

import (
	"math"
	"slices"
)

// jointActivity 仅复用 5 fps 复判窗。全身角度可信时，才判断躯干和膝盖是否都近似静止。
// 遮挡、侧身重叠或窗口过短时，调用方应保留原判断。
func jointActivity(frames []FrameFeatures) (still, valid bool) {
	n := len(frames)
	if n != 39 && n != 40 {
		return false, false
	}
	var lean, twist, left, right jointTrace
	for i := range frames {
		f := &frames[i]
		if !f.Detected || !f.HasKpts {
			continue
		}
		ls, rs := f.Kpts[kLSho], f.Kpts[kRSho]
		lh, rh := f.Kpts[kLHip], f.Kpts[kRHip]
		if !jointVisible(ls) || !jointVisible(rs) || !jointVisible(lh) || !jointVisible(rh) {
			continue
		}
		x, y := (ls.X+rs.X-lh.X-rh.X)/2, (lh.Y+rh.Y-ls.Y-rs.Y)/2
		scale := math.Hypot(x, y)
		sx, hx := rs.X-ls.X, rh.X-lh.X
		// 肩、髋左右次序不一致或投影太窄时，肩胯夹角容易受定位误差支配。
		if scale <= 5 || sx*hx <= 0 || min(math.Abs(sx), math.Abs(hx)) < .1*scale {
			continue
		}
		lean.add(i, math.Atan2(x, y)*180/math.Pi)
		delta := math.Atan2(rs.Y-ls.Y, sx) - math.Atan2(rh.Y-lh.Y, hx)
		// 肩线与髋线无方向，夹角折到 [-90, 90)。
		twist.add(i, math.Mod(delta*180/math.Pi+450, 180)-90)
		left.addKnee(i, lh, f.Kpts[kLKne], f.Kpts[kLAnk], scale)
		right.addKnee(i, rh, f.Kpts[kRKne], f.Kpts[kRAnk], scale)
	}
	if !lean.complete(n, 85) || !twist.complete(n, 85) || !left.complete(n, 80) || !right.complete(n, 80) {
		return false, false
	}
	return lean.spread(n) < 5 && twist.spread(n) < 8 && left.spread(n) < 12 && right.spread(n) < 12, true
}

func jointVisible(p Landmark) bool {
	return p.Conf >= .4 && p.Conf <= 1 && math.Abs(p.X) < 1e6 && math.Abs(p.Y) < 1e6
}

type jointTrace struct {
	values [40]float64
	count  int
	end    int // 最后一个有效值的下一个位置
	gap    int
}

func (t *jointTrace) addKnee(i int, hip, knee, ankle Landmark, scale float64) {
	if !jointVisible(knee) || !jointVisible(ankle) {
		return
	}
	ax, ay := hip.X-knee.X, hip.Y-knee.Y
	bx, by := ankle.X-knee.X, ankle.Y-knee.Y
	if min(math.Hypot(ax, ay), math.Hypot(bx, by)) < .05*scale {
		return
	}
	t.add(i, math.Atan2(math.Abs(ax*by-ay*bx), ax*bx+ay*by)*180/math.Pi)
}

// 短缺口线性插值，两端延用最近的值。插值不计入可见帧数。
func (t *jointTrace) add(i int, v float64) {
	t.gap = max(t.gap, i-t.end)
	for j := t.end; j < i; j++ {
		if t.end == 0 {
			t.values[j] = v
		} else {
			prev := t.values[t.end-1]
			t.values[j] = prev + (v-prev)*float64(j-t.end+1)/float64(i-t.end+1)
		}
	}
	t.values[i] = v
	t.end = i + 1
	t.count++
}

func (t *jointTrace) complete(n, percent int) bool {
	if t.count*100 < n*percent || max(t.gap, n-t.end) > 3 {
		return false
	}
	for i := t.end; i < n; i++ {
		t.values[i] = t.values[t.end-1]
	}
	return true
}

// 先用 1:2:1 平滑，再计算 90% 和 10% 线性分位数之差，降低单帧抖动影响。
func (t *jointTrace) spread(n int) float64 {
	var smooth [40]float64
	for i := range n {
		smooth[i] = (t.values[max(0, i-1)] + 2*t.values[i] + t.values[min(i+1, n-1)]) / 4
	}
	slices.Sort(smooth[:n])
	quantile := func(q int) float64 {
		pos := (n - 1) * q
		i := pos / 10
		return smooth[i] + (smooth[i+1]-smooth[i])*float64(pos%10)/10
	}
	return quantile(9) - quantile(1)
}
