package pose

import (
	"context"
	"math"
	"slices"
	"sort"
)

// 每 4 秒检查一个 8 秒窗，保留整片的前后文。初筛只看相对运动峰值，
// 这里看人体宽高的绝对变化，整片都在跳舞时也能产生候选。
type scanWindow struct {
	start   int
	prob    float64
	changes int
}

func scoreScanWindow(secs []FrameFeatures, start int, m *HeadModel, o GateOptions) scanWindow {
	w := scanWindow{start: start}
	visible := 0
	var prev *FrameFeatures
	for i := start; i < start+8; i++ {
		f := &secs[i]
		if !f.Detected || f.VisRatio < o.VisMin || f.FaceFrac > o.FaceMax {
			prev = nil
			continue
		}
		visible++
		// ExtH 为躯干和四肢包围框的相对高度，乘宽高比得到同单位的宽度。
		if prev != nil && math.Hypot(f.ExtH-prev.ExtH, f.ExtH*f.Aspect-prev.ExtH*prev.Aspect) >= .035 {
			w.changes++
		}
		prev = f
	}
	if float64(visible)/8 >= max(.5, o.KeepRatio, o.DetMin) && w.changes >= 2 {
		w.prob = m.HeadProb(m.windowFeatures(secs, start))
	} else {
		w.changes = 0
	}
	return w
}

type scanCandidate struct {
	span           [2]int
	probe          scanWindow
	priority       float64
	strongNeighbor bool
}

func scanCandidates(secs []FrameFeatures, model *HeadModel, o GateOptions, rescue bool) []scanCandidate {
	// 每次先确认约 16 秒，长舞段由连续通过的短段拼接。尾部也要覆盖到最后一秒。
	width := max(16, o.MinDuration)
	if o.Links.MaxDuration > 0 {
		width = min(width, o.Links.MaxDuration)
	}
	width = min(width, len(secs))
	if model == nil || width < max(12, o.MinDuration) {
		return nil
	}
	cache := make(map[int]scanWindow, len(secs)/4+1)
	var out []scanCandidate
	for start := 0; ; start = min(start+4, len(secs)-width) {
		end := start + width
		c := scanCandidate{span: [2]int{start, end}}
		total, good, changes := 0, 0, 0
		strong := 0
		endsActive := true
		sum := 0.0
		for at := start; ; at = min(at+4, end-8) {
			w, found := cache[at]
			if !found {
				w = scoreScanWindow(secs, at, model, o)
				cache[at] = w
			}
			// 相邻两窗重叠 4 秒，不能仅凭前半段的动作带入后半段空镜或静止画面。
			if (at == start || at == end-8) && w.changes < 2 {
				endsActive = false
				break
			}
			total++
			if w.prob >= .30 && w.prob <= 1 {
				if w.prob >= .70 {
					strong++
				}
				good++
				changes += w.changes
				sum += w.prob
				if w.prob+.04*float64(w.changes) > c.probe.prob+.04*float64(c.probe.changes) {
					c.probe = w
				}
			}
			if at == end-8 {
				break
			}
		}
		// 至少两窗且多数持续。初筛完全为空时，允许较弱概率配合多次几何变化
		// 进入第二次检查，最终仍须 5 fps 多关节运动通过，不能直接补票。
		if endsActive && good >= 2 && good*3 >= total*2 && float64(good)/float64(total) >= o.HeadFrac &&
			(sum/float64(good) >= .5 || rescue && changes >= 3*good) {
			c.priority = (sum + .04*float64(changes)) / float64(total)
			if c.probe.prob >= .70 {
				strong--
			}
			c.strongNeighbor = strong > 0
			out = append(out, c)
		}
		if end == len(secs) {
			break
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].priority > out[j].priority })
	return out
}

// 只扩充已保留的段，不覆盖被硬门明确排除的部分，不跨空白区拼接。
func mergeScanSpan(kept, blocked [][2]int, span [2]int, limits ClipLinks) ([][2]int, bool) {
	for _, b := range blocked {
		if b[0] < span[1] && span[0] < b[1] {
			return kept, false
		}
	}
	first := sort.Search(len(kept), func(i int) bool { return kept[i][1] >= span[0] })
	last := first
	for last < len(kept) && kept[last][0] <= span[1] {
		if kept[last][0] <= span[0] && kept[last][1] >= span[1] {
			return kept, false
		}
		span = [2]int{min(span[0], kept[last][0]), max(span[1], kept[last][1])}
		last++
	}
	if limits.MaxDuration > 0 && span[1]-span[0] > limits.MaxDuration ||
		limits.MaxPerClip > 0 && len(kept)-(last-first)+1 > limits.MaxPerClip {
		return kept, false
	}
	return slices.Replace(slices.Clone(kept), first, last, span), true
}

func recoverDance(ctx context.Context, candidates []scanCandidate, kept, blocked [][2]int, limits ClipLinks, budget int, check windowCheck) ([][2]int, int) {
	checked := make([]int, 0, budget)
	added := 0
	for _, c := range candidates {
		if len(checked) >= budget || !canReview(ctx) {
			break
		}
		next, changed := mergeScanSpan(kept, blocked, c.span, limits)
		if !changed {
			continue
		}
		at := c.probe.start
		// 不用已保留或刚检查过的运动替旁边的聊天背书。
		if slices.ContainsFunc(kept, func(s [2]int) bool { return min(s[1], at+8)-max(s[0], at) > 4 }) ||
			slices.ContainsFunc(checked, func(start int) bool { return start > at-8 && start < at+8 }) {
			continue
		}
		checked = append(checked, at)
		ev, ok := check.inspect(ctx, at, 8)
		if !ok || ev.score < motionFloor || !ev.confirms(c.probe.prob, c.strongNeighbor) {
			continue
		}
		kept = next
		added++
	}
	return kept, added
}
