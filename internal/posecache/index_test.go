package posecache

import (
	"encoding/json"
	"os"
	"testing"
)

// 显式指定本机文件才运行，仅读取、不输出片名或特征。
func BenchmarkPoseFeatureIndex(b *testing.B) {
	path := os.Getenv("POSE_BENCH_FEATURE_FILE")
	if path == "" {
		b.Skip("指定 POSE_BENCH_FEATURE_FILE 比较同一文件的首次解析分配量")
	}
	b.Run("FullMap", func(b *testing.B) {
		b.ReportAllocs()
		for range b.N {
			data, err := os.ReadFile(path)
			if err != nil {
				b.Fatal(err)
			}
			var entries map[string]json.RawMessage
			if err := json.Unmarshal(data, &entries); err != nil {
				b.Fatal(err)
			}
			b.ReportMetric(float64(len(entries)), "clips")
		}
	})
	b.Run("Offsets", func(b *testing.B) {
		b.ReportAllocs()
		for range b.N {
			f, err := os.Open(path)
			if err != nil {
				b.Fatal(err)
			}
			entries, err := scanRanges(f)
			f.Close()
			if err != nil {
				b.Fatal(err)
			}
			b.ReportMetric(float64(len(entries)), "clips")
		}
	})
}
