package pose

import (
	"context"
	"os"
	"sort"
	"sync/atomic"
	"time"
)

// 经验阈值只作用于 5 fps 的相对位移强度，不改模型的概率或训练标签。
const (
	motionFloor  = .16
	motionStrong = .22
)

// 慢 CPU 模式只在显式开启的复判实例生效。单窗仍受外层姿态门总期限限制。
func LowCPU() bool {
	return SecondaryEnabled() && os.Getenv("UPLOADER_POSE_LOW_CPU") == "1"
}

func reviewTimeout() time.Duration {
	if LowCPU() {
		return 75 * time.Second
	}
	return 12 * time.Second
}

type motionEvidence struct {
	score float64
	beat  bool
	quiet bool
	// 必须从未做持续性截断的原始强度判断。截断后的 0 也可能是一段短舞。
	weakStill  bool
	nearStill  bool
	jointStill bool // 完整复查窗中，躯干、肩胯夹角和双膝均稳定。
}

func jointReviewEnabled() bool {
	return SecondaryEnabled() && os.Getenv("UPLOADER_POSE_JOINTS") == "1"
}

// 只复用既有复查的骨骼。先看原始动作强度，持续性规则不能把一次剧烈动作当成静止。
func stableJoints(frames []FrameFeatures, clearView bool, rawMotion float64) bool {
	if !jointReviewEnabled() {
		return false
	}
	jointTotals.checked.Add(1)
	if !clearView {
		jointTotals.unclear.Add(1)
		return false
	}
	still, valid := jointActivity(frames)
	if !valid {
		jointTotals.unclear.Add(1)
	}
	return valid && still && rawMotion < motionFloor
}

// 高分、跟拍或相邻窗也判为舞蹈时，保留原有规则。永远不单独推翻整段连续舞蹈。
func (ev motionEvidence) isolatedGesture(probs []float64, i int) bool {
	return ev.jointStill && !ev.beat && ev.score < motionFloor &&
		probs[i] >= .5 && probs[i] < .70 &&
		(i == 0 || probs[i-1] < .5) && (i+1 == len(probs) || probs[i+1] < .5)
}

func windowMotion(frames []FrameFeatures, o GateOptions) (motionEvidence, []float64, bool) {
	pass, near := 0, 0
	for i := range frames {
		if frames[i].Detected && GatePassWith(&frames[i], o) {
			pass++
			if frames[i].FaceFrac >= .06 && frames[i].ExtH > 0 && frames[i].ExtH < .5 {
				near++
			}
		}
	}
	// 补回窗口要求多数帧可用。缺失帧不能按原门的「未知即放行」计算。
	if len(frames) == 0 || float64(pass)/float64(len(frames)) < max(.5, o.KeepRatio, o.DetMin) {
		return motionEvidence{}, nil, false
	}
	score, envelope, ok := measureMotion(frames)
	// 只有完整、清晰且几乎全程静止的窗才有资格提高门槛。
	// 突发动作被下方持续性规则置零，不代表整窗静止。
	clearView := ok && len(frames) >= 39 && pass*10 >= len(frames)*9
	quiet := clearView && score < .04
	weakStill := clearView && score < .06
	jointStill := ok && stableJoints(frames, clearView, score)
	// 8 秒窗分成四段，至少三段都有动作，排除仅靠一次剧烈起身或转镜越线。
	if ok && len(envelope) >= 39 {
		active := 0
		for off := 0; off < 40; off += 10 {
			var sum float64
			for _, strength := range envelope[off:min(off+10, len(envelope))] {
				sum += strength
			}
			if sum >= .8 {
				active++
			}
		}
		if active < 3 {
			score = 0
		}
	}
	return motionEvidence{score: score, quiet: quiet, weakStill: weakStill, jointStill: jointStill,
		nearStill: weakStill && near*4 >= 3*len(frames)}, envelope, ok
}

const quietThreshold = .56

// danceThreshold 针对单个窗计算分类头的判舞概率门槛，不改段级比例、其他窗或模型。
// 配合强度从 .18 到 .25 时逐步降至 .30。邻窗和节拍必须有本窗持续动作才有作用。
func (ev motionEvidence) danceThreshold(strongNeighbor bool) float64 {
	if ev.quiet && !strongNeighbor {
		return quietThreshold
	}
	if ev.score < motionFloor {
		return .5
	}
	relief := max(0, (ev.score-.18)/.07) * .20
	if strongNeighbor {
		relief += .08
	}
	if ev.beat {
		relief += .06
	}
	return max(.30, .50-relief)
}

