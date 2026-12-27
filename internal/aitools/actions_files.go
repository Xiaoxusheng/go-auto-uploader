package aitools

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"upload/internal/recorder"
)

type recordingFileItem struct {
	Root      string `json:"root"`
	Anchor    string `json:"anchor"`
	Date      string `json:"date,omitempty"`
	Kind      string `json:"kind"` // video | highlight | danmaku | flaw | temp | screenshot
	Name      string `json:"name"`
	RelPath   string `json:"rel_path"`
	SizeBytes int64  `json:"size_bytes"`
	ModTime   string `json:"mod_time"`
}

func classifyRecordingFile(relPath string) string {
	slash := filepath.ToSlash(relPath)
	lower := strings.ToLower(slash)
	if strings.Contains(lower, "/screenshots/") {
		return "screenshot"
	}
	switch {
	case strings.HasSuffix(lower, ".flaw"):
		return "flaw"
	case strings.HasSuffix(lower, ".tmp"), strings.HasSuffix(lower, ".part"):
		return "temp"
	case strings.HasSuffix(lower, ".xml"), strings.HasSuffix(lower, ".ass"):
		return "danmaku"
	case strings.Contains(lower, "_hl_") || strings.Contains(lower, "/highlights/") || strings.Contains(lower, "highlight"):
		if strings.HasSuffix(lower, ".mp4") || strings.HasSuffix(lower, ".ts") || strings.HasSuffix(lower, ".flv") || strings.HasSuffix(lower, ".mkv") {
			return "highlight"
		}
	case strings.HasSuffix(lower, ".mp4"), strings.HasSuffix(lower, ".ts"), strings.HasSuffix(lower, ".flv"), strings.HasSuffix(lower, ".mkv"):
		return "video"
	}
	return "other"
}

