package client

import (
	"encoding/json"

	"upload/internal/config"
)

// 本文件是 ucli 侧的数据传输对象。
//
// 带「镜像」注释的结构对应服务端的真实类型。ucli 刻意不 import internal/recorder 与
// internal/app——它们会把 chromedp/cdproto 整套拖进二进制，体积远超预期——所以在这里
// 按服务端的 json tag 原样声明，并由 types_compat_test.go 反射比对，任何一侧改字段都会让测试失败。
// 不带注释的结构对应服务端用 map 手写键的接口，键名见 api/http/handlers.go、server.go。

// BuiltinTask 内置录制任务快照（镜像 recorder.BuiltinTaskStatus）。
type BuiltinTask struct {
	Platform   string `json:"platform"`
	RoomID     string `json:"room_id"`
	AnchorName string `json:"anchor_name"`
	Avatar     string `json:"avatar"`
	Quality    string `json:"quality"`
	Status     string `json:"status"`
	UpdateTime string `json:"update_time"`
	IsPaused   bool   `json:"is_paused"`
	FileSize   string `json:"file_size"`
	Duration   string `json:"duration"`
	Record     bool   `json:"record"`
	Screenshot bool   `json:"screenshot"`
	// ShotInterval 单主播截图间隔（秒），0 = 跟随全局。
	ShotInterval int `json:"shot_interval"`
	// Watermark 水印三态：0=跟随全局，1=强制开，2=强制关。
	Watermark int `json:"watermark"`
	// QualityOverride 单主播画质覆盖：空 = 跟随全局。
	QualityOverride string `json:"quality_override"`
	// MaxDuration 单场最长录制时长（分钟），0 = 不限制。
	MaxDuration int `json:"max_duration"`
	// SegmentTime 单主播切片时长（分钟），0 = 跟随全局。
	SegmentTime int `json:"segment_time"`
	// Window 录制时段 "HH:MM-HH:MM"，空 = 全天。
	Window string `json:"window"`
	// Highlight 高光切片三态。
	Highlight int `json:"highlight"`
	// HighlightOnly 只传高光三态：0=跟随全局，1=只传高光，2=原片与高光都传。
	HighlightOnly int    `json:"highlight_only"`
	TitleBlock    string `json:"title_block,omitempty"`
	// Danmaku 弹幕录制三态。
	Danmaku int `json:"danmaku"`

	// —— 运行时可观测指标 ——
	Bitrate        string `json:"bitrate,omitempty"`
	LiveTitle      string `json:"live_title,omitempty"`
	LastError      string `json:"last_error,omitempty"`
	FlawCount      int    `json:"flaw_count,omitempty"`
	ReconnectCount int    `json:"reconnect_count,omitempty"`
	DanmakuCount   int    `json:"danmaku_count,omitempty"`
}

// Key 任务在服务端的唯一键 Platform_RoomID。
func (t BuiltinTask) Key() string { return t.Platform + "_" + t.RoomID }

// CookieHealth 单平台 Cookie 健康快照（镜像 recorder.CookieHealth）。
// State: ok / invalid / suspect / unknown。
type CookieHealth struct {
	Platform  string `json:"platform"`
	State     string `json:"state"`
	Reason    string `json:"reason"`
	CheckedAt string `json:"checked_at"`
}

// AnchorStat 单主播录制占用统计（镜像 recorder.AnchorStat）。
type AnchorStat struct {
	Anchor     string `json:"anchor"`
	SizeBytes  int64  `json:"size_bytes"`
	Size       string `json:"size"`
	Files      int    `json:"files"`
	Days       int    `json:"days"`
	LastRecord string `json:"last_record"`
}

// DailyStat 单日录制量（镜像 recorder.DailyStat）。
type DailyStat struct {
	Date  string `json:"date"`
	Bytes int64  `json:"bytes"`
	Files int    `json:"files"`
}

// RecorderStats 录制统计快照（镜像 recorder.RecorderStats）。
type RecorderStats struct {
	TotalSize   string       `json:"total_size"`
	TotalBytes  int64        `json:"total_bytes"`
	TotalFiles  int          `json:"total_files"`
	Anchors     []AnchorStat `json:"anchors"`
	Daily       []DailyStat  `json:"daily"`
	GeneratedAt string       `json:"generated_at"`
}

// HighlightQueueItem 高光待分析队头（镜像 app.HighlightQueueItem）。
type HighlightQueueItem struct {
	Clip     string `json:"clip"`
	Streamer string `json:"streamer"`
	AgeMin   int    `json:"age_min"`
	Claimed  bool   `json:"claimed"`
}

// HighlightCurrent 正在分析的高光切片（镜像 app.HighlightCurrent）。
type HighlightCurrent struct {
	Clip       string `json:"clip,omitempty"`
	Streamer   string `json:"streamer,omitempty"`
	Stage      string `json:"stage,omitempty"`
	ElapsedSec int    `json:"elapsed_sec,omitempty"`
}

