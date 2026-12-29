package pose

// head_eval.go 学习型门头（GBDT 树集成）的纯 Go 求值器 + 窗特征构建。
//
// 用途：姿态门段级投票（开封 #7，见 _diag/train/UNSEAL7_20260927.md 与
// docs/highlight-spatial-de.md §30-§32）。头为 sklearn GradientBoostingClassifier
// 导出的树集成 JSON（_diag/train/gate_head/gate_head_v2_trees.json，v2 飞轮头：
// gold_review 15665 窗 / gesture 763 窗跨 8 主播训练）。
//
// 纯 Go 实现的理由：CGO 与非 CGO 两种构建行为必须一致（ONNX 头会使非 CGO 构建的
// 门行为分叉）；树求值 200 棵 × 深度 3，成本可忽略。
//
// ⚠️ 口径红线：HeadFeatures 的特征序与统计口径必须与训练端
// _diag/train/audio_probe/learned_gate_probe.py 的 window_feats 逐字一致，
// 有 parity 单测（golden 200 样本须与 sklearn 概率一致到 1e-9）锁死。

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"slices"
	"sort"
)

type headLayout int

const (
	headLayout18d headLayout = iota
	headLayoutCtx30
	headLayoutKpt12
	headLayout18dKpt12
	headLayoutCtxKpt12
)

var (
	head18Names = []string{
		"det_rate", "vis_mean", "face_mean", "ext_mean", "aspect_mean",
		"vis_std", "vis_min", "vis_max", "face_std", "face_min", "face_max",
		"ext_std", "ext_min", "ext_max", "aspect_std", "aspect_min", "aspect_max", "has_det",
	}
	headCtx12Names = []string{
		"prev_det_rate", "prev_vis_mean", "prev_face_mean", "prev_ext_mean", "prev_aspect_mean", "prev_has_det",
		"next_det_rate", "next_vis_mean", "next_face_mean", "next_ext_mean", "next_aspect_mean", "next_has_det",
	}
	headKpt12Names = []string{
		"kpt_wri_rel_spd_mean", "kpt_elb_rel_spd_mean", "kpt_hip_std_y", "kpt_sho_std_y",
		"kpt_torso_len_cv", "kpt_hip_spd_mean", "kpt_knee_rel_spd_mean", "kpt_hip_std_x",
		"kpt_sho_rot_spd", "kpt_sho_w_over_torso", "kpt_leg_vis", "kpt_lower_vs_upper_ratio",
	}
)

func resolveHeadLayout(features []string) (headLayout, error) {
	if len(features) > 0 && len(features) <= len(head18Names) && slices.Equal(features, head18Names[:len(features)]) {
		return headLayout18d, nil
	}
	if slices.Equal(features, append(slices.Clone(head18Names), headCtx12Names...)) {
		return headLayoutCtx30, nil
	}
	if slices.Equal(features, headKpt12Names) {
		return headLayoutKpt12, nil
	}
	if slices.Equal(features, append(slices.Clone(head18Names), headKpt12Names...)) {
		return headLayout18dKpt12, nil
	}
	all := make([]string, 0, len(head18Names)+len(headCtx12Names)+len(headKpt12Names))
	all = append(all, head18Names...)
	all = append(all, headCtx12Names...)
	all = append(all, headKpt12Names...)
	if slices.Equal(features, all) {
		return headLayoutCtxKpt12, nil
	}
	return headLayout18d, fmt.Errorf("pose: 不支持的门头特征布局（%d 维）", len(features))
}

// HeadModel 学习型门头。
type HeadModel struct {
	Version      string     `json:"version"`
	Features     []string   `json:"features"`
	LearningRate float64    `json:"learning_rate"`
	InitLogodds  float64    `json:"init_logodds"`
	Trees        []headTree `json:"trees"`
	TrainSet     string     `json:"train_set"`

	layout headLayout
}

type headTree struct {
	Feature       []int     `json:"feature"`
	Threshold     []float64 `json:"threshold"`
	ChildrenLeft  []int     `json:"children_left"`
	ChildrenRight []int     `json:"children_right"`
	LeafValue     []float64 `json:"leaf_value"`
}

