//go:build cgo

package pose

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/iotest"
	"time"
)

// 与 FFmpeg mpjpeg 一致，最后一行是普通分隔符，后面直接 EOF。
func gateTestStream(t *testing.T, widths ...int) []byte {
	t.Helper()
	var stream bytes.Buffer
	fmt.Fprintf(&stream, "--%s\r\n", gateFrameBoundary)
	for _, w := range widths {
		var img bytes.Buffer
		if err := jpeg.Encode(&img, image.NewGray(image.Rect(0, 0, w, 8)), nil); err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(&stream, "Content-type: image/jpeg\r\nContent-length: %d\r\n\r\n", img.Len())
		stream.Write(img.Bytes())
		fmt.Fprintf(&stream, "\r\n--%s\r\n", gateFrameBoundary)
	}
	return stream.Bytes()
}

func TestGateStreamFrames(t *testing.T) {
	data := gateTestStream(t, 8, 16, 24)
	for _, split := range []bool{false, true} {
		t.Run(fmt.Sprintf("oneByteReads=%t", split), func(t *testing.T) {
			var widths []int
			r := bytes.NewReader(data)
			detect := func(img image.Image) (*FramePose, error) {
				widths = append(widths, img.Bounds().Dx())
				return &FramePose{}, nil
			}
			src := iotest.OneByteReader(r)
			if !split {
				src = r
			}
			got, err := readGateFrames(t.Context(), src, detect)
			if err != nil || len(got) != 3 || !slices.Equal(widths, []int{8, 16, 24}) {
				t.Fatalf("widths=%v, features=%d, err=%v", widths, len(got), err)
			}
		})
	}
}

func TestGateStreamInferenceFailure(t *testing.T) {
	data := gateTestStream(t, 8, 16, 24)
	calls := 0
	got, err := readGateFrames(t.Context(), bytes.NewReader(data), func(image.Image) (*FramePose, error) {
		calls++
		if calls == 2 {
			return nil, errors.New("private-model-path")
		}
		return &FramePose{}, nil
	})
	if got != nil || calls != 2 || err == nil || !strings.Contains(err.Error(), "第 2 帧姿态推理失败") || strings.Contains(err.Error(), "private-model-path") {
		t.Fatalf("features=%d, calls=%d, err=%v", len(got), calls, err)
	}
}

func TestGateStreamEmptyAndTruncated(t *testing.T) {
	empty := gateTestStream(t)
	got, err := readGateFrames(t.Context(), bytes.NewReader(empty), nil)
	if err != nil || len(got) != 0 {
		t.Fatalf("empty: frames=%d, err=%v", len(got), err)
	}
	data := gateTestStream(t, 8, 16)
	// 第一帧已完成，第二帧的头部、内容或尾部分别截断。任何一种都不能拿首帧作判定。
	for _, end := range []int{len(gateTestStream(t, 8)) + 5, len(data) - 42, len(data) - 1} {
		got, err := readGateFrames(t.Context(), bytes.NewReader(data[:end]), func(image.Image) (*FramePose, error) {
			return &FramePose{}, nil
		})
		if err == nil || got != nil {
			t.Fatalf("truncated at %d: frames=%d, err=%v", end, len(got), err)
		}
	}
}

// 子进程模拟输出一帧后报错、等待取消，或输出损坏数据后持续写满管道。
func TestGateStreamHelper(t *testing.T) {
	switch os.Getenv("GO_POSE_STREAM_TEST") {
	case "exit":
		_, _ = os.Stdout.Write(gateTestStream(t, 8))
		os.Exit(3)
	case "cancel":
		_, _ = os.Stdout.Write(gateTestStream(t, 8))
		time.Sleep(time.Minute)
		os.Exit(4)
	case "invalid":
		_, _ = fmt.Fprintln(os.Stdout, "invalid")
		buf := make([]byte, 64<<10)
		for {
			if _, err := os.Stdout.Write(buf); err != nil {
				os.Exit(5)
			}
		}
	}
}

