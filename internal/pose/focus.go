package pose

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// 校准名单仅来自已复核样本的汇总，不含房间地址、姓名原文或训练标签。
// 缺失或不合法则沿用通用策略。配置按进程加载，确保并发扫描看到同一份名单。
var focusProfiles = sync.OnceValue(func() map[string]bool {
	path := os.Getenv("UPLOADER_POSE_PROFILES")
	if !filepath.IsAbs(path) {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	return readFocusProfiles(f)
})

func readFocusProfiles(r io.Reader) map[string]bool {
	const limit = 64 << 10
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	var keys []string
	if err != nil || len(data) > limit || json.Unmarshal(data, &keys) != nil {
		return nil
	}
	profiles := make(map[string]bool, len(keys))
	for _, key := range keys {
		if _, err := hex.DecodeString(key); err != nil || len(key) != sha256.Size*2 {
			return nil
		}
		profiles[strings.ToLower(key)] = true
	}
	return profiles
}

func focusSource(src string, profiles map[string]bool) bool {
	if len(profiles) == 0 {
		return false
	}
	dir := filepath.Dir(src)
	anchor := filepath.Base(filepath.Dir(dir))
	if anchor == "." || anchor == "" || !strings.HasPrefix(filepath.Base(src), anchor+"_"+filepath.Base(dir)+"_") {
		return false
	}
	key := sha256.Sum256([]byte(anchor))
	return profiles[hex.EncodeToString(key[:])]
}

// checkHighVotes 只检查仍有机会改变段级结论的完整高分窗。5 fps 输入复用现有
// 骨架。低帧率输入和已有复判共用预算。近景和名单都不能单独成为否决依据。
func checkHighVotes(ctx context.Context, sg [2]int, v segmentVotes, frac float64, budget int, focused bool, check windowCheck) (bool, int) {
	limit := min(2, budget)
	checked := 0
	for i, p := range v.probs {
		if checked >= limit || !canReview(ctx) || float64(v.dance-(limit-checked)) >= frac*float64(len(v.probs)) {
			break
		}
		start := sg[0] + i*8
		if p < quietThreshold || p > 1 || start+8 > sg[1] {
			continue
		}
		ev, ok := check.inspect(ctx, start, 8)
		checked++
		focusTotals.checked.Add(1)
		if !ok || ev.beat {
			continue
		}
		// 对有连续正票的舞段更保守。剪切边缘或短促动作被置零时，没有
		// 完整的静止证据就继续保留原票。
		isolated := (i == 0 || v.probs[i-1] < .5) && (i+1 == len(v.probs) || v.probs[i+1] < .5)
		original := ev.score < .06 && (ev.nearStill || focused && ev.weakStill || isolated && ev.quiet)
		if !original {
			if !ev.isolatedGesture(v.probs, i) {
				continue
			}
			jointTotals.filtered.Add(1)
		}
		v.dance--
		if keep, _ := v.result(frac); !keep {
			focusTotals.rejected.Add(1)
			secondaryTotals.rejected.Add(1)
			return true, checked
		}
	}
	return false, checked
}
