package pose

import (
	"image"
	"math"
	"slices"
	"testing"
)

// 以原逐像素实现为基线，覆盖缩放、非零起点、通道顺序与上一帧残留。
func TestPoseInputParity(t *testing.T) {
	frame := image.NewYCbCr(image.Rect(0, 0, 484, 860), image.YCbCrSubsampleRatio420)
	rgba := image.NewRGBA(image.Rect(-3, 2, 797, 452))
	gray := image.NewGray(image.Rect(3, 10, 103, 210))
	for _, pix := range [][]byte{frame.Y, frame.Cb, frame.Cr, rgba.Pix, gray.Pix} {
		for i := range pix {
			pix[i] = byte(i*23 + i/211)
		}
	}
	const area = InSize * InSize
	got := make([]float32, 3*area)
	want := make([]float32, len(got))
	for _, img := range []image.Image{frame.SubImage(image.Rect(2, 3, 482, 857)), rgba, gray} {
		b := img.Bounds()
		lb := letterbox(b.Dx(), b.Dy(), InSize)
		for i := range want {
			want[i] = 114.0 / 255.0
		}
		for y := 0; y < b.Dy(); y++ {
			for x := 0; x < b.Dx(); x++ {
				pos := int(float64(y)*lb.scale+lb.padY)*InSize + int(float64(x)*lb.scale+lb.padX)
				r, g, bl, _ := img.At(x+b.Min.X, y+b.Min.Y).RGBA()
				want[pos] = float32(r>>8) / 255
				want[area+pos] = float32(g>>8) / 255
				want[2*area+pos] = float32(bl>>8) / 255
			}
		}
		if fillPoseInput(got, img) != lb || !slices.Equal(got, want) {
			t.Fatalf("预处理与基线不一致 %T %v", img, b)
		}
	}
}

func TestDecodePoseHighestScore(t *testing.T) {
	out := make([]float32, poseRows*poseCells)
	lb := lbInfo{scale: 0.5, padX: 1, padY: 2}
	scores := out[4*poseCells : 5*poseCells]
	scores[0], scores[1] = float32(math.NaN()), 0.249
	if decodeYOLOPose(out, lb).Detected {
		t.Fatal("无有效候选")
	}
	scores[2] = 0.25
	if !decodeYOLOPose(out, lb).Detected {
		t.Fatal("应包含恰好达到阈值的候选")
	}
	scores[3], scores[poseCells-1] = 0.75, 0.75
	for k := 0; k < 17; k++ {
		i := (5+3*k)*poseCells + 3
		out[i], out[i+poseCells], out[i+2*poseCells] = float32(k+5), float32(k+6), 0.5
	}
	got := decodeYOLOPose(out, lb)
	if !got.Detected || got.Conf != 0.75 {
		t.Fatal("最大置信度选择错误")
	}
	for k, p := range got.Kpts {
		if p.X != float64(2*k+8) || p.Y != p.X || p.Conf != 0.5 {
			t.Fatalf("关键点 %d 异常 %+v", k, p)
		}
	}
}
