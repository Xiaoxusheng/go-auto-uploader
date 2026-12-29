package pose

import (
	"image"
	"math"
)

// yolov8n-pose 输入和输出均为固定形状。每个候选框包含位置、置信度和 17 个关键点。
const (
	InSize    = 640
	poseRows  = 5 + 17*3
	poseCells = 8400
)

type lbInfo struct {
	scale      float64
	padX, padY float64
}

func letterbox(w, h, size int) lbInfo {
	s := math.Min(float64(size)/float64(w), float64(size)/float64(h))
	return lbInfo{scale: s,
		padX: (float64(size) - float64(w)*s) / 2,
		padY: (float64(size) - float64(h)*s) / 2}
}

type pixelMapping struct{ src, dst int }

// 沿用旧版正向映射。缩小时同一个目标像素由最后写入的源像素决定，
// 放大时跳过的列仍保留灰色，避免改动已定标模型的输入。
func mapAxis(buf *[InSize]pixelMapping, start, size int, scale, pad float64) []pixelMapping {
	n := 0
	for i := 0; i < size; i++ {
		dst := int(float64(i)*scale + pad)
		if n == 0 || buf[n-1].dst != dst {
			n++
		}
		buf[n-1] = pixelMapping{start + i, dst}
	}
	return buf[:n]
}

// fillPoseInput 将帧写入复用的 CHW 张量，优先处理 JPEG 解码得到的 YCbCr，
// 避免经 image.Image.At 为每个像素分配一个颜色对象。
func fillPoseInput(data []float32, img image.Image) lbInfo {
	b := img.Bounds()
	lb := letterbox(b.Dx(), b.Dy(), InSize)
	for i := range data {
		data[i] = 114.0 / 255.0
	}
	var xb, yb [InSize]pixelMapping
	xs := mapAxis(&xb, b.Min.X, b.Dx(), lb.scale, lb.padX)
	ys := mapAxis(&yb, b.Min.Y, b.Dy(), lb.scale, lb.padY)
	const area = InSize * InSize
	for _, y := range ys {
		row := y.dst * InSize
		for _, x := range xs {
			var r, g, bl uint32
			switch im := img.(type) {
			case *image.YCbCr:
				r, g, bl, _ = im.YCbCrAt(x.src, y.src).RGBA()
			case *image.RGBA:
				r, g, bl, _ = im.RGBAAt(x.src, y.src).RGBA()
			default:
				r, g, bl, _ = img.At(x.src, y.src).RGBA()
			}
			i := row + x.dst
			data[i] = float32(r>>8) / 255
			data[area+i] = float32(g>>8) / 255
			data[2*area+i] = float32(bl>>8) / 255
		}
	}
	return lb
}

// 只消费最高置信度的人。原排序和 NMS 总是保留第一名，同分时取最早的候选。
func decodeYOLOPose(out []float32, lb lbInfo) *FramePose {
	best := -1
	var score float32
	for i, conf := range out[4*poseCells : 5*poseCells] {
		if conf >= 0.25 && conf > score {
			best, score = i, conf
		}
	}
	if best < 0 {
		return &FramePose{}
	}
	p := &FramePose{Detected: true, Conf: float64(score)}
	for k := range p.Kpts {
		i := (5+3*k)*poseCells + best
		p.Kpts[k] = Landmark{
			X:    (float64(out[i]) - lb.padX) / lb.scale,
			Y:    (float64(out[i+poseCells]) - lb.padY) / lb.scale,
			Conf: float64(out[i+2*poseCells]),
		}
	}
	return p
}