// LoadHeadModel 从 JSON 加载头模型并校验特征布局与树节点边界。
func LoadHeadModel(path string) (*HeadModel, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var m HeadModel
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	if len(m.Trees) == 0 || len(m.Features) == 0 {
		return nil, os.ErrInvalid
	}
	layout, err := resolveHeadLayout(m.Features)
	if err != nil {
		return nil, err
	}
	nFeat := len(m.Features)
	for ti, tr := range m.Trees {
		n := len(tr.ChildrenLeft)
		if n == 0 || len(tr.ChildrenRight) != n || len(tr.Feature) != n || len(tr.Threshold) != n || len(tr.LeafValue) != n {
			return nil, fmt.Errorf("pose: 树 %d 结构长度不一致", ti)
		}
		for i := 0; i < n; i++ {
			if tr.ChildrenLeft[i] == -1 {
				continue
			}
			if tr.Feature[i] < 0 || tr.Feature[i] >= nFeat {
				return nil, fmt.Errorf("pose: 树 %d 节点 %d 特征索引越界 %d", ti, i, tr.Feature[i])
			}
			if tr.ChildrenLeft[i] < 0 || tr.ChildrenLeft[i] >= n || tr.ChildrenRight[i] < 0 || tr.ChildrenRight[i] >= n {
				return nil, fmt.Errorf("pose: 树 %d 节点 %d 子索引越界", ti, i)
			}
		}
	}
	m.layout = layout
	return &m, nil
}

// HeadProb 输入 18 维窗特征（顺序 = 模型 features），返回 dance 概率。
func (m *HeadModel) HeadProb(x []float64) float64 {
	raw := m.InitLogodds
	for i := range m.Trees {
		raw += m.LearningRate * m.Trees[i].leafLogodds(x)
	}
	return 1 / (1 + math.Exp(-raw))
}

func (t *headTree) leafLogodds(x []float64) float64 {
	node := 0
	for t.ChildrenLeft[node] != -1 {
		if x[t.Feature[node]] <= t.Threshold[node] {
			node = t.ChildrenLeft[node]
		} else {
			node = t.ChildrenRight[node]
		}
	}
	return t.LeafValue[node]
}

// HeadFeatures 把一窗逐秒特征转成头的 18 维输入。
// 口径（与训练端 window_feats 一致）：
//   - det_rate = 检出秒 / 窗内秒数；
//   - vis/face/ext/aspect 的均值、总体标准差、min、max 只统计检出秒；
//   - 无检出秒：det_rate 照常、其余 16 维全 0、has_det = 0。
func HeadFeatures(feats []FrameFeatures) []float64 {
	out := make([]float64, 18)
	if len(feats) == 0 {
		return out
	}
	out[0] = 0
	det := 0
	var vs, fs, es, as_ []float64
	for _, f := range feats {
		if !f.Detected {
			continue
		}
		det++
		vs = append(vs, f.VisRatio)
		fs = append(fs, f.FaceFrac)
		es = append(es, f.ExtH)
		as_ = append(as_, f.Aspect)
	}
	out[0] = float64(det) / float64(len(feats))
	if det == 0 {
		return out // has_det = 0，其余 16 维全 0
	}
	mean := func(xs []float64) float64 {
		s := 0.0
		for _, v := range xs {
			s += v
		}
		return s / float64(len(xs))
	}
	std := func(xs []float64) float64 {
		m := mean(xs)
		v := 0.0
		for _, x := range xs {
			v += (x - m) * (x - m)
		}
		return math.Sqrt(v / float64(len(xs)))
	}
	minv := func(xs []float64) float64 {
		m := xs[0]
		for _, x := range xs {
			if x < m {
				m = x
			}
		}
		return m
	}
	maxv := func(xs []float64) float64 {
		m := xs[0]
		for _, x := range xs {
			if x > m {
				m = x
			}
		}
		return m
	}
	out[1], out[5], out[6], out[7] = mean(vs), std(vs), minv(vs), maxv(vs)
	out[2], out[8], out[9], out[10] = mean(fs), std(fs), minv(fs), maxv(fs)
	out[3], out[11], out[12], out[13] = mean(es), std(es), minv(es), maxv(es)
	out[4], out[14], out[15], out[16] = mean(as_), std(as_), minv(as_), maxv(as_)
	out[17] = 1
	return out
}

// headSeconds 5fps 帧序列 → 每秒首帧特征（与 1fps 训练口径对齐：秒 s 取
// 该秒内最早一帧的 FeaturesFromFrame 输出）。
func headSeconds(ffs []*FrameFeatures, fps int) []FrameFeatures {
	if fps <= 0 {
		fps = 5
	}
	buckets := map[int]*FrameFeatures{}
	order := []int{}
	for i, ff := range ffs {
		if ff == nil {
			continue
		}
		sec := i / fps
		if _, ok := buckets[sec]; !ok {
			cp := *ff
			buckets[sec] = &cp
			order = append(order, sec)
		}
	}
	sort.Ints(order)
	out := make([]FrameFeatures, 0, len(order))
	for _, sec := range order {
		out = append(out, *buckets[sec])
	}
	return out
}

