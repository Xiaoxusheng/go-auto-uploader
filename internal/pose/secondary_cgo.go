//go:build cgo

package pose

import (
	"context"
	"image"
	"slices"
	"strconv"
)

// inspectWindow 复用已经达到 5 fps 的骨架。低帧率输入只对选中的短窗再解码。
func (d *gateDetector) inspectWindow(ctx context.Context, bin, src string, start, duration, base int, frames []*FrameFeatures, o GateOptions) (motionEvidence, bool) {
	const fps = 5
	want := duration * fps
	if o.FPS == fps {
		off := (start - base) * fps
		if off < 0 || off >= len(frames) {
			return motionEvidence{}, false
		}
		frames = frames[off:min(len(frames), off+want)]
	} else {
		o.FPS = fps
		cmd := gateFrameCommand(ctx, bin, src, start, duration, o)
		// TS 的输入时间戳有偏移时，单靠 -t 可能多解出一两秒。
		cmd.Args = slices.Insert(cmd.Args, len(cmd.Args)-1, "-frames:v", strconv.Itoa(want))
		var err error
		frames, err = streamGateFrames(ctx, cmd, func(im image.Image) (*FramePose, error) {
			return d.detectImage(ctx, im)
		})
		if err != nil {
			return motionEvidence{}, false
		}
	}
	if len(frames) < want-1 || ctx.Err() != nil {
		return motionEvidence{}, false
	}
	data := make([]FrameFeatures, len(frames))
	for i, f := range frames {
		if f != nil {
			data[i] = *f
		}
	}
	ev, envelope, ok := windowMotion(data, o)
	if !ok {
		return motionEvidence{}, false
	}
	// 只有节拍有可能改变结果时才读取音轨。单靠背景音乐不补票。
	if ev.score >= motionFloor && ev.score < motionStrong {
		score, valid := segmentRhythm(ctx, bin, src, start, duration, envelope)
		ev.beat = valid && score >= .5
	}
	return ev, ctx.Err() == nil
}