func (ev motionEvidence) confirms(p float64, strongNeighbor bool) bool {
	threshold := ev.danceThreshold(strongNeighbor)
	if threshold < .5 {
		secondaryTotals.lowered.Add(1)
	}
	return p >= threshold && (p < .50 || ev.supportsDance(strongNeighbor))
}

func (ev motionEvidence) supportsDance(strongNeighbor bool) bool {
	return ev.score >= motionStrong || ev.score >= motionFloor && (ev.beat || strongNeighbor)
}

// SecondaryStats 仅统计本次进程中的高光复判，补留数未经人工核实。
type SecondaryStats struct {
	Checked       uint64 `json:"checked"`
	Kept          uint64 `json:"kept"`
	Fallback      uint64 `json:"fallback"`
	ElapsedMS     uint64 `json:"elapsed_ms"`
	Lowered       uint64 `json:"lowered"`
	Raised        uint64 `json:"raised"`
	Rejected      uint64 `json:"rejected"`
	Bridges       uint64 `json:"bridges"`
	Linked        uint64 `json:"linked"`
	Boundaries    uint64 `json:"boundaries"`
	ScanClips     uint64 `json:"scan_clips"`
	ScanCached    uint64 `json:"scan_cached"`
	ScanAdded     uint64 `json:"scan_added"`
	ScanRescued   uint64 `json:"scan_rescued"`
	ScanSkipped   uint64 `json:"scan_skipped"`
	FocusChecked  uint64 `json:"focus_checked"`
	FocusRejected uint64 `json:"focus_rejected"`
	FocusProfiles int    `json:"focus_profiles"`
	JointEnabled  bool   `json:"joint_enabled"`
	JointChecked  uint64 `json:"joint_checked"`
	JointUnclear  uint64 `json:"joint_unclear"`
	JointFiltered uint64 `json:"joint_filtered"`
}

var secondaryTotals struct{ checked, kept, fallback, ms, lowered, raised, rejected, bridges, linked, boundaries atomic.Uint64 }
var scanTotals struct{ clips, cached, added, rescued, skipped atomic.Uint64 }
var focusTotals struct{ checked, rejected atomic.Uint64 }
var jointTotals struct{ checked, unclear, filtered atomic.Uint64 }

func SecondarySnapshot() SecondaryStats {
	return SecondaryStats{
		Checked: secondaryTotals.checked.Load(), Kept: secondaryTotals.kept.Load(),
		Fallback: secondaryTotals.fallback.Load(), ElapsedMS: secondaryTotals.ms.Load(),
		Lowered: secondaryTotals.lowered.Load(), Raised: secondaryTotals.raised.Load(),
		Rejected: secondaryTotals.rejected.Load(), Bridges: secondaryTotals.bridges.Load(),
		Linked: secondaryTotals.linked.Load(), Boundaries: secondaryTotals.boundaries.Load(),
		ScanClips: scanTotals.clips.Load(), ScanCached: scanTotals.cached.Load(),
		ScanAdded: scanTotals.added.Load(), ScanRescued: scanTotals.rescued.Load(), ScanSkipped: scanTotals.skipped.Load(),
		FocusChecked: focusTotals.checked.Load(), FocusRejected: focusTotals.rejected.Load(), FocusProfiles: len(focusProfiles()),
		JointEnabled: jointReviewEnabled(), JointChecked: jointTotals.checked.Load(),
		JointUnclear: jointTotals.unclear.Load(), JointFiltered: jointTotals.filtered.Load(),
	}
}

// pairedSpan 只在紧邻完整高分舞蹈窗时允许单独截取。尾窗不足 8 秒可以向前补上下文，
// 但不能超出候选段，且两窗本身须覆盖成片至少 2/3，避免把长段聊天一起收进来。
func pairedSpan(sg [2]int, probs []float64, i, minimum int) [2]int {
	for _, j := range []int{i - 1, i + 1} {
		if j < 0 || j >= len(probs) || probs[j] < .7 || sg[0]+8*(j+1) > sg[1] {
			continue
		}
		start := sg[0] + 8*min(i, j)
		end := min(sg[1], start+16)
		length := max(minimum, end-start)
		if length > sg[1]-sg[0] || 3*(end-start) < 2*length {
			continue
		}
		start = min(start, sg[1]-length)
		return [2]int{start, start + length}
	}
	return [2]int{}
}

