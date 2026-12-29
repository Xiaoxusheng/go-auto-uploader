package pose

import (
	"context"
	"time"
)

// bridgeSegments 只接续同一原片中已保留的相邻两段。edges 记录各段原始首尾
// 完整窗的概率，缺失时不能依靠复判或上次接续的结果生成新锚点。
func bridgeSegments(ctx context.Context, kept [][2]int, edges map[[2]int][2]float64, maxDuration, budget int, check windowCheck) (merged [][2]int, checked int) {
	if len(kept) < 2 || len(edges) < 2 || check == nil || budget <= 0 {
		return kept, 0
	}
	merged = make([][2]int, 0, len(kept))
	for i := 0; i < len(kept); i++ {
		if i+1 == len(kept) || checked >= budget || ctx.Err() != nil {
			return append(merged, kept[i:]...), checked
		}
		left, right := kept[i], kept[i+1]
		merged = append(merged, left)
		gap := right[0] - left[1]
		if left[0] < 0 || left[1]-left[0] < 8 || right[1]-right[0] < 8 || gap < 1 || gap > 16 ||
			maxDuration > 0 && right[1]-left[0] > maxDuration {
			continue
		}
		end, start := edges[left][1], edges[right][0]
		if !(end >= .70 && end <= 1 && start >= .70 && start <= 1) {
			continue
		}
		// 短缺口居中补足上下文。长缺口从两端向内取窗，最多重叠 7 秒，不留空隙。
		starts := []int{left[1] - max(0, 8-gap)/2}
		if gap > 8 {
			starts = append(starts, right[0]-8)
		}
		if len(starts) > budget-checked {
			continue
		}
		confirmed := true
		for j, offset := range starts {
			deadline, limited := ctx.Deadline()
			if ctx.Err() != nil || limited && time.Until(deadline) <= time.Duration(len(starts)-j)*reviewTimeout() {
				confirmed = false
				break
			}
			child, cancel := context.WithTimeout(ctx, reviewTimeout())
			ev, ok := check(child, offset, 8)
			checked++
			confirmed = ok && child.Err() == nil && ev.supportsDance(true)
			cancel()
			if !confirmed {
				break
			}
		}
		if confirmed && ctx.Err() == nil {
			merged[len(merged)-1][1] = right[1]
			i++ // 已接续的左右两段都不再参与下一对。
		}
	}
	return merged, checked
}