func TestGateStreamReapsProcess(t *testing.T) {
	for _, mode := range []string{"exit", "cancel", "invalid"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestGateStreamHelper$")
			cmd.Env = append(cmd.Environ(), "GO_POSE_STREAM_TEST="+mode)
			calls := 0
			got, err := streamGateFrames(ctx, cmd, func(image.Image) (*FramePose, error) {
				calls++
				if mode == "cancel" {
					cancel()
				}
				return &FramePose{}, nil
			})
			if err == nil || got != nil || cmd.ProcessState == nil || errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("frames=%d, process=%v, err=%v", len(got), cmd.ProcessState, err)
			}
			if mode != "invalid" && calls != 1 {
				t.Fatalf("detector called %d times", calls)
			}
			if mode == "cancel" && !errors.Is(err, context.Canceled) {
				t.Fatalf("want context.Canceled, got %v", err)
			}
		})
	}
}

func TestGateStreamFFmpeg(t *testing.T) {
	bin, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg unavailable")
	}
	for _, fps := range []int{1, 3, 5} {
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		o := GateOptions{FPS: fps, Threads: fps - 1}
		cmd := gateFrameCommand(ctx, bin, "testsrc2=size=64x36:rate=30:duration=3", 0, 2, o)
		args := strings.Join(cmd.Args, " ")
		threads := strconv.Itoa(max(1, o.Threads))
		for _, flag := range []string{"-filter_threads ", "-threads ", "-threads:v "} {
			if !strings.Contains(args, flag+threads+" ") {
				t.Errorf("missing %s%s in %s", flag, threads, args)
			}
		}
		// 合成信号作输入，无需样片和模型。
		cmd.Args = slices.Insert(cmd.Args, slices.Index(cmd.Args, "-i"), "-f", "lavfi")
		got, err := streamGateFrames(ctx, cmd, func(img image.Image) (*FramePose, error) {
			if img.Bounds() != image.Rect(0, 0, 480, 270) {
				t.Errorf("unexpected frame size %v", img.Bounds())
			}
			return &FramePose{}, nil
		})
		cancel()
		if err != nil || len(got) != fps*2 {
			t.Fatalf("fps=%d, frames=%d, err=%v", fps, len(got), err)
		}
	}
}

// 复用 5 fps 时无需另起解码器。源不可读、短窗和近景都不得据此补票。
func TestSecondaryInspect(t *testing.T) {
	t.Setenv("UPLOADER_POSE_SECONDARY", "0")
	if SecondaryEnabled() {
		t.Fatal("复判默认不应开启")
	}
	t.Setenv("UPLOADER_POSE_SECONDARY", "1")
	if !SecondaryEnabled() {
		t.Fatal("未读到专版开关")
	}
	var det gateDetector
	opts := GateOptions{FPS: 5, VisMin: .7, FaceMax: .12}
	data := motionSequence(40)
	frames := make([]*FrameFeatures, 40)
	for i := range data {
		data[i].VisRatio = .9
		frames[i] = &data[i]
	}
	check := func() bool {
		ev, ok := det.inspectWindow(t.Context(), "missing-ffmpeg", "", 8, 8, 8, frames, opts)
		return ok && ev.supportsDance(false)
	}
	if !check() {
		t.Fatal("没有复用已有骨架")
	}
	for i := range data {
		data[i].FaceFrac = .5
	}
	if check() {
		t.Fatal("不应补回近景")
	}
	for i := range data {
		data[i].FaceFrac = .05
	}
	frames = frames[:36]
	if check() {
		t.Fatal("不应采用截断片段")
	}
	opts.FPS = 1
	if check() {
		t.Fatal("抽帧失败不得补票")
	}
}

func TestGateStreamCancelledBeforeSetup(t *testing.T) {
	segs := [][2]int{{1, 2}, {3, 4}}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	kept, dropped, err := FilterSegments(ctx, "", "", segs, GateOptions{}, "", "")
	if !errors.Is(err, context.Canceled) || dropped != 0 || !slices.Equal(kept, segs) {
		t.Fatalf("kept=%v, dropped=%d, err=%v", kept, dropped, err)
	}
}