func (e *Engine) registerFileActions() {
	// 1. files_list_recordings
	e.register(ActionSpec{
		Name:        "files_list_recordings",
		Domain:      "files",
		Title:       "检索本地录制产物与坏分片列表",
		Description: "安全遍历已配置的录制主目录与备选目录（严格限制在录制根目录内，禁止路径穿越），支持按主播名、日期（YYYY-MM-DD）、文件类型（video/highlight/danmaku/flaw/temp/screenshot）筛选。",
		Scope:       ScopeRead,
		Risk:        RiskRead,
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"anchor": map[string]any{"type": "string", "description": "主播目录名子串过滤"},
				"date":   map[string]any{"type": "string", "description": "日期目录过滤，如 2026-12-26"},
				"kind":   map[string]any{"type": "string", "enum": []string{"video", "highlight", "danmaku", "flaw", "temp", "screenshot"}, "description": "文件类型过滤"},
				"limit":  map[string]any{"type": "integer", "description": "最多返回条数，默认 100（上限 300）"},
			},
		},
		Handler: func(ctx context.Context, call *CallContext) (*ActionResult, error) {
			var in struct {
				Anchor string `json:"anchor"`
				Date   string `json:"date"`
				Kind   string `json:"kind"`
				Limit  int    `json:"limit"`
			}
			if err := call.DecodeArgs(&in); err != nil {
				return nil, err
			}
			if in.Limit <= 0 || in.Limit > 300 {
				in.Limit = 100
			}
			anchorL := strings.ToLower(strings.TrimSpace(in.Anchor))
			dateF := strings.TrimSpace(in.Date)
			kindF := strings.ToLower(strings.TrimSpace(in.Kind))

			items := make([]recordingFileItem, 0)
			var totalBytes int64
			for _, root := range recorder.RecordRoots() {
				cleanRoot := filepath.Clean(root)
				if _, err := os.Stat(cleanRoot); err != nil {
					continue
				}
				_ = filepath.WalkDir(cleanRoot, func(p string, d fs.DirEntry, err error) error {
					if err != nil || d == nil || d.IsDir() {
						return nil
					}
					rel, rerr := filepath.Rel(cleanRoot, p)
					if rerr != nil {
						return nil
					}
					parts := strings.Split(filepath.ToSlash(rel), "/")
					anchorName := ""
					dateStr := ""
					if len(parts) >= 2 {
						anchorName = parts[0]
					}
					if len(parts) >= 3 && len(parts[1]) == 10 && parts[1][4] == '-' && parts[1][7] == '-' {
						dateStr = parts[1]
					}
					kind := classifyRecordingFile(rel)
					if kind == "other" {
						return nil
					}
					if anchorL != "" && !strings.Contains(strings.ToLower(anchorName), anchorL) && !strings.Contains(strings.ToLower(d.Name()), anchorL) {
						return nil
					}
					if dateF != "" && dateStr != dateF && !strings.Contains(d.Name(), dateF) {
						return nil
					}
					if kindF != "" && kind != kindF {
						return nil
					}
					fi, serr := d.Info()
					if serr != nil {
						return nil
					}
					totalBytes += fi.Size()
					items = append(items, recordingFileItem{
						Root:      cleanRoot,
						Anchor:    anchorName,
						Date:      dateStr,
						Kind:      kind,
						Name:      d.Name(),
						RelPath:   filepath.ToSlash(rel),
						SizeBytes: fi.Size(),
						ModTime:   fi.ModTime().Format("2006-01-02 15:04:05"),
					})
					return nil
				})
			}
			sort.Slice(items, func(i, j int) bool { return items[i].ModTime > items[j].ModTime })
			total := len(items)
			if len(items) > in.Limit {
				items = items[:in.Limit]
			}
			return &ActionResult{
				OK:      true,
				Summary: fmt.Sprintf("共找到 %d 个录像产物（合计 %.2f GB），返回最新 %d 条", total, float64(totalBytes)/1073741824, len(items)),
				Data:    map[string]any{"total": total, "total_bytes": totalBytes, "items": items},
			}, nil
		},
	})

	// 2. files_cleanup_junk
	e.register(ActionSpec{
		Name:        "files_cleanup_junk",
		Domain:      "files",
		Title:       "安全清理花屏坏分片与临时残留文件",
		Description: "仅清理录制根目录白名单内的无用垃圾（.flaw 花屏坏分片与超过 min_age_minutes 未写入的 .tmp/.part 残留），绝对不会删除任何正常录像。属于高危磁盘写操作，受确认闸保护，支持先 dry_run 计算释放空间。",
		Scope:       ScopeAdmin,
		Risk:        RiskDestructive,
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"types": map[string]any{
					"type":        "array",
					"items":       map[string]any{"type": "string", "enum": []string{"flaw", "temp"}},
					"description": "要清理的垃圾类型，默认 [\"flaw\", \"temp\"]",
				},
				"min_age_minutes": map[string]any{"type": "integer", "description": "只清理超过多少分钟未修改的文件，默认 60（防止误删正在写入的临时文件）"},
				"anchor":          map[string]any{"type": "string", "description": "可选限定主播目录子串"},
			},
		},
		Handler: func(ctx context.Context, call *CallContext) (*ActionResult, error) {
			var in struct {
				Types         []string `json:"types"`
				MinAgeMinutes int      `json:"min_age_minutes"`
				Anchor        string   `json:"anchor"`
			}
			if err := call.DecodeArgs(&in); err != nil {
				return nil, err
			}
			if len(in.Types) == 0 {
				in.Types = []string{"flaw", "temp"}
			}
			allowFlaw, allowTemp := false, false
			for _, t := range in.Types {
				switch strings.ToLower(strings.TrimSpace(t)) {
				case "flaw":
					allowFlaw = true
				case "temp":
					allowTemp = true
				default:
					return nil, errInvalidArgs(fmt.Sprintf("禁止清理类型 %q", t), "安全限制仅允许清理 flaw（花屏坏分片）与 temp（.tmp/.part 残留）")
				}
			}
			if in.MinAgeMinutes < 10 {
				in.MinAgeMinutes = 60
			}
			cutoff := time.Now().Add(-time.Duration(in.MinAgeMinutes) * time.Minute)
			anchorL := strings.ToLower(strings.TrimSpace(in.Anchor))

			type candidate struct {
				Path     string `json:"path"`
				Kind     string `json:"kind"`
				Bytes    int64  `json:"bytes"`
				Modified int64  `json:"modified"`
				info     fs.FileInfo
			}
			targets := make([]candidate, 0)
			var reclaimBytes int64

			for _, root := range recorder.RecordRoots() {
				cleanRoot := filepath.Clean(root)
				if _, err := os.Stat(cleanRoot); err != nil {
					continue
				}
				_ = filepath.WalkDir(cleanRoot, func(p string, d fs.DirEntry, err error) error {
					if err != nil || d == nil || d.IsDir() {
						return nil
					}
					lower := strings.ToLower(d.Name())
					kind := ""
					if allowFlaw && strings.HasSuffix(lower, ".flaw") {
						kind = "flaw"
					} else if allowTemp && (strings.HasSuffix(lower, ".tmp") || strings.HasSuffix(lower, ".part")) {
						kind = "temp"
					}
					if kind == "" {
						return nil
					}
					if anchorL != "" && !strings.Contains(strings.ToLower(p), anchorL) {
						return nil
					}
					fi, serr := d.Info()
					if serr != nil || !fi.Mode().IsRegular() || fi.ModTime().After(cutoff) {
						return nil
					}
					targets = append(targets, candidate{Path: p, Kind: kind, Bytes: fi.Size(), Modified: fi.ModTime().UnixNano(), info: fi})
					reclaimBytes += fi.Size()
					return nil
				})
			}

			if len(targets) == 0 {
				return &ActionResult{OK: true, Summary: "未发现满足条件的花屏坏分片或过期临时残留", Data: map[string]any{"count": 0, "reclaim_bytes": 0}}, nil
			}

			previewList := make([]string, 0, min(20, len(targets)))
			for i := 0; i < len(targets) && i < 20; i++ {
				previewList = append(previewList, filepath.Base(targets[i].Path))
			}
			impact := map[string]any{
				"file_count":    len(targets),
				"reclaim_bytes": reclaimBytes,
				"reclaim_mb":    fmt.Sprintf("%.2f MB", float64(reclaimBytes)/1048576),
				"sample_files":  previewList,
			}
			if blocked, ok := call.confirmTargets(
				fmt.Sprintf("永久删除 %d 个垃圾残留文件，预计释放 %.2f MB", len(targets), float64(reclaimBytes)/1048576),
				impact, targets,
			); !ok {
				return blocked, nil
			}

			deleted := 0
			var freed int64
			errs := make([]string, 0)
			for _, t := range targets {
				fi, statErr := os.Lstat(t.Path)
				if statErr != nil || !os.SameFile(fi, t.info) || !fi.Mode().IsRegular() || fi.Size() != t.Bytes || fi.ModTime().UnixNano() != t.Modified {
					errs = append(errs, fmt.Sprintf("%s: 文件发生变化，已跳过", filepath.Base(t.Path)))
					continue
				}
				if err := os.Remove(t.Path); err != nil {
					errs = append(errs, fmt.Sprintf("%s: %v", filepath.Base(t.Path), err))
				} else {
					deleted++
					freed += t.Bytes
				}
			}
			return &ActionResult{
				OK:      len(errs) == 0,
				Summary: fmt.Sprintf("清理完成：已删除 %d / %d 个垃圾文件，释放 %.2f MB", deleted, len(targets), float64(freed)/1048576),
				Data:    map[string]any{"deleted": deleted, "freed_bytes": freed, "errors": errs},
			}, nil
		},
	})
}
