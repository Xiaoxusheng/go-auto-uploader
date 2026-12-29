package pose

import "math"

// measureMotion 只用于 5fps 二次判定。逐帧强度保留原时间轴供节拍对齐，
// 缺帧不跨越补算。分数反映整窗持续的多部位运动量，不是舞蹈概率。
func measureMotion(frames []FrameFeatures) (score float64, envelope []float64, ok bool) {
	envelope = make([]float64, len(frames))
	if len(frames) < 15 { // 少于 3 秒无法判断持续性
		return 0, envelope, false
	}
	valid := 0
	prev := motionJoints(&frames[0])
	for i := 1; i < len(frames); i++ {
		cur := motionJoints(&frames[i])
		if v, usable := motionStep(&prev, &cur); usable {
			envelope[i] = v
			score += v
			valid++
		}
		prev = cur
	}
	if valid*3 < (len(frames)-1)*2 {
		return 0, envelope, false
	}
	return score / float64(len(frames)-1), envelope, true
}

func motionStep(prev, cur *[17]Landmark) (float64, bool) {
	// 每 0.2 秒相对位移，单位为躯干长。先滤除定位微抖，
	// 再限制单个点的贡献，避免一次甩手或镜头切换支配整窗。
	strength := func(first, last int, noise, full float64) (float64, int) {
		sum, n := 0.0, 0
		for j := first; j <= last; j++ {
			a, b := prev[j], cur[j]
			if a.Conf == 0 || b.Conf == 0 {
				continue
			}
			d := math.Hypot(b.X-a.X, b.Y-a.Y)
			sum += min(1, max(0, (d-noise)/(full-noise)))
			n++
		}
		return sum / float64(max(1, n)), n
	}
	arms, na := strength(kLElb, kRWri, .06, .28)
	if na < 2 {
		return 0, false
	}
	trunk, _ := strength(kLSho, kRSho, .03, .13)
	legs, nl := strength(kLKne, kRAnk, .04, .17)
	if nl < 2 {
		return math.Sqrt(.6 * trunk * arms), true
	}
	// 独立挥手不能加分。仅有下肢与躯干配合时也保留部分证据。
	body := .55*trunk + .45*legs
	return math.Sqrt(body * (.8*arms + .2*min(trunk, legs))), true
}

// 肩、腿相对髋中点，手臂相对肩中点，消除镜头平移与整体缩放。
func motionJoints(f *FrameFeatures) (joints [17]Landmark) {
	if !f.Detected || !f.HasKpts {
		return joints
	}
	reliable := func(p Landmark) bool {
		return p.Conf >= .4 && math.Abs(p.X) < 1e6 && math.Abs(p.Y) < 1e6
	}
	ls, rs := f.Kpts[kLSho], f.Kpts[kRSho]
	lh, rh := f.Kpts[kLHip], f.Kpts[kRHip]
	if !reliable(ls) || !reliable(rs) || !reliable(lh) || !reliable(rh) {
		return joints
	}
	sx, sy := (ls.X+rs.X)/2, (ls.Y+rs.Y)/2
	hx, hy := (lh.X+rh.X)/2, (lh.Y+rh.Y)/2
	scale := math.Hypot(sx-hx, sy-hy)
	if scale < 5 {
		return joints
	}
	for i := kLSho; i <= kRAnk; i++ {
		p := f.Kpts[i]
		if !reliable(p) {
			continue
		}
		x, y := hx, hy
		if i >= kLElb && i <= kRWri {
			x, y = sx, sy
		}
		joints[i] = Landmark{X: (p.X - x) / scale, Y: (p.Y - y) / scale, Conf: p.Conf}
	}
	return joints
}