// headWindowBrief 提取单窗 6 维简报（det_rate / vis / face / ext / aspect / has_det），供 ±8s 上下文门头使用。
func headWindowBrief(feats []FrameFeatures) [6]float64 {
	var out [6]float64
	if len(feats) == 0 {
		return out
	}
	det := 0
	var sv, sf, se, sa float64
	for _, f := range feats {
		if !f.Detected {
			continue
		}
		det++
		sv += f.VisRatio
		sf += f.FaceFrac
		se += f.ExtH
		sa += f.Aspect
	}
	out[0] = float64(det) / float64(len(feats))
	if det == 0 {
		return out
	}
	df := float64(det)
	out[1], out[2], out[3], out[4], out[5] = sv/df, sf/df, se/df, sa/df, 1.0
	return out
}

// HeadContext12 提取当前 8s 窗（起于 off）前后相邻 8s 窗的 12 维简报特征。
func HeadContext12(secs []FrameFeatures, off int) []float64 {
	out := make([]float64, 12)
	if off >= 8 && off <= len(secs) {
		prev := headWindowBrief(secs[off-8 : off])
		copy(out[0:6], prev[:])
	}
	if off+8 < len(secs) {
		hi := min(off+16, len(secs))
		next := headWindowBrief(secs[off+8 : hi])
		copy(out[6:12], next[:])
	}
	return out
}

// HeadKpt12Features 从一窗逐秒 17 点关键点计算 12 维躯干尺度归一化动力学与构形特征。
// 口径与训练端 KPT12_NAMES 逐字一致，剥离机位远近与主播身高。
func HeadKpt12Features(feats []FrameFeatures) []float64 {
	out := make([]float64, 12)
	if len(feats) == 0 {
		return out
	}
	type validFrame struct {
		sec  int
		kpts [17]Landmark
		msx  float64
		msy  float64
		mhx  float64
		mhy  float64
		tlen float64
	}
	var vf []validFrame
	var legV []float64
	for s, f := range feats {
		if !f.HasKpts {
			continue
		}
		maxC := 0.0
		for _, kp := range f.Kpts {
			if kp.Conf > maxC {
				maxC = kp.Conf
			}
		}
		if maxC < 0.25 {
			continue
		}
		lv := 0.0
		for _, idx := range [4]int{kLKne, kRKne, kLAnk, kRAnk} {
			if f.Kpts[idx].Conf >= 0.3 {
				lv++
			}
		}
		legV = append(legV, lv/4.0)
		ls, rs := f.Kpts[kLSho], f.Kpts[kRSho]
		lh, rh := f.Kpts[kLHip], f.Kpts[kRHip]
		if ls.Conf >= 0.3 && rs.Conf >= 0.3 && lh.Conf >= 0.3 && rh.Conf >= 0.3 {
			msx, msy := 0.5*(ls.X+rs.X), 0.5*(ls.Y+rs.Y)
			mhx, mhy := 0.5*(lh.X+rh.X), 0.5*(lh.Y+rh.Y)
			tlen := math.Hypot(msx-mhx, msy-mhy)
			if tlen >= 5.0 {
				vf = append(vf, validFrame{
					sec: s, kpts: f.Kpts,
					msx: msx, msy: msy, mhx: mhx, mhy: mhy, tlen: tlen,
				})
			}
		}
	}
	mean0 := func(xs []float64) float64 {
		if len(xs) == 0 {
			return 0
		}
		s := 0.0
		for _, v := range xs {
			s += v
		}
		return s / float64(len(xs))
	}
	std0 := func(xs []float64) float64 {
		if len(xs) == 0 {
			return 0
		}
		m := mean0(xs)
		v := 0.0
		for _, x := range xs {
			d := x - m
			v += d * d
		}
		return math.Sqrt(v / float64(len(xs)))
	}
	if len(vf) == 0 {
		out[10] = mean0(legV)
		return out
	}

	hipXs := make([]float64, 0, len(vf))
	hipYs := make([]float64, 0, len(vf))
	shoYs := make([]float64, 0, len(vf))
	tlens := make([]float64, 0, len(vf))
	swRatios := make([]float64, 0, len(vf))
	for _, cur := range vf {
		t := cur.tlen
		tlens = append(tlens, t)
		hipXs = append(hipXs, cur.mhx/t)
		hipYs = append(hipYs, cur.mhy/t)
		shoYs = append(shoYs, cur.msy/t)
		ls, rs := cur.kpts[kLSho], cur.kpts[kRSho]
		swRatios = append(swRatios, math.Hypot(rs.X-ls.X, rs.Y-ls.Y)/t)
	}

	var hipS, wriS, elbS, knS, ankS, srotS []float64
	for i := 1; i < len(vf); i++ {
		f0, f1 := vf[i-1], vf[i]
		dt := f1.sec - f0.sec
		if dt <= 0 || dt > 3 {
			continue
		}
		dtf := float64(dt)
		t := 0.5 * (f0.tlen + f1.tlen)
		hipS = append(hipS, math.Hypot(f1.mhx-f0.mhx, f1.mhy-f0.mhy)/(t*dtf))
		r0 := math.Atan2(f0.kpts[kRSho].Y-f0.kpts[kLSho].Y, f0.kpts[kRSho].X-f0.kpts[kLSho].X)
		r1 := math.Atan2(f1.kpts[kRSho].Y-f1.kpts[kLSho].Y, f1.kpts[kRSho].X-f1.kpts[kLSho].X)
		dr := math.Abs(r1 - r0)
		if dr > math.Pi {
			dr = 2*math.Pi - dr
		}
		srotS = append(srotS, dr/dtf)

		relSpd := func(idxs [2]int, rx0, ry0, rx1, ry1 float64) (float64, bool) {
			sum, cnt := 0.0, 0
			for _, idx := range idxs {
				k0, k1 := f0.kpts[idx], f1.kpts[idx]
				if k0.Conf >= 0.3 && k1.Conf >= 0.3 {
					dx := (k1.X-rx1)/f1.tlen - (k0.X-rx0)/f0.tlen
					dy := (k1.Y-ry1)/f1.tlen - (k0.Y-ry0)/f0.tlen
					sum += math.Hypot(dx, dy) / dtf
					cnt++
				}
			}
			if cnt == 0 {
				return 0, false
			}
			return sum / float64(cnt), true
		}
		if v, ok := relSpd([2]int{kLWri, kRWri}, f0.msx, f0.msy, f1.msx, f1.msy); ok {
			wriS = append(wriS, v)
		}
		if v, ok := relSpd([2]int{kLElb, kRElb}, f0.msx, f0.msy, f1.msx, f1.msy); ok {
			elbS = append(elbS, v)
		}
		if v, ok := relSpd([2]int{kLKne, kRKne}, f0.mhx, f0.mhy, f1.mhx, f1.mhy); ok {
			knS = append(knS, v)
		}
		if v, ok := relSpd([2]int{kLAnk, kRAnk}, f0.mhx, f0.mhy, f1.mhx, f1.mhy); ok {
			ankS = append(ankS, v)
		}
	}

	hm, wm, em, km, am := mean0(hipS), mean0(wriS), mean0(elbS), mean0(knS), mean0(ankS)
	out[0] = wm
	out[1] = em
	out[2] = std0(hipYs)
	out[3] = std0(shoYs)
	out[4] = std0(tlens) / (mean0(tlens) + 1e-6)
	out[5] = hm
	out[6] = km
	out[7] = std0(hipXs)
	out[8] = mean0(srotS)
	out[9] = mean0(swRatios)
	out[10] = mean0(legV)
	out[11] = (hm + km + am) / (wm + em + 0.05)
	return out
}