// HighlightDoneItem 最近一个有定论的高光切片（镜像 app.HighlightDoneItem）。
type HighlightDoneItem struct {
	Clip       string  `json:"clip"`
	Streamer   string  `json:"streamer"`
	Segments   int     `json:"segments"`
	Output     string  `json:"output,omitempty"`
	SizeMB     float64 `json:"size_mb,omitempty"`
	Err        string  `json:"err,omitempty"`
	AnalyzedAt string  `json:"analyzed_at"`
}

// HighlightToday 高光当日统计（镜像 app.HighlightToday）。
type HighlightToday struct {
	Analyzed   int `json:"analyzed"`
	Highlights int `json:"highlights"`
	Segments   int `json:"segments"`
	Failed     int `json:"failed"`
}

// HighlightSnapshot 高光判定实时队列快照（镜像 app.HighlightQueueSnapshot）。
type HighlightSnapshot struct {
	Enabled         bool                 `json:"enabled"`
	Running         bool                 `json:"running"`
	GateEnabled     bool                 `json:"gate_enabled"`
	Pending         int                  `json:"pending"`
	QueueHead       []HighlightQueueItem `json:"queue_head"`
	Current         HighlightCurrent     `json:"current"`
	Currents        []HighlightCurrent   `json:"currents"`
	Today           HighlightToday       `json:"today"`
	RecentDone      []HighlightDoneItem  `json:"recent_done"`
	Workers         int                  `json:"workers"`
	LastPass        string               `json:"last_pass"`
	ScanIntervalMin int                  `json:"scan_interval_min"`
}

// —— 以下对应服务端用 map 手写键的响应 ——

// SystemStatus GET /api/v1/status 与 WS systemStatus。
type SystemStatus struct {
	Running          bool        `json:"running"`
	TokenValid       bool        `json:"tokenValid"`
	Workers          int         `json:"workers"`
	ActiveWorkers    int64       `json:"activeWorkers,omitempty"`
	PoolWorkers      int32       `json:"poolWorkers,omitempty"`
	Dirs             []DirStatus `json:"dirs"`
	ScanningInterval int         `json:"scanningInterval"`
	DynamicInterval  int         `json:"dynamicInterval"`
	// NextScanTime 下次扫描的 Unix 秒；0 表示未排期。
	NextScanTime int64 `json:"nextScanTime"`
	// Rate 当前生效限速（MB/s），0 = 不限速。
	Rate      int   `json:"rate"`
	DayRate   int   `json:"dayRate"`
	NightRate int   `json:"nightRate"`
	Uptime    int64 `json:"uptime"`
	DiskFree  int64 `json:"diskFree"`
	FFmpegMem int64 `json:"ffmpegMem"`
}

// DirStatus 监控目录状态；时间戳为 Unix 毫秒。
type DirStatus struct {
	Path          string `json:"path"`
	TotalFiles    int    `json:"totalFiles"`
	UploadedFiles int    `json:"uploadedFiles"`
	PendingFiles  int    `json:"pendingFiles"`
	TotalSize     int64  `json:"totalSize"`
	UploadedSize  int64  `json:"uploadedSize"`
	LastScanTime  int64  `json:"lastScanTime"`
}

// QueueStatus 上传队列五维计数。
type QueueStatus struct {
	Waiting   int64 `json:"waiting"`
	Uploading int64 `json:"uploading"`
	Success   int64 `json:"success"`
	Failed    int64 `json:"failed"`
	Retrying  int64 `json:"retrying"`
}

// TrendPoint 单日上传量；Size 单位 GB。
type TrendPoint struct {
	Date  string  `json:"date"`
	Size  float64 `json:"size"`
	Count int     `json:"count"`
}

// StreamerRank 主播上传排行条目；Size 单位 GB。
type StreamerRank struct {
	Name string  `json:"name"`
	Size float64 `json:"size"`
}

// StatsTrend 近 7 日上传趋势与主播 Top5（GET /api/v1/stats/trend 与 WS statsTrend）。
type StatsTrend struct {
	Trend []TrendPoint   `json:"trend"`
	Rank  []StreamerRank `json:"rank"`
}

// UploadTask 上传任务（实时列表、历史列表、WS uploadProgress 共用）。
// Status 取值：pending / uploading / success / failed / retrying。
type UploadTask struct {
	ID       string `json:"id"`
	Filename string `json:"filename"`
	Path     string `json:"path"`
	Size     int64  `json:"size"`
	Uploaded int64  `json:"uploaded"`
	Speed    int64  `json:"speed"`
	Status   string `json:"status"`
	Error    string `json:"error"`
	// StartTime 开始时刻 Unix 毫秒。
	StartTime int64 `json:"startTime"`
	// Duration 耗时（秒）。
	Duration int `json:"duration"`
}

