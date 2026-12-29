//go:build cgo

package pose

import (
	"image"
	"os"
	"testing"
)

// 使用相同的合成帧对比推理成本，不依赖录像或训练集。
func BenchmarkDetectorFrame(b *testing.B) {
	lib, model := os.Getenv("POSE_TEST_LIB"), os.Getenv("POSE_TEST_MODEL")
	if lib == "" || model == "" {
		b.Skip("需设置 POSE_TEST_LIB 与 POSE_TEST_MODEL")
	}
	d, err := NewDetector(lib, model)
	if err != nil {
		b.Fatal(err)
	}
	defer d.Close()
	img := image.NewYCbCr(image.Rect(0, 0, 480, 854), image.YCbCrSubsampleRatio420)
	for i := range img.Y {
		img.Y[i] = byte(i/480 + i%480)
	}
	for i := range img.Cb {
		img.Cb[i], img.Cr[i] = 128, 128
	}
	if _, err := d.DetectImage(img); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := d.DetectImage(img); err != nil {
			b.Fatal(err)
		}
	}
	b.StopTimer()
}
