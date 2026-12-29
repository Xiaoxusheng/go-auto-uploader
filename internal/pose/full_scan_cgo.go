//go:build cgo

package pose

import (
	"context"
	"errors"
	"image"
	"log"
	"slices"
	"strconv"
	"time"
)

// scanSeconds 先复用入池阶段的逐秒特征。只含几何量的缓存不能用于关键点模型。
// 首次入池尚未完成时，流式解码到内存，既不写训练文件，也不保留原始帧。
func (d *gateDetector) scanSeconds(ctx context.Context, bin, src string, o GateOptions, model *HeadModel) ([]FrameFeatures, bool) {
	duration := o.Links.Duration
	if model.layout == headLayout18d || model.layout == headLayoutCtx30 {
		if secs := o.Links.LoadScan(src, duration); len(secs) >= duration-2 && len(secs) <= duration+2 {
			return secs[:min(duration, len(secs))], true
		}
	}
	if !canReview(ctx) {
		return nil, false
	}
	o.FPS = 1
	cmd := gateFrameCommand(ctx, bin, src, 0, duration, o)
	cmd.Args = slices.Insert(cmd.Args, 1, "-protocol_whitelist", "file")
	cmd.Args = slices.Insert(cmd.Args, len(cmd.Args)-1, "-frames:v", strconv.Itoa(duration))
	raw, err := streamGateFrames(ctx, cmd, func(im image.Image) (*FramePose, error) { return d.detectImage(ctx, im) })
	if err != nil || len(raw) < duration-2 {
		return nil, false
	}
	return headSeconds(raw, 1), false
}

func (d *gateDetector) supplement(ctx context.Context, bin, src string, o GateOptions, model *HeadModel, kept, blocked [][2]int, budget int, empty bool, check windowCheck) ([][2]int, error) {
	incomplete := func() ([][2]int, error) {
		scanTotals.skipped.Add(1)
		// 仅当全片扫描是唯一判断依据时走原有的有限重试，不影响既有高光。
		if empty && len(kept) == 0 {
			return kept, errors.New("pose: 初筛为空且全片姿态扫描未完成")
		}
		return kept, nil
	}
	if budget <= 0 || !canReview(ctx) {
		return incomplete()
	}
	// 给原有姿态门留出收尾时间。独立预算用尽也不丢掉已确定的高光段。
	limit := 2 * time.Minute
	if LowCPU() {
		// 家服没有本机入池缓存，解码 15 分钟原片需要更长时间。
		limit = 18 * time.Minute
	}
	if deadline, ok := ctx.Deadline(); ok {
		limit = min(limit, time.Until(deadline)-reviewTimeout())
	}
	scanCtx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	secs, cached := d.scanSeconds(scanCtx, bin, src, o, model)
	if len(secs) == 0 || scanCtx.Err() != nil {
		return incomplete()
	}
	scanTotals.clips.Add(1)
	if cached {
		scanTotals.cached.Add(1)
	}
	list := scanCandidates(secs, model, o, empty)
	result, added := recoverDance(ctx, list, kept, blocked, *o.Links, budget, check)
	if added > 0 {
		scanTotals.added.Add(uint64(added))
		if empty && len(kept) == 0 {
			scanTotals.rescued.Add(1)
		}
		log.Printf("[POSE-GATE] 全片扫描 %d 秒，复用特征=%t，初筛为空=%t，补留或延长 %d 段", len(secs), cached, empty, added)
	}
	return result, nil
}