// TaskDone 单文件上传结束（WS taskDone）。
type TaskDone struct {
	ID       string `json:"id"`
	Status   string `json:"status"`
	Size     int64  `json:"size"`
	Error    string `json:"error"`
	Progress int    `json:"progress"`
}

// Page 分页响应。
type Page[T any] struct {
	Items []T `json:"items"`
	Total int `json:"total"`
}

// Streamer 外置录制引擎名单条目。
type Streamer struct {
	URL    string `json:"url"`
	Name   string `json:"name"`
	Active bool   `json:"active"`
}

// ScanStarted / ScanFinished 扫描起止事件。
type ScanStarted struct {
	Time     int64    `json:"time"`
	Dirs     []string `json:"dirs"`
	Interval int64    `json:"interval"`
	Workers  int      `json:"workers"`
	Trigger  string   `json:"trigger"`
}

type ScanFinished struct {
	Time  int64 `json:"time"`
	Added int   `json:"added"`
}

// SystemAlert 熔断 / 目录异常 / 存储溢出告警。
type SystemAlert struct {
	Level   string `json:"level"`
	Title   string `json:"title"`
	Message string `json:"message"`
	Time    string `json:"time"`
}

// RemotePathCheck OpenList 远端根目录预检结果。
type RemotePathCheck struct {
	OK               bool   `json:"ok"`
	Exists           bool   `json:"exists"`
	MountOK          bool   `json:"mount_ok"`
	ResolvedBase     string `json:"resolved_base"`
	ResolvedSafeBase string `json:"resolved_safe_base"`
	Message          string `json:"message"`
}

// PoseClip 片池里的单个训练切片。
type PoseClip struct {
	Clip    string `json:"clip"`
	Prior   string `json:"prior"`
	Seconds int    `json:"seconds"`
	Dance   int    `json:"dance"`
	Closeup int    `json:"closeup"`
	None    int    `json:"none"`
	Other   int    `json:"other"`
	Model   bool   `json:"model"`
	Thumb   bool   `json:"thumb"`
}

// PoseWindow 单个 8s 窗的姿态特征与预标结果。
type PoseWindow struct {
	S     int     `json:"s"`
	Det   float64 `json:"det"`
	Vis   float64 `json:"vis"`
	Face  float64 `json:"face"`
	Ext   float64 `json:"ext"`
	Label string  `json:"label"`
}

// PoseSpan 预标段。
type PoseSpan struct {
	Start int    `json:"start"`
	End   int    `json:"end"`
	Label string `json:"label"`
}

// PoseApplyState 重定标最优参数的自动应用状态。
type PoseApplyState struct {
	AutoApply   bool   `json:"auto_apply"`
	Streak      int    `json:"streak"`
	LastSeen    string `json:"last_seen"`
	LastApplied string `json:"last_applied"`
}

// PoseSummary 训练进度总览。
type PoseSummary struct {
	Pool       int      `json:"pool"`
	Features   int      `json:"features"`
	GoldClips  int      `json:"gold_clips"`
	TrainReady bool     `json:"train_ready"`
	DiskFreeGB float64  `json:"disk_free_gb"`
	Logs       []string `json:"logs"`
	// Gate 当前姿态门配置；nil = 未启用。
	Gate *config.HighlightPoseGateConfig `json:"gate"`
	// Sweep 最近一次重定标结果，字段随 sweep 输出而定，保留原始 JSON。
	Sweep json.RawMessage `json:"sweep"`
}

// PoseLive 实时入池过程。
type PoseLive struct {
	Running        bool             `json:"running"`
	Stage          string           `json:"stage"`
	LastDone       map[string]any   `json:"last_done"`
	Current        map[string]any   `json:"current"`
	Logs           []string         `json:"logs"`
	RecentDone     []map[string]any `json:"recent_done"`
	RecentSkipped  []map[string]any `json:"recent_skipped"`
	LastActivity   string           `json:"last_activity"`
	ApplyState     PoseApplyState   `json:"apply_state"`
	Pool           int              `json:"pool"`
	Features       int              `json:"features"`
	QueueRemaining int              `json:"queue_remaining"`
	QueueHead      []map[string]any `json:"queue_head"`
	DiskFreeGB     float64          `json:"disk_free_gb"`
}

// PoseClipDetail 单片 8s 窗特征时间线。
type PoseClipDetail struct {
	Clip     string       `json:"clip"`
	Streamer string       `json:"streamer"`
	Spans    []PoseSpan   `json:"spans"`
	FPS      int          `json:"fps"`
	Windows  []PoseWindow `json:"windows"`
	// Frames 帧文件数。
	Frames int `json:"frames"`
}

// PoseApplyResult 一键应用重定标最优后的回执。
type PoseApplyResult struct {
	Gate    config.HighlightPoseGateConfig `json:"gate"`
	Applied string                         `json:"applied"`
}
