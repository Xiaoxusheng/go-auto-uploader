package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"

	"upload/internal/pose"
)

// spans 必须是空切片而非 nil —— nil 会被 JSON 序列化成 `"spans": null`，
// 让复核页（c.spans.find）与控制台详情直接抛错。§22 记录过 4 片 null 导致复核页整页 500。
func TestRiPrelabelNeverNil(t *testing.T) {
	feats := make([]poseSec, 32) // 全无人（detected=0）
	spans := riPrelabel(feats, 8, 0.2, 0.6, 0.14)
	if spans == nil {
		t.Fatal("riPrelabel 返回 nil：JSON 会写成 null，下游会崩")
	}
	// 4 个连续 none 窗会被合并成 1 段（同类合并），范围覆盖全片。
	if len(spans) != 1 {
		t.Fatalf("全 none 的连续窗应合并为 1 段，得到 %d: %v", len(spans), spans)
	}
	if spans[0]["label"] != "none" || spans[0]["start"] != 0 || spans[0]["end"] != 32 {
		t.Errorf("应为 none 段 0-32，得到 %v", spans[0])
	}
}

// 连续同类窗必须合并成一段。
func TestRiPrelabelMerges(t *testing.T) {
	feats := make([]poseSec, 24)
	for i := range feats {
		feats[i] = poseSec{0.9, 0.05, 0.5, 1.0, 1}
	}
	spans := riPrelabel(feats, 8, 0.2, 0.6, 0.14)
	if len(spans) != 1 {
		t.Fatalf("连续 3 个 dance 窗应合并为 1 段，得到 %d: %v", len(spans), spans)
	}
	if spans[0]["start"] != 0 || spans[0]["end"] != 24 {
		t.Errorf("合并段范围应为 0-24，得到 %v-%v", spans[0]["start"], spans[0]["end"])
	}
}

// 空输入不 panic，且返回空切片（不是 nil）。
func TestRiPrelabelEmpty(t *testing.T) {
	spans := riPrelabel(nil, 8, 0.2, 0.6, 0.14)
	if spans == nil || len(spans) != 0 {
		t.Errorf("空输入应返回空切片，得到 %#v", spans)
	}
}

// 标签切换处必须断开成两段，不能跨类合并。
func TestRiPrelabelSplitsOnLabelChange(t *testing.T) {
	feats := make([]poseSec, 16)
	for i := 0; i < 8; i++ {
		feats[i] = poseSec{0.9, 0.05, 0.5, 1.0, 1} // dance
	}
	for i := 8; i < 16; i++ {
		feats[i] = poseSec{0.9, 0.5, 0.5, 1.0, 1} // closeup
	}
	spans := riPrelabel(feats, 8, 0.2, 0.6, 0.14)
	if len(spans) != 2 {
		t.Fatalf("dance→closeup 应切成 2 段，得到 %d: %v", len(spans), spans)
	}
	if spans[0]["label"] != "dance" || spans[1]["label"] != "closeup" {
		t.Errorf("段标签顺序错误: %v", spans)
	}
}

// skip 标记只对「源文件字节数未变」的片生效：文件被重录（大小变化）时必须重试。
// 背景（2026-09-27）：11 片待入池里 10 片是 3~18 秒碎片，不落标记则每轮重扫重抽。
func TestRiSkipMarkRoundTrip(t *testing.T) {
	root := t.TempDir()
	const stem = "年年_2026-09-25_07-08-54_006"

	if riSkipFresh(root, stem, 153220) {
		t.Fatal("无标记时不应判定为可跳过")
	}

	riWriteSkip(root, stem, "too-few-frames", 3, 153220)
	if !riSkipFresh(root, stem, 153220) {
		t.Fatal("标记存在且 size 一致时应判定为可跳过")
	}
	if riSkipFresh(root, stem, 999999) {
		t.Error("源文件 size 变化（重录）后应重试，不得跳过")
	}
	if riSkipFresh(root, stem, 0) {
		t.Error("size<=0（stat 失败）不得跳过，宁可多跑一次也不漏片")
	}
}

