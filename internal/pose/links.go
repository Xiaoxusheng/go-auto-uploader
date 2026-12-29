package pose

// ClipLinks 仅含已核实为同场且时间相连的相邻录像。所有输出仍用当前原片的时间轴。
type ClipLinks struct {
	Prev, Next              string
	Duration, PrevDuration  int
	MaxDuration, MaxPerClip int
	// LoadScan 仅本机专版提供。缓存缺失时回退到逐秒抽帧，不能拿人工标签参与判定。
	LoadScan func(src string, seconds int) []FrameFeatures
}

// anchorProb 对齐完整 8 秒，额外要求可靠的人体可见度。只使用原模型分数，
// 不把补留或动态阈值改变的票用于下一次关联。
func anchorProb(m *HeadModel, secs []FrameFeatures, off int, o GateOptions) float64 {
	if m == nil || off < 0 || off+8 > len(secs) {
		return 0
	}
	visible := 0
	for i := off; i < off+8; i++ {
		if secs[i].Detected && GatePassWith(&secs[i], o) {
			visible++
		}
	}
	if float64(visible)/8 < max(.75, o.DetMin, o.KeepRatio) {
		return 0
	}
	return m.HeadProb(m.windowFeatures(secs, off))
}

func segmentAnchors(m *HeadModel, secs []FrameFeatures, o GateOptions) [2]float64 {
	return [2]float64{anchorProb(m, secs, 0, o), anchorProb(m, secs, len(secs)-8, o)}
}

// boundarySpan 计算本片需要补回的部分，最多 16 秒。已保留的区间不重复裁切，
// 在没有候选时也可以补回被原始最短时长截断的舞蹈开头或结尾。
func boundarySpan(kept, blocked [][2]int, links ClipLinks, minimum int, atStart bool) (span [2]int, replace int, ok bool) {
	dur := links.Duration
	if dur < 16 {
		return
	}
	replace = -1
	span = [2]int{0, 16}
	if !atStart {
		span = [2]int{dur - 16, dur}
	}
	if len(kept) > 0 {
		i := len(kept) - 1
		if atStart {
			i = 0
		}
		s := kept[i]
		if atStart && s[0] <= 16 {
			if s[0] <= 0 {
				return
			}
			span[1], replace = s[1], i
		} else if !atStart && s[1] >= dur-16 {
			if s[1] >= dur {
				return
			}
			span[0], replace = s[0], i
		}
	}
	n := span[1] - span[0]
	if n < minimum || links.MaxDuration > 0 && n > links.MaxDuration ||
		replace < 0 && links.MaxPerClip > 0 && len(kept) >= links.MaxPerClip {
		return
	}
	for _, b := range blocked {
		if b[0] < span[1] && b[1] > span[0] {
			return
		}
	}
	return span, replace, true
}

// 按真实先后顺序给 ctx30 补回边界前后文。邻片须有完整高分窗，
// 本片还需逐帧复判。需要补回超过 8 秒时，内侧窗也要独立通过。
func boundaryVote(m *HeadModel, current, neighbor []FrameFeatures, atStart bool, needed int, o GateOptions) (float64, bool) {
	if len(current) != 16 || len(neighbor) != 16 {
		return 0, false
	}
	left, right := current, neighbor
	edge, other, inner := 8, 16, 0
	if atStart {
		left, right = neighbor, current
		edge, other, inner = 16, 8, 24
	}
	seq := make([]FrameFeatures, 0, 32)
	seq = append(seq, left...)
	seq = append(seq, right...)
	if anchorProb(m, seq, other, o) < .70 || needed > 8 && anchorProb(m, seq, inner, o) < .50 {
		return 0, false
	}
	p := anchorProb(m, seq, edge, o)
	return p, p >= .30
}
