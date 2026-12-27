package app

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"upload/internal/fsutil"
)

// HighlightResultItem 单条高光分析历史记录（供 AI 查询与排障）。
type HighlightResultItem struct {
	ClipKey    string `json:"clip_key"`
	ClipName   string `json:"clip_name"`
	AnalyzedAt string `json:"analyzed_at"`
	Status     string `json:"status"` // "produced" | "empty" | "failed" | "retrying"
	Segments   int    `json:"segments"`
	Output     string `json:"output,omitempty"`
	Size       int64  `json:"size,omitempty"`
	Err        string `json:"err,omitempty"`
	Attempts   int    `json:"attempts,omitempty"`
	Rounds     int    `json:"rounds,omitempty"`
	Total      int    `json:"total,omitempty"`
}

// HighlightResultsList 查询 highlight_status.json 历史分析结果（按时间倒序）。
func HighlightResultsList(keyword, status string, limit int) ([]HighlightResultItem, int) {
	highlightStateLoad()
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	kw := strings.ToLower(strings.TrimSpace(keyword))
	st := strings.ToLower(strings.TrimSpace(status))

	highlightMu.Lock()
	all := make([]HighlightResultItem, 0, len(highlightState))
	for k, e := range highlightState {
		base := filepath.Base(k)
		itemStatus := "empty"
		switch {
		case e.Output != "":
			itemStatus = "produced"
		case e.Err != "" && highlightConcluded(e):
			itemStatus = "failed"
		case e.Err != "":
			itemStatus = "retrying"
		}
		if kw != "" && !strings.Contains(strings.ToLower(k), kw) {
			continue
		}
		if st != "" && itemStatus != st {
			continue
		}
		all = append(all, HighlightResultItem{
			ClipKey:    k,
			ClipName:   base,
			AnalyzedAt: e.AnalyzedAt,
			Status:     itemStatus,
			Segments:   e.Segments,
			Output:     e.Output,
			Size:       e.Size,
			Err:        e.Err,
			Attempts:   e.Attempts,
			Rounds:     e.Rounds,
			Total:      e.Total,
		})
	}
	highlightMu.Unlock()

	sort.Slice(all, func(i, j int) bool {
		if all[i].AnalyzedAt != all[j].AnalyzedAt {
			return all[i].AnalyzedAt > all[j].AnalyzedAt
		}
		return all[i].ClipKey > all[j].ClipKey
	})
	total := len(all)
	if len(all) > limit {
		all = all[:limit]
	}
	return all, total
}

// HighlightRetryClip 重置指定切片的失败/冷却记录，使其在下一轮扫描立即重新入队分析。
// clip 支持完整路径、去扩展名 key 或切片文件名子串（仅精确命中 1 条时操作）。
func HighlightRetryClip(clip string) (string, error) {
	clip = strings.TrimSpace(clip)
	if clip == "" {
		return "", fmt.Errorf("clip 不能为空")
	}
	highlightStateLoad()

	highlightStateSaveMu.Lock()
	defer highlightStateSaveMu.Unlock()

	highlightMu.Lock()
	targetKey := ""
	normKey := highlightStateKey(clip)
	if _, ok := highlightState[normKey]; ok {
		targetKey = normKey
	} else {
		lower := strings.ToLower(clip)
		var matches []string
		for k := range highlightState {
			if strings.EqualFold(filepath.Base(k), clip) || strings.Contains(strings.ToLower(k), lower) {
				matches = append(matches, k)
			}
		}
		if len(matches) == 1 {
			targetKey = matches[0]
		} else if len(matches) > 1 {
			highlightMu.Unlock()
			return "", fmt.Errorf("匹配到 %d 条切片记录，请提供更精确的文件名", len(matches))
		}
	}
	if targetKey == "" {
		highlightMu.Unlock()
		return "", fmt.Errorf("未在高光状态库中找到切片 %q", clip)
	}
	// 检查源片是否仍存在（.ts 或 .mp4）
	exists := false
	for _, cand := range []string{targetKey + ".ts", targetKey + ".mp4", targetKey} {
		if _, err := os.Stat(cand); err == nil {
			exists = true
			break
		}
	}
	if !exists {
		highlightMu.Unlock()
		return "", fmt.Errorf("切片 %q 对应的本地源文件已不存在，无法重跑分析", targetKey)
	}
	delete(highlightState, targetKey)
	data, err := json.MarshalIndent(highlightState, "", "  ")
	pos := highlightStatePos
	highlightMu.Unlock()

	if err != nil {
		return "", err
	}
	if pos != "" {
		if werr := fsutil.AtomicWrite(pos, data, 0o644); werr != nil {
			return "", fmt.Errorf("写回高光状态失败: %w", werr)
		}
	}
	// 更新心跳提醒高光调度尽快处理
	_ = time.Now()
	return targetKey, nil
}