// 标记文件损坏时不得跳过（宁可重跑）。
func TestRiSkipFreshIgnoresCorrupt(t *testing.T) {
	root := t.TempDir()
	const stem = "坏标记片_2026-09-27_00-00-00_000"
	if err := os.MkdirAll(filepath.Join(root, stem), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(riSkipPath(root, stem), []byte("{不是 JSON"), 0o644); err != nil {
		t.Fatal(err)
	}
	if riSkipFresh(root, stem, 12345) {
		t.Error("标记损坏时应重试，不得跳过")
	}
}

func riWriteFixture(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func riReadFixture(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestRiNoWorkAndResume(t *testing.T) {
	dir := t.TempDir()
	cfg, cache := filepath.Join(dir, "clips.json"), filepath.Join(dir, "pose.json")
	const initial = `[{"clip":"old","verified":true,"spans":[]}]`
	riWriteFixture(t, cfg, initial)
	riWriteFixture(t, cache, "{")
	riWriteFixture(t, filepath.Join(dir, "old.ts"), "ts")
	args := []string{"-downloads", dir, "-frames", filepath.Join(dir, "frames"), "-config", cfg, "-pose-out", cache,
		"-stable-age", "0", "-dll", "missing.dll", "-model", "missing.onnx", "-ffmpeg", "missing-ffmpeg"}
	// 无新增时，故意损坏的特征文件不应被读取。
	if err := runReviewIngest(args); err != nil {
		t.Fatal(err)
	}
	riWriteFixture(t, filepath.Join(dir, "new.ts"), "ts")
	if err := runReviewIngest(args); err == nil || riReadFixture(t, cache) != "{" || riReadFixture(t, cfg) != initial {
		t.Fatal("有新增时必须报告缓存损坏，保留特征和配置原件")
	}
	const prior = `{"new":{"fps":1,"feats":[[0,0,0,0,0]]},"old":{"unknown":true}}`
	riWriteFixture(t, cache, prior)
	for i := 0; i < 2; i++ {
		if err := runReviewIngest(args); err != nil {
			t.Fatal(err)
		}
	}
	var got []struct {
		Clip            string
		Verified, Model bool
		Spans           []struct{ Label string }
	}
	if err := json.Unmarshal([]byte(riReadFixture(t, cfg)), &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || !got[0].Verified || got[1].Clip != "new" || !got[1].Model || len(got[1].Spans) != 1 || got[1].Spans[0].Label != "none" {
		t.Fatalf("未保留人工标记或重复入池: %+v", got)
	}
	if riReadFixture(t, cache) != prior {
		t.Fatal("全部复用时不应重写缓存")
	}
}

func TestRiCachePreservesOtherClipsAndDetectsChanges(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pose.json")
	riWriteFixture(t, path, `{"old":{"extension":123}}`)
	c, err := riLoadPoseFeats(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, clip := range []string{"first", "second"} {
		if err := c.put(clip, []poseSec{{0.8, 0.1, 0.2, 0.3, 1}}); err != nil {
			t.Fatal(err)
		}
		if err := c.save(); err != nil {
			t.Fatal(err)
		}
	}
	reloaded, err := riLoadPoseFeats(path)
	if err != nil {
		t.Fatal(err)
	}
	got, err := reloaded.lookup("first")
	if err != nil || len(got) != 1 || got[0][4] != 1 || len(reloaded.entries) != 3 || string(reloaded.entries["old"]) != `{"extension":123}` {
		t.Fatalf("增量保存丢失旧字段或特征: %v, %v", got, err)
	}
	const updated = `{"external":{"updated":true}}`
	riWriteFixture(t, path, updated)
	if err := c.save(); err == nil || riReadFixture(t, path) != updated {
		t.Fatal("外部修改后必须报错，不得覆盖新文件")
	}
}

func TestRiMalformedCachedFramesCannotBecomeNegatives(t *testing.T) {
	for _, row := range []string{"null", "[0,0,0,0]", "[0,0,0,0,null]"} {
		raw := json.RawMessage(`{"fps":1,"feats":[` + row + `]}`)
		c := riPoseCache{entries: map[string]json.RawMessage{"clip": raw}}
		if feats, err := c.lookup("clip"); err == nil || feats != nil {
			t.Fatalf("损坏帧 %s 被当成无人样本: %v", row, feats)
		}
	}
}

func TestRiInferFramesRejectsFailures(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "f_0001.jpg"), filepath.Join(dir, "f_0002.jpg")
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewGray(image.Rect(0, 0, 8, 8)), nil); err != nil {
		t.Fatal(err)
	}
	riWriteFixture(t, a, buf.String())
	riWriteFixture(t, b, "bad jpeg")
	none := func(image.Image) (*pose.FramePose, error) { return &pose.FramePose{}, nil }
	got, err := riInferFrames([]string{a}, none)
	if err != nil || len(got) != 1 || got[0] != (poseSec{}) {
		t.Fatalf("真实未检出仍需记录: %#v, %v", got, err)
	}
	for _, files := range [][]string{{a, b}, {a, filepath.Join(dir, "f_0003.jpg")}} {
		if got, err := riInferFrames(files, none); err == nil || got != nil {
			t.Errorf("坏图或帧号断档应放弃整片: %v, %v", got, err)
		}
	}
	want := errors.New("inference failed")
	got, err = riInferFrames([]string{a}, func(image.Image) (*pose.FramePose, error) { return nil, want })
	if !errors.Is(err, want) || got != nil {
		t.Fatalf("推理失败被记作无人: %v, %v", got, err)
	}
}

func TestRiInterruptedExtractionAndCachedScan(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "[clip]")
	out := filepath.Join(root, "out.json")
	if err := riExtractFrames(filepath.Join(root, "missing-ffmpeg"), "clip.ts", dir); err == nil || !riExtractIncomplete(dir) {
		t.Fatal("抽帧中断后应保留待重试标记")
	}
	if err := runPoseScan(root, out, "missing.dll", "missing.onnx"); err == nil {
		t.Fatal("不能接受抽帧中断的片段")
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Fatal("不能将失败的片段写入缓存")
	}
	const cached = `{"[clip]":{"fps":1,"feats":[[0,0,0,0,0]]}}`
	riWriteFixture(t, out, cached)
	if err := runPoseScan(root, out, "missing.dll", "missing.onnx"); err != nil || riReadFixture(t, out) != cached {
		t.Fatalf("全量缓存命中时不需要 ORT: %v", err)
	}
}
