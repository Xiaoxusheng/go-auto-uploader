//go:build cgo

package pose

import (
	"context"
	"slices"
	"testing"
)

func TestScanNoCandidatesNoNeighbors(t *testing.T) {
	o := scanTestOptions()
	o.Links.Duration = 16
	o.Links.LoadScan = func(_ string, d int) []FrameFeatures { return scanTestSeconds(d) }
	var det gateDetector
	model := &HeadModel{InitLogodds: 2}
	check := func(context.Context, int, int) (motionEvidence, bool) { return motionEvidence{score: .27}, true }
	before := SecondarySnapshot()
	got, err := det.supplement(t.Context(), "missing-ffmpeg", "", o, model, nil, nil, 1, true, check)
	after := SecondarySnapshot()
	if err != nil || !slices.Equal(got, [][2]int{{0, 16}}) || after.ScanCached != before.ScanCached+1 || after.ScanRescued != before.ScanRescued+1 {
		t.Fatalf("初筛为空未补救 %v %+v", got, after)
	}
	// 无合法缓存且无法抽帧，保留旧结果，不添加更多内容。
	kept := [][2]int{{0, 15}}
	for _, layout := range []headLayout{headLayoutCtx30, headLayoutKpt12} {
		model.layout = layout
		o.Links.LoadScan = func(_ string, d int) []FrameFeatures {
			if layout == headLayoutKpt12 {
				t.Fatal("关键点模型不能读取几何缓存")
			}
			return scanTestSeconds(d - 5)
		}
		got, err = det.supplement(t.Context(), "missing-ffmpeg", "", o, model, kept, nil, 2, false, check)
		if err != nil || !slices.Equal(got, kept) {
			t.Fatal("抽帧失败改变了原结果")
		}
	}
	if SecondarySnapshot().ScanSkipped != after.ScanSkipped+2 {
		t.Fatal("扫描失败没有计入")
	}
	if _, err = det.supplement(t.Context(), "missing-ffmpeg", "", o, model, nil, nil, 2, true, check); err == nil {
		t.Fatal("初筛为空且扫描失败，应交回队列重试")
	}
}