type windowCheck func(context.Context, int, int) (motionEvidence, bool)

func canReview(ctx context.Context) bool {
	deadline, limited := ctx.Deadline()
	return ctx.Err() == nil && (!limited || time.Until(deadline) > reviewTimeout())
}

func (check windowCheck) inspect(ctx context.Context, start, duration int) (motionEvidence, bool) {
	beg := time.Now()
	child, cancel := context.WithTimeout(ctx, reviewTimeout())
	defer cancel()
	ev, ok := check(child, start, duration)
	ok = ok && child.Err() == nil
	secondaryTotals.ms.Add(uint64(time.Since(beg).Milliseconds()))
	secondaryTotals.checked.Add(1)
	if !ok {
		secondaryTotals.fallback.Add(1)
	}
	return ev, ok
}

// 对已通过段，只复查可能改变结论的孤立低分阳性。证据缺失时绝不扣票。
func tightenSegment(ctx context.Context, sg [2]int, v segmentVotes, frac float64, budget int, check windowCheck) (reject bool, checked int) {
	var isolated []int
	for i, p := range v.probs {
		if p < .5 || p >= quietThreshold || sg[0]+(i+1)*8 > sg[1] {
			continue
		}
		if i > 0 && v.probs[i-1] >= .5 || i+1 < len(v.probs) && v.probs[i+1] >= .5 {
			continue
		}
		isolated = append(isolated, i)
	}
	limit := min(2, budget)
	for n, i := range isolated {
		if checked >= limit || !canReview(ctx) {
			break
		}
		if float64(v.dance-min(len(isolated)-n, limit-checked))/float64(len(v.probs)) >= frac {
			break
		}
		ev, ok := check.inspect(ctx, sg[0]+i*8, 8)
		checked++
		if !ok {
			continue
		}
		if v.probs[i] < ev.danceThreshold(false) {
			secondaryTotals.raised.Add(1)
		} else if ev.isolatedGesture(v.probs, i) {
			jointTotals.filtered.Add(1)
		} else {
			continue
		}
		v.dance--
		if keep, _ := v.result(frac); !keep {
			secondaryTotals.rejected.Add(1)
			return true, checked
		}
	}
	return false, checked
}

// reviewSegment 只复查原投票未通过的段。相邻高置信窗优先，其次检查最接近
// 决策线的漏判。短尾窗与上一窗共用画面，只能确认局部，不能重复投票。
func reviewSegment(ctx context.Context, sg [2]int, votes segmentVotes, o GateOptions, budget int, check windowCheck) (span [2]int, checked int) {
	if keep, _ := votes.result(o.HeadFrac); keep || budget <= 0 || sg[1]-sg[0] < max(8, o.MinDuration) {
		return
	}
	type candidate struct {
		i    int
		pair [2]int
		full bool
	}
	var list []candidate
	possible := 0
	for i, p := range votes.probs {
		if !(p >= .30 && p < .70) || sg[0]+i*8 >= sg[1] {
			continue
		}
		pair := pairedSpan(sg, votes.probs, i, o.MinDuration)
		full := p < .5 && sg[0]+8*(i+1) <= sg[1]
		if full {
			possible++
		}
		if full || pair[1] > 0 {
			list = append(list, candidate{i, pair, full})
		}
	}
	sort.SliceStable(list, func(i, j int) bool {
		a, b := list[i], list[j]
		if (a.pair[1] > 0) != (b.pair[1] > 0) {
			return a.pair[1] > 0
		}
		return votes.probs[a.i] > votes.probs[b.i]
	})
	budget = min(budget, 2)
	for _, c := range list {
		if checked >= budget || !canReview(ctx) {
			break
		}
		paired := c.pair[1] > 0
		if !paired && float64(votes.dance+min(possible, budget-checked))/float64(len(votes.probs)) < o.HeadFrac {
			break
		}
		if c.full {
			possible--
		}
		start := min(sg[0]+8*c.i, sg[1]-8)
		ev, ok := check.inspect(ctx, start, 8)
		checked++
		if !ok || !ev.confirms(votes.probs[c.i], paired) {
			continue
		}
		if paired {
			secondaryTotals.kept.Add(1)
			return c.pair, checked
		}
		votes.dance++
		if keep, _ := votes.result(o.HeadFrac); keep {
			secondaryTotals.kept.Add(1)
			return sg, checked
		}
	}
	return
}
