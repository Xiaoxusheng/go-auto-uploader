//go:build cgo

package pose

import (
	"context"
	"image"
	"slices"
	"time"
)

func (d *gateDetector) readBoundary(ctx context.Context, bin, src string, start int, o GateOptions) []FrameFeatures {
	o.FPS = 1
	cmd := gateFrameCommand(ctx, bin, src, start, 16, o)
	cmd.Args = slices.Insert(cmd.Args, 1, "-protocol_whitelist", "file")
	cmd.Args = slices.Insert(cmd.Args, len(cmd.Args)-1, "-frames:v", "16")
	frames, err := streamGateFrames(ctx, cmd, func(im image.Image) (*FramePose, error) { return d.detectImage(ctx, im) })
	if err != nil || len(frames) != 16 {
		return nil
	}
	return headSeconds(frames, 1)
}

func (d *gateDetector) linkSegments(ctx context.Context, bin, src string, o GateOptions, model *HeadModel, kept, blocked [][2]int, edges map[[2]int][2]float64, budget int, empty bool) ([][2]int, error) {
	links := *o.Links
	// 这里的窗口不在原候选段内，不能按原候选的帧偏移取数据。
	fresh := o
	fresh.FPS = 1
	check := windowCheck(func(c context.Context, start, duration int) (motionEvidence, bool) {
		return d.inspectWindow(c, bin, src, start, duration, 0, nil, fresh)
	})
	merged, n := bridgeSegments(ctx, kept, edges, links.MaxDuration, budget, check.inspect)
	secondaryTotals.bridges.Add(uint64(len(kept) - len(merged)))
	kept = merged
	budget -= n
	for _, atStart := range []bool{true, false} {
		neighbor, off, base := links.Next, 0, links.Duration-16
		if atStart {
			neighbor, off, base = links.Prev, links.PrevDuration-16, 0
		}
		if budget <= 0 || neighbor == "" || neighbor == src || off < 0 || !canReview(ctx) {
			continue
		}
		span, replace, ok := boundarySpan(kept, blocked, links, o.MinDuration, atStart)
		if !ok {
			continue
		}
		needed := 16
		if replace >= 0 {
			needed = span[1] - span[0] - (kept[replace][1] - kept[replace][0])
		}
		// 前后原片各读 16 个低帧率样本，不递归分析整片。读取失败保留原结论。
		secondaryTotals.boundaries.Add(1)
		probeLimit := 8 * time.Second
		if LowCPU() {
			probeLimit = 60 * time.Second
		}
		probe, cancel := context.WithTimeout(ctx, probeLimit)
		other := d.readBoundary(probe, bin, neighbor, off, o)
		var current []FrameFeatures
		if len(other) == 16 {
			current = d.readBoundary(probe, bin, src, base, o)
		}
		cancel()
		p, eligible := boundaryVote(model, current, other, atStart, needed, o)
		if !eligible || !canReview(ctx) {
			continue
		}
		start := base
		if !atStart {
			start += 8
		}
		ev, valid := check.inspect(ctx, start, 8)
		budget--
		if !valid || !ev.confirms(p, true) {
			continue
		}
		if replace >= 0 {
			kept[replace] = span
		} else if atStart {
			kept = slices.Insert(kept, 0, span)
		} else {
			kept = append(kept, span)
		}
		secondaryTotals.linked.Add(1)
	}
	if links.LoadScan != nil && links.Duration >= max(o.MinDuration, 12) {
		return d.supplement(ctx, bin, src, o, model, kept, blocked, budget, empty, check)
	}
	return kept, nil
}
