package aitools

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"upload/internal/app"
	"upload/internal/storage"
)

func (e *Engine) registerUploadActions() {
	// 1. upload_get_queue
	e.register(ActionSpec{
		Name:        "upload_get_queue",
		Domain:      "upload",
		Title:       "查看上传队列计数",
		Description: "获取上传队列五维实时计数：waiting（等待）、uploading（上传中）、success（成功）、failed（失败）、retrying（重试中）。",
		Scope:       ScopeRead,
		Risk:        RiskRead,
		Handler: func(ctx context.Context, call *CallContext) (*ActionResult, error) {
			if e.deps.BuildQueueData == nil {
				return nil, errInternal("队列状态构建器未注入")
			}
			q := e.deps.BuildQueueData()
			return &ActionResult{OK: true, Summary: "已获取上传队列计数", Data: q}, nil
		},
	})

	// 2. upload_list_live_tasks
	e.register(ActionSpec{
		Name:        "upload_list_live_tasks",
		Domain:      "upload",
		Title:       "查看活跃与近期上传任务",
		Description: "列出当前正在上传/等待中以及近 30 分钟内已结束的上传任务明细（含文件名、进度、实时速度、状态与错误信息）。",
		Scope:       ScopeRead,
		Risk:        RiskRead,
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"status": map[string]any{"type": "string", "description": "可选按状态过滤：uploading / waiting / success / failed"},
				"limit":  map[string]any{"type": "integer", "description": "最多返回条数，默认 50（上限 200）"},
			},
		},
		Handler: func(ctx context.Context, call *CallContext) (*ActionResult, error) {
			var in struct {
				Status string `json:"status"`
				Limit  int    `json:"limit"`
			}
			if err := call.DecodeArgs(&in); err != nil {
				return nil, err
			}
			if in.Limit <= 0 || in.Limit > 200 {
				in.Limit = 50
			}
			stFilter := strings.ToLower(strings.TrimSpace(in.Status))
			cutoff := time.Now().Add(-30 * time.Minute)
			tasks := make([]map[string]any, 0)
			app.LiveTasks.Range(func(_, value interface{}) bool {
				task := value.(*app.Task)
				task.Mu.RLock()
				finishedAt := task.EndTime
				if finishedAt.IsZero() {
					finishedAt = task.CreatedAt
				}
				include := task.Status == "uploading" || task.Status == "waiting" || finishedAt.After(cutoff)
				if include && stFilter != "" && !strings.EqualFold(task.Status, stFilter) {
					include = false
				}
				if include {
					duration := 0
					if !task.EndTime.IsZero() {
						duration = int(task.EndTime.Sub(task.CreatedAt).Seconds())
					}
					tasks = append(tasks, map[string]any{
						"id":        task.ID,
						"filename":  task.Name,
						"path":      task.Path,
						"size":      task.Size,
						"uploaded":  int64(float64(task.Size) * float64(task.Progress) / 100),
						"progress":  task.Progress,
						"speed":     task.Speed,
						"status":    task.Status,
						"error":     task.Error,
						"startTime": task.CreatedAt.UnixMilli(),
						"duration":  duration,
					})
				}
				task.Mu.RUnlock()
				return true
			})
			total := len(tasks)
			if len(tasks) > in.Limit {
				tasks = tasks[:in.Limit]
			}
			return &ActionResult{
				OK:      true,
				Summary: fmt.Sprintf("找到 %d 条活跃/近期上传任务（返回 %d 条）", total, len(tasks)),
				Data:    map[string]any{"total": total, "items": tasks},
			}, nil
		},
	})

	// 3. upload_query_history
	e.register(ActionSpec{
		Name:        "upload_query_history",
		Domain:      "upload",
		Title:       "检索上传历史记录",
		Description: "分页检索历史上传记录，支持按文件名/主播关键字、状态（成功/失败）以及起止时间过滤，并附带聚合统计。",
		Scope:       ScopeRead,
		Risk:        RiskRead,
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"filename":   map[string]any{"type": "string", "description": "文件名或主播名子串"},
				"status":     map[string]any{"type": "string", "description": "状态关键字，如 success / fail / 成功 / 失败"},
				"start_time": map[string]any{"type": "string", "description": "起始时间前缀（如 2026-12-26）"},
				"end_time":   map[string]any{"type": "string", "description": "结束时间前缀（如 2026-12-26 23:59:59）"},
				"page":       map[string]any{"type": "integer", "description": "页码（从 1 开始）"},
				"limit":      map[string]any{"type": "integer", "description": "每页条数，默认 30（上限 200）"},
			},
		},
		Handler: func(ctx context.Context, call *CallContext) (*ActionResult, error) {
			var in struct {
				Filename  string `json:"filename"`
				Status    string `json:"status"`
				StartTime string `json:"start_time"`
				EndTime   string `json:"end_time"`
				Page      int    `json:"page"`
				Limit     int    `json:"limit"`
			}
			if err := call.DecodeArgs(&in); err != nil {
				return nil, err
			}
			if in.Page < 1 {
				in.Page = 1
			}
			if in.Limit <= 0 || in.Limit > 200 {
				in.Limit = 30
			}
			fnL := strings.ToLower(strings.TrimSpace(in.Filename))
			stL := strings.ToLower(strings.TrimSpace(in.Status))
			startT := strings.TrimSpace(in.StartTime)
			endT := strings.TrimSpace(in.EndTime)

			filtered := make([]*storage.HistoryRecord, 0)
			var totalBytes int64
			for _, rec := range app.HistoryStore.Snapshot() {
				if stL != "" && !strings.Contains(strings.ToLower(rec.Status), stL) {
					continue
				}
				if fnL != "" && !strings.Contains(strings.ToLower(rec.Name), fnL) && !strings.Contains(strings.ToLower(rec.LocalPath), fnL) {
					continue
				}
				if startT != "" && rec.UploadTime < startT {
					continue
				}
				if endT != "" && rec.UploadTime > endT {
					continue
				}
				filtered = append(filtered, rec)
				totalBytes += rec.Size
			}
			total := len(filtered)
			start := (in.Page - 1) * in.Limit
			items := make([]map[string]any, 0)
			if start < total {
				end := min(start+in.Limit, total)
				for _, r := range filtered[start:end] {
					items = append(items, map[string]any{
						"time":       r.UploadTime,
						"filename":   r.Name,
						"local_path": r.LocalPath,
						"size":       r.Size,
						"status":     r.Status,
						"error":      r.ErrorMsg,
						"duration":   r.Duration,
					})
				}
			}
			return &ActionResult{
				OK:      true,
				Summary: fmt.Sprintf("匹配上传历史 %d 条（累计 %.2f GB），返回第 %d 页共 %d 条", total, float64(totalBytes)/1073741824, in.Page, len(items)),
				Data: map[string]any{
					"total":       total,
					"total_bytes": totalBytes,
					"page":        in.Page,
					"limit":       in.Limit,
					"items":       items,
				},
			}, nil
		},
	})

	// 4. upload_retry_failed
	e.register(ActionSpec{
		Name:        "upload_retry_failed",
		Domain:      "upload",
		Title:       "重试上传失败队列",
		Description: "重新扫描可重试的失败上传任务；若系统已暂停或未开启自动上传，将明确返回前置条件提示。",
		Scope:       ScopeOperate,
		Risk:        RiskWrite,
		Handler: func(ctx context.Context, call *CallContext) (*ActionResult, error) {
			if !app.IsRunning() {
				return nil, errConflict("系统当前处于暂停状态，无法立即重试失败队列", "请先调用 upload_service_control(action=\"start\") 启动系统后再重试")
			}
			if !e.store.Get().EnableUpload {
				return nil, errConflict("自动上传总开关（enable_upload）当前为关闭状态", "请先调用 config_patch_global(enable_upload=true) 开启自动上传后再重试")
			}
			if call.DryRun {
				return &ActionResult{
					OK:      true,
					DryRun:  true,
					Summary: fmt.Sprintf("[预演] 将触发重扫以重试当前 %d 条失败队列任务", atomic.LoadInt64(&app.QueueFailCount)),
				}, nil
			}
			app.TriggerScan("ai-retry-fail")
			return &ActionResult{
				OK:      true,
				Summary: fmt.Sprintf("已触发重试扫描（当前失败记录数：%d）", atomic.LoadInt64(&app.QueueFailCount)),
			}, nil
		},
	})

	// 5. upload_clear_queue
	e.register(ActionSpec{
		Name:        "upload_clear_queue",
		Domain:      "upload",
		Title:       "清空失败或成功展示队列",
		Description: "清空上传失败任务队列记录或成功展示队列（仅清理内存展示队列，不删除硬盘视频文件）。属于高危操作，受确认闸保护。",
		Scope:       ScopeAdmin,
		Risk:        RiskDestructive,
		InputSchema: map[string]any{
			"type":     "object",
			"required": []string{"target"},
			"properties": map[string]any{
				"target": map[string]any{
					"type":        "string",
					"enum":        []string{"fail", "success"},
					"description": "fail=清空失败队列，success=清空成功展示队列",
				},
			},
		},
		Handler: func(ctx context.Context, call *CallContext) (*ActionResult, error) {
			var in struct {
				Target string `json:"target"`
			}
			if err := call.DecodeArgs(&in); err != nil {
				return nil, err
			}
			target := strings.ToLower(strings.TrimSpace(in.Target))
			if target != "fail" && target != "success" {
				return nil, errInvalidArgs("target 必须为 fail 或 success", "示例：{\"target\":\"fail\"}")
			}
			var count int64
			label := "失败队列"
			if target == "fail" {
				count = atomic.LoadInt64(&app.QueueFailCount)
			} else {
				count = atomic.LoadInt64(&app.QueueSuccessCount)
				label = "成功展示队列"
			}
			if blocked, ok := call.CheckDestructiveConfirm(
				fmt.Sprintf("清空%s（当前 %d 条记录）", label, count),
				map[string]any{"target": target, "count": count},
			); !ok {
				return blocked, nil
			}
			if target == "fail" {
				app.QueueFail = sync.Map{}
				atomic.StoreInt64(&app.QueueFailCount, 0)
			} else {
				app.QueueSuccess = sync.Map{}
				atomic.StoreInt64(&app.QueueSuccessCount, 0)
			}
			return &ActionResult{OK: true, Summary: fmt.Sprintf("已清空%s（原 %d 条记录）", label, count)}, nil
		},
	})
}