func (m *HeadModel) windowFeatures(secs []FrameFeatures, off int) []float64 {
	hi := min(off+8, len(secs))
	win := secs[off:hi]
	switch m.layout {
	case headLayoutCtx30:
		f18 := HeadFeatures(win)
		return append(f18, HeadContext12(secs, off)...)
	case headLayoutKpt12:
		return HeadKpt12Features(win)
	case headLayout18dKpt12:
		f18 := HeadFeatures(win)
		return append(f18, HeadKpt12Features(win)...)
	case headLayoutCtxKpt12:
		f18 := HeadFeatures(win)
		f18 = append(f18, HeadContext12(secs, off)...)
		return append(f18, HeadKpt12Features(win)...)
	default:
		return HeadFeatures(win)
	}
}

// headSegmentVote 段级投票：滑 8s 窗（尾窗截短，与训练口径一致），统计头判舞
// （prob ≥ 0.5）窗占比，≥ frac 保留。窗数 0（段过短）→ 保留（不误杀）。
func headSegmentVote(secs []FrameFeatures, m *HeadModel, frac float64) (bool, float64) {
	return headVotes(secs, m).result(frac)
}

// 保留原始窗分数，复判时不重复计算分类头，也不修改相邻窗证据。
type segmentVotes struct {
	probs []float64
	dance int
}

func headVotes(secs []FrameFeatures, m *HeadModel) segmentVotes {
	var v segmentVotes
	if m == nil {
		return v
	}
	v.probs = make([]float64, 0, (len(secs)+7)/8)
	for off := 0; off < len(secs); off += 8 {
		p := m.HeadProb(m.windowFeatures(secs, off))
		v.probs = append(v.probs, p)
		if p >= 0.5 {
			v.dance++
		}
	}
	return v
}

func (v segmentVotes) result(frac float64) (bool, float64) {
	if len(v.probs) == 0 {
		return true, 0
	}
	ratio := float64(v.dance) / float64(len(v.probs))
	return ratio >= frac, ratio
}
