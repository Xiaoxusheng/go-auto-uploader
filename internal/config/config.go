// Package config 收敛应用运行时配置：类型、加载、校验、原子保存与并发访问。
// JSON 字段名与历史 config.json 完全兼容，禁止为“分层好看”改字段名。
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"upload/internal/fsutil"
)

// Config 是扁平的应用配置（与线上 config.json 一一对应）。
// 原本散落的 builtin_config.json / builtin_cookies.json / bilibili_config.json
// 已合并为 builtin / bilibili 两个子对象，统一落在同一个 config.json 内。
type Config struct {
	ScanInterval  int      `json:"scanInterval"`
	Workers       int      `json:"workers"`
	Rate          int      `json:"rate"`
	DayRate       int      `json:"dayRate"`
	NightRate     int      `json:"nightRate"`
	EmailInterval int      `json:"emailInterval"`
	Running       bool     `json:"running"`
	AutoRetry     bool     `json:"autoRetry"`
	MaxRetry      int      `json:"maxRetry"`
	EnableLogs    bool     `json:"enableLogs"`
	LogLevel      string   `json:"logLevel"`
	Dirs          []string `json:"dirs"`
	RemoteServer  string   `json:"remoteServer"`
	RemoteUser    string   `json:"remoteUser"`
	RemotePass    string   `json:"remotePass"`
	// RemoteBasePath OpenList 远端存储挂载根目录（默认 "/home"，可自定义如 "/百度网盘"、"/115网盘"、"/"）
	RemoteBasePath     string `json:"remoteBasePath"`
	LiveConfigPath     string `json:"liveConfigPath"`
	RecorderContainer  string `json:"recorderContainer"`
	RecorderConfigPath string `json:"recorderConfigPath"`
	MailFrom           string `json:"mailFrom"`
	MailAuthCode       string `json:"mailAuthCode"`
	MailTo             string `json:"mailTo"`
	MailSMTPHost       string `json:"mailSmtpHost"`
	MailSMTPPort       int    `json:"mailSmtpPort"`
	EnableEncryption   bool   `json:"enableEncryption"`
	EnableUpload       bool   `json:"enableUpload"`
	ConvertMP4         bool   `json:"convertMP4"`
	WechatToken        string `json:"wechatToken"`
	TelegramToken      string `json:"telegramToken"`
	TelegramChatID     int64  `json:"telegramChatID"`
	DashboardUser      string `json:"dashboardUser"`
	DashboardPass      string `json:"dashboardPass"`

	// DataDir 运行时数据目录（hash 库 / 成功日志 / 目录状态），默认 ./data
	DataDir string `json:"dataDir"`

	// Builtin 内置录制引擎配置（原 builtin_config.json + builtin_cookies.json）
	Builtin BuiltinSettings `json:"builtin"`

	// Bilibili B 站投稿凭据与参数。控制台的投稿功能已移除，本段现在**只被手动 CLI
	// cmd/bpublish 读取**（sessdata / bili_jct / dedeuserid）；字段必须保留，
	// 否则 config.json 里这段会在下次保存时被整包替换掉、凭据无处恢复。
	Bilibili BilibiliSettings `json:"bilibili"`

	// AI 面向外部 AI（MCP / OpenAPI REST / ucli ai）的全动作接口与密钥管理配置。
	AI AISettings `json:"ai"`
}

// AIAPIKey 面向外部 AI 客户端签发的独立访问令牌（落盘仅存 SHA-256 哈希，不存明文）。
type AIAPIKey struct {
	ID                           string `json:"id"`
	Name                         string `json:"name"`
	KeyHash                      string `json:"key_hash"`
	KeyPrefix                    string `json:"key_prefix"`
	Scope                        string `json:"scope"` // "read" | "operate" | "admin"
	RequireConfirmForDestructive bool   `json:"require_confirm_for_destructive"`
	RateLimitPerMin              int    `json:"rate_limit_per_min"`
	Enabled                      bool   `json:"enabled"`
	CreatedAt                    string `json:"created_at"`
	ExpiresAt                    string `json:"expires_at,omitempty"`
	LastUsedAt                   string `json:"last_used_at,omitempty"`
}

// AISettings 外部 AI 接口总配置（统一持久化于 config.json）。
type AISettings struct {
	// MCPEnable / RESTEnable 用指针区分「未配置」（默认开启）与「显式关闭」。
	// 未签发 API Key 前匿名访问仍一律 401，安全边界由令牌控制。
	MCPEnable          *bool      `json:"mcp_enable,omitempty"`
	RESTEnable         *bool      `json:"rest_enable,omitempty"`
	EnableBPublish     bool       `json:"enable_bpublish,omitempty"`
	ConfirmTTLSeconds  int        `json:"confirm_ttl_seconds,omitempty"`
	AuditRetentionDays int        `json:"audit_retention_days,omitempty"`
	APIKeys            []AIAPIKey `json:"api_keys,omitempty"`
}

// MCPEnabled 返回原生 MCP 端点是否启用（未显式关闭时默认启用）。
func (a AISettings) MCPEnabled() bool { return a.MCPEnable == nil || *a.MCPEnable }

// RESTEnabled 返回 AI OpenAPI REST 端点是否启用（未显式关闭时默认启用）。
func (a AISettings) RESTEnabled() bool { return a.RESTEnable == nil || *a.RESTEnable }

// ApplyDefaults 补足 AI 接口默认参数。
func (a *AISettings) ApplyDefaults() {
	if a.ConfirmTTLSeconds <= 0 {
		a.ConfirmTTLSeconds = 180
	}
	if a.AuditRetentionDays <= 0 {
		a.AuditRetentionDays = 30
	}
	for i := range a.APIKeys {
		if a.APIKeys[i].RateLimitPerMin <= 0 {
			a.APIKeys[i].RateLimitPerMin = 120
		}
		switch a.APIKeys[i].Scope {
		case "read", "operate", "admin":
		default:
			a.APIKeys[i].Scope = "read"
		}
	}
}

// BuiltinSettings 内置录制引擎参数（字段名与原 builtin_config.json 完全兼容）。
// HighlightPoseGateConfig 姿态语义门配置（docs/highlight-spatial-de.md §18c/§19/§21）。
type HighlightPoseGateConfig struct {
	Enable bool    `json:"enable"`
	DetMin float64 `json:"det_min"`
	// FPS 段内抽帧率，默认 5（奈奎斯特 2.5Hz，覆盖舞曲节拍 1.7~2.3Hz，
	// 为将来节拍耦合特征免重抽）。非法值（<1 或 >30）回落 5。
	FPS       int     `json:"fps,omitempty"`
	VisMin    float64 `json:"vis_min"`
	FaceMax   float64 `json:"face_max"`
	KeepRatio float64 `json:"keep_ratio"`
	// OnnxDll/OnnxModel 运行库与模型路径；空 = exe 同目录默认文件名。
	OnnxDll   string `json:"onnx_dll,omitempty"`
	OnnxModel string `json:"onnx_model,omitempty"`

	// 学习型门头段级投票（开封 #7，灰度）：段内头判舞窗占比 ≥ head_frac 才保留段。
	// 仅会删段不会加段（下行有界）；默认关。空 head_model = 内置灰度模型路径。
	HeadFilterEnable bool    `json:"head_filter_enable,omitempty"`
	HeadModel        string  `json:"head_model,omitempty"`
	HeadFrac         float64 `json:"head_frac,omitempty"`
}

type BuiltinSettings struct {
	Quality              string `json:"quality"`
	SegmentTime          int    `json:"segment_time"`
	CheckInterval        int    `json:"check_interval"`
	ScreenshotInterval   int    `json:"screenshot_interval"` // 定期截图间隔（秒），0=默认20
	SavePath             string `json:"save_path"`
	WatermarkEnable      bool   `json:"watermark_enable"`       // 截图水印
	VideoWatermarkEnable bool   `json:"video_watermark_enable"` // 视频烧录水印（需重编码）
	WatermarkText        string `json:"watermark_text"`
	WatermarkFormat      string `json:"watermark_format"`
	WatermarkPosition    string `json:"watermark_position"`
	WatermarkFontSize    int    `json:"watermark_font_size"`
	WatermarkFontColor   string `json:"watermark_font_color"`

	// —— 花屏（色度丢失）检测与自动重录 ——
	// 录制走 -c:v copy 直通落盘，ffmpeg 不解码视频：上游推流端编码异常或丢包导致
	// 参考帧缺失时，坏数据被原样写进 .ts，ffmpeg 全程不报任何错，播放时表现为
	// 整块绿/紫/粉色度丢失（俗称花屏），整段录像报废。
	// 这里在录制中周期性从当前分片尾部抽样帧，统计「异常纯色像素占比」来判定。
	// 实测：正常直播 ≈0.000、绿幕直播间（20% 人物）≈0.792、整屏绿屏 1.000。
	//
	// FlawDetectEnable 总开关，默认关闭。
	FlawDetectEnable bool `json:"flaw_detect_enable"`
	// FlawDetectAction 命中后的动作："log" 只记录日志（不改动文件）；
	// "restart" 立即断流重录并把坏分片标记为 .ts.flaw。
	// 空或非法值回落 "log"（先观察确认准确率，再切 restart）。
	FlawDetectAction string `json:"flaw_detect_action"`
	// FlawDetectInterval 检测间隔（秒），默认 30，下限 10。
	FlawDetectInterval int `json:"flaw_detect_interval"`
	// FlawDetectRatio 异常纯色像素占比阈值（0,1]，默认 0.9。
	FlawDetectRatio float64 `json:"flaw_detect_ratio"`
	// FlawMaxRestarts 单场最多自动重录次数，默认 3。
	// 上游推流端编码异常时重连无效，必须设上限防止无限重录。
	FlawMaxRestarts int `json:"flaw_max_restarts"`

	// Highlight* 高光切片：录制切片落盘后离线分析，自动裁出活跃片段。
	// 判定用「画面运动量 + 音频能量」双因子，权重默认偏向运动量——
	// 实测跳舞直播里音频与「跳舞」负相关（主播跳舞时停止说话）。
	HighlightEnable      bool    `json:"highlight_enable"`        // 总开关，默认关闭
	HighlightMotionW     float64 `json:"highlight_motion_weight"` // 画面运动量权重
	HighlightAudioW      float64 `json:"highlight_audio_weight"`  // 音频能量权重
	HighlightThreshold   float64 `json:"highlight_threshold"`     // 综合分阈值（自适应 z 分，非绝对量）
	HighlightMinDur      int     `json:"highlight_min_duration"`  // 最短高光（秒），短于此丢弃
	HighlightMaxDur      int     `json:"highlight_max_duration"`  // 单个高光最长（秒）
	HighlightPerClip     int     `json:"highlight_per_clip"`      // 每个切片最多产出几个高光
	HighlightMergeGap    int     `json:"highlight_merge_gap"`     // 相邻候选段合并间隔（秒），0 关闭合并
	HighlightMergeGapSet bool    `json:"-"`                       // 区分未提供与显式 0
	// HighlightSmoothWindow z 分归一化前的滑动平均窗口（秒），0/未配置时回落 5。
	// 调大它会让运动量曲线更平滑，压掉「礼物特效/切场景」那种几秒的孤立尖峰；
	// ⚠️ 但它同时会缩小 MAD、把 z 分整体放大，所以**必须与 HighlightThreshold 一起改**：
	// 实测把 5→15 时，阈值要 1.2→1.8 才对应同一档灵敏度（见 docs/highlight-progress.md §13）。
	HighlightSmoothWindow int `json:"highlight_smooth_window"`
	// HighlightExitRatio 迟滞退出比：正段内分数降到 Threshold*ExitRatio 以下才退出。
	// 0 = 关闭（默认，与历史行为一致）；(0,1) 启用，灰度推荐 0.8。
	// 非法值（<0 或 ≥1）在 applyDefaults 回落 0。见 internal/highlight.Options.ExitRatio。
	HighlightExitRatio float64 `json:"highlight_exit_ratio"`
	// HighlightMinAC1 段级时序门槛：候选段运动量 lag-1 自相关低于此值则丢弃
	// （压礼物特效等短促爆发）。0=关闭；(0,1) 启用，灰度推荐 0.15。
	// 见 internal/highlight.Options.MinAC1 与 docs/highlight-spatial-de.md。
	HighlightMinAC1 float64 `json:"highlight_min_ac1"`
	// HighlightPoseGate 姿态语义门（det-aware v3）：候选段抽帧跑人体姿态，
	// det_rate 低=无人场直接拒，检出秒按 vis/face 判舞蹈，段内通过占比 ≥keep 保留。
	// 整对象为空或 enable=false 时关闭（默认）。
	// 段级模拟：非舞秒砍 89% @ 真舞秒损 13%（docs/highlight-spatial-de.md §19）。
	// 纯 Go 构建下推理不可用，门自动失效（段照常保留）。
	HighlightPoseGate *HighlightPoseGateConfig `json:"highlight_pose_gate"`
	// HighlightOnlyUpload 为 true 时，开了高光的主播只上传高光片段，原片保留在本地不上传。
	// 单主播可用「只传高光:1/0」覆盖。
	HighlightOnlyUpload bool `json:"highlight_only_upload"`
	// HighlightSourceRetentionDays 源片最长保留天数，0 或负值表示关闭。
	//
	// 正常路径下源片会在「上传成功」或「高光分析完成」后立即删除，这个兜底只针对
	// 异常残留：上传长期失败、分析反复失败、标了「只传高光」但高光从未跑起来等。
	// 没有它，这类文件会一直占盘直到写满（线上实测单个主播堆到 14GB）。
	//
	// 用指针是为了区分「未配置」（nil → 默认 7 天）与「显式关闭」（0）。
	// 未开启上传的实例（采集/训练机）不执行清理 —— 那种实例本地就是唯一副本。
	HighlightSourceRetentionDays *int `json:"highlight_source_retention_days"`
	// HighlightAnalyzeWorkers 高光分析并行路数（1-4，默认 1 = 历史串行行为）。
	// 分析要解一遍码 + 跑姿态门推理，多路并行会与录制抢 CPU/磁盘 IO ——
	// 分析吞吐追不上录制速度时（积压持续增长）才调大，服务器弱机建议 2-3。
	HighlightAnalyzeWorkers int `json:"highlight_analyze_workers"`
	// HighlightClaimTTLMin 高光认领保留时长（分钟）。nil = 未配置，默认 120（2 小时）。
	//
	// 上传完成后源片会「认领」给高光模块保留，等分析完成再删；保留期一过，
	// 还没轮到分析的源片会被自动清掉（防止高光循环停摆时把盘写满）。
	// 分析吞吐追不上录制速度时（2026-10-23 线上大面积 No such file 即由此而来，
	// 见 docs/highlight-progress.md），把保留期拉长到能盖住排队时长即可，
	// 无需动代码重编译。合法性见 ClaimTTLMinutes。
	HighlightClaimTTLMin *int `json:"highlight_claim_ttl_min"`

	// —— 存储溢出护栏：主落盘目录快满时自动把新录制切到备选目录（docs/plans/2026-09-30-storage-fallback.md）——
	// SavePathFallbacks 备选落盘根目录白名单。只在主目录剩余空间跌破 MinFreeGB 时才切换，
	// 且只在白名单内选剩余空间最大且达标的目录——绝不自动扫盘乱找。空 = 功能关闭。
	// 务必使用专用目录：备选目录下的文件与主目录一样按「上传后删源」语义处理。
	SavePathFallbacks []string `json:"save_path_fallbacks"`
	// MinFreeGB 主目录剩余空间阈值（GB），低于即视为「满」。配置了备选目录且 ≤0 时默认 10。
	MinFreeGB float64 `json:"min_free_gb"`

	// OverseasProxy 海外平台（Twitch / SOOP）专用 HTTP/SOCKS5 代理地址（如 http://127.0.0.1:7890）。
	// 留空时回退进程环境变量 HTTPS_PROXY / ALL_PROXY；不影响国内平台与 OpenList 上传。
	OverseasProxy string `json:"overseas_proxy,omitempty"`

	// TitleBlockKeywords 全局标题黑名单关键词（逗号/中文逗号/竖线/换行分隔，如 "回放,带货,挂机,睡觉"）。
	// 开播探测时若直播间标题命中任一关键词则跳过不录，待标题变更后自动恢复。
	TitleBlockKeywords string `json:"title_block_keywords,omitempty"`

	// —— 轻量弹幕录制（旁路协程，绝不影响主录制） ——
	// DanmakuEnable 总开关（默认关）；开启后在抖音 / B站 / Twitch 录制时同步产出同名 .xml 弹幕文件。
	DanmakuEnable bool `json:"danmaku_enable,omitempty"`
	// DanmakuUpload 是否将产出的 .xml 弹幕随录像一起上传网盘（默认关 = 仅本地留存供回看与高光分析）。
	DanmakuUpload bool `json:"danmaku_upload,omitempty"`
	// HighlightDanmakuW 高光切片第三因子「弹幕爆发密度」权重；0 = 关闭（默认，保持既有双因子基线不变）。
	HighlightDanmakuW float64 `json:"highlight_danmaku_weight,omitempty"`

	// Cookies 原 builtin_cookies.json
	Cookies BuiltinCookies `json:"cookies"`
}

// BuiltinCookies 多平台防爬虫鉴权会话（字段名与原 builtin_cookies.json 兼容）。
type BuiltinCookies struct {
	Douyin   string `json:"douyin"`
	Kuaishou string `json:"kuaishou"`
	Soop     string `json:"soop"`
	Bilibili string `json:"bilibili"`
	Twitch   string `json:"twitch"`
}

// BilibiliSettings B 站投稿配置（原 bilibili_config.json 的完整字段 + 自动投稿扩展参数）。
// Cookie 三件套从浏览器 F12 复制：SESSDATA / bili_jct（即 csrf）/ DedeUserID。
//
// 站内自动投稿已下线，本结构现在是 cmd/bpublish（手动上传并投稿单条视频）的凭据与
// 参数来源；`Enable` 等调度类字段（MinIntervalMinutes/DailyLimit/MaxRetry 等）
// 已无消费方，仅为 config.json 的历史兼容与 CLI 参数默认值保留。
type BilibiliSettings struct {
	Enable        bool   `json:"enable"`
	SessData      string `json:"sessdata"`
	BiliJct       string `json:"bili_jct"`
	DedeUserID    string `json:"dedeuserid"`
	Tid           int    `json:"tid"`
	Tag           string `json:"tag"`
	TitleTemplate string `json:"titleTemplate"`
	Desc          string `json:"desc"`

	// —— 自动投稿参数（占位符支持 {streamer} {date} {time} {segments} {duration}）——
	// Copyright 1=自制 2=转载；转载时 B 站校验 Source 必填。
	Copyright int `json:"copyright"`
	// Source 转载来源链接/说明模板。
	Source string `json:"source"`
	// Dynamic 同步发一条动态的文案模板；空 = 不填动态。
	Dynamic string `json:"dynamic"`
	// NoReprint 是否声明「禁止转载」。
	NoReprint bool `json:"no_reprint"`
	// MinIntervalMinutes 两次投稿的最小间隔（分钟）。B 站对网页投稿接口有频控
	//（code 601 临时频控），限速是全自动投稿的安全阀。
	MinIntervalMinutes int `json:"min_interval_minutes"`
	// DailyLimit 每日投稿上限；0 或负值回落默认 20（要更宽就显式调大，
	// 不提供「无限」档——全自动场景下没有上限等于把账号交给风控）。
	DailyLimit int `json:"daily_limit"`
	// MaxRetry 单个高光最多投稿尝试次数，退避间隔随次数翻倍。
	MaxRetry int `json:"max_retry"`
	// CoverEnable 自动从高光视频截帧上传封面；nil = 开启（默认）。
	// 用指针是为了区分「未配置」（默认开）与「显式关闭」。
	CoverEnable *bool `json:"cover_enable,omitempty"`
}

// CoverEnabled 返回是否自动截帧封面（未配置 = 开启）。
func (b BilibiliSettings) CoverEnabled() bool { return b.CoverEnable == nil || *b.CoverEnable }

// ApplyDefaults 补足 B 站投稿配置缺省值（兼容旧 config.json 缺失字段）。
// 默认分区取舞蹈区（129）：本系统实测场景是跳舞直播；其它场景在控制台改即可。
func (b *BilibiliSettings) ApplyDefaults() {
	if b.Tid <= 0 {
		b.Tid = 129
	}
	if b.Tag == "" {
		b.Tag = "直播,高光"
	}
	if b.TitleTemplate == "" {
		b.TitleTemplate = "【{streamer}】直播高光 {date} {time}"
	}
	if b.Copyright != 1 && b.Copyright != 2 {
		b.Copyright = 1
	}
	if b.MinIntervalMinutes <= 0 {
		b.MinIntervalMinutes = 10
	}
	if b.DailyLimit <= 0 {
		b.DailyLimit = 20
	}
	if b.MaxRetry <= 0 {
		b.MaxRetry = 3
	}
}

// CLI 是启动参数快照，仅在 config.json 不存在时用于生成默认配置。
type CLI struct {
	Dirs               string
	Server             string
	RemoteBasePath     string
	Workers            int
	Rate               int
	DayRate            int
	NightRate          int
	ScanInterval       int
	ReportMinutes      int
	LiveConfigPath     string
	RecorderContainer  string
	RecorderConfigPath string
}

// Default 基于 CLI 参数生成首次启动配置（不预设真实远端口令）。
func Default(cli CLI) Config {
	dirs := []string{}
	for _, d := range strings.Split(cli.Dirs, ",") {
		d = strings.TrimSpace(d)
		if d != "" {
			dirs = append(dirs, d)
		}
	}
	if cli.Workers <= 0 {
		cli.Workers = 3
	}
	if cli.ScanInterval <= 0 {
		cli.ScanInterval = 30
	}
	if cli.Server == "" {
		cli.Server = "http://127.0.0.1:5244"
	}
	return Config{
		ScanInterval:       cli.ScanInterval,
		Workers:            cli.Workers,
		Rate:               cli.Rate,
		DayRate:            cli.DayRate,
		NightRate:          cli.NightRate,
		EmailInterval:      cli.ReportMinutes,
		EnableLogs:         true,
		Dirs:               dirs,
		RemoteServer:       cli.Server,
		RemoteUser:         "admin",
		RemoteBasePath:     NormalizeRemoteBasePath(cli.RemoteBasePath),
		LiveConfigPath:     cli.LiveConfigPath,
		RecorderContainer:  cli.RecorderContainer,
		RecorderConfigPath: cli.RecorderConfigPath,
		EnableEncryption:   false,
		EnableUpload:       false,
		MailFrom:           "your_email@qq.com",
		MailAuthCode:       "your_auth_code",
		MailTo:             "receive_email@qq.com",
	}
}

// Load 读取 path；文件不存在返回 os.ErrNotExist。
func Load(path string) (Config, error) {
	var c *Config
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, err
	}
	if err := json.Unmarshal(data, &c); err != nil {
		return Config{}, fmt.Errorf("parse %s: %w", path, err)
	}
	if c == nil {
		return Config{}, fmt.Errorf("parse %s: 配置必须是 JSON 对象", path)
	}
	c.applyDefaults()
	return *c, nil
}

func (c *Config) applyDefaults() {
	if c.Workers <= 0 {
		c.Workers = 3
	}
	if c.ScanInterval <= 0 {
		c.ScanInterval = 30
	}
	if c.RemoteServer == "" {
		c.RemoteServer = "http://127.0.0.1:5244"
	}
	c.RemoteBasePath = NormalizeRemoteBasePath(c.RemoteBasePath)
	if c.DataDir == "" {
		c.DataDir = "./data"
	}
	if c.MailSMTPHost == "" {
		c.MailSMTPHost = "smtp.qq.com"
	}
	if c.MailSMTPPort <= 0 {
		c.MailSMTPPort = 587
	}
	c.Builtin.ApplyDefaults()
	c.Bilibili.ApplyDefaults()
	c.AI.ApplyDefaults()
}

// UnmarshalJSON 保留合并间隔是否显式提供。旧配置缺少该字段时仍按 20 秒合并。
func (b *BuiltinSettings) UnmarshalJSON(data []byte) error {
	type plain BuiltinSettings
	v := struct {
		*plain
		Gap *int `json:"highlight_merge_gap"`
	}{plain: (*plain)(b)}
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	if v.Gap != nil {
		b.HighlightMergeGap = *v.Gap
		b.HighlightMergeGapSet = true
	}
	return nil
}

// ApplyDefaults 补足内置引擎配置缺省值（兼容旧文件缺失字段）。
func (b *BuiltinSettings) ApplyDefaults() {
	if b.Quality == "" {
		b.Quality = "uhd"
	}
	if b.CheckInterval == 0 {
		b.CheckInterval = 30
	}
	if b.ScreenshotInterval <= 0 {
		b.ScreenshotInterval = 20
	}
	if b.SavePath == "" {
		b.SavePath = "./downloads"
	}
	// 存储溢出护栏：归一化备选目录（trim/去空/Clean/去重/去与主目录重复），
	// 阈值只在配置了备选目录时给缺省 10GB；负值夹到 0（≤0 交由上面补缺省）。
	primarySave := filepath.Clean(b.SavePath)
	seenFb := make(map[string]bool, len(b.SavePathFallbacks))
	fbs := make([]string, 0, len(b.SavePathFallbacks))
	for _, fb := range b.SavePathFallbacks {
		fb = filepath.Clean(strings.TrimSpace(fb))
		if fb == "" || fb == "." || fb == primarySave || seenFb[fb] {
			continue
		}
		seenFb[fb] = true
		fbs = append(fbs, fb)
	}
	b.SavePathFallbacks = fbs
	if len(b.SavePathFallbacks) > 0 && b.MinFreeGB <= 0 {
		b.MinFreeGB = 10
	}
	if b.MinFreeGB < 0 {
		b.MinFreeGB = 0
	}
	b.OverseasProxy = strings.TrimSpace(b.OverseasProxy)
	b.TitleBlockKeywords = strings.TrimSpace(b.TitleBlockKeywords)
	if b.HighlightDanmakuW < 0 {
		b.HighlightDanmakuW = 0
	}
	if b.WatermarkFormat == "" {
		b.WatermarkFormat = "%Y-%m-%d %H:%M:%S"
	}
	if b.WatermarkPosition == "" {
		b.WatermarkPosition = "bottom-right"
	}
	if b.WatermarkFontSize == 0 {
		b.WatermarkFontSize = 38
	}
	if b.WatermarkFontColor == "" {
		b.WatermarkFontColor = "white@0.95"
	}
	// 花屏检测：动作只认 log/restart，其它一律回落 log（默认最保守：先观察不动文件）。
	// 间隔下限 10 秒——单次检测要起一个 ffmpeg 抽帧进程，服务器弱机不能更密。
	if b.FlawDetectAction != "restart" {
		b.FlawDetectAction = "log"
	}
	if b.FlawDetectInterval <= 0 {
		b.FlawDetectInterval = 30
	}
	if b.FlawDetectInterval < 10 {
		b.FlawDetectInterval = 10
	}
	// 阈值必须落在 (0,1]；越界回落 0.9（POC 实测的安全分界：绿幕 0.79 / 花屏 1.0）。
	if b.FlawDetectRatio <= 0 || b.FlawDetectRatio > 1 {
		b.FlawDetectRatio = 0.9
	}
	if b.FlawMaxRestarts <= 0 {
		b.FlawMaxRestarts = 3
	}
	// 高光参数：2026-09-24 用 13 条人工标注切片（features_v2）重训的落地候选，
	// 留一切片 F1 0.842（旧 0.8/0.2 th1.5 仅 0.599），阈值扫描峰在 th≈1.2。
	// 详见 _diag/train/RETRAIN_2026-09-24.md。
	// 权重两者同时为 0 才视为「未设置」，这样用户可把音频权重显式设为 0、只保留运动量。
	if b.HighlightMotionW == 0 && b.HighlightAudioW == 0 {
		b.HighlightMotionW, b.HighlightAudioW = 1.0, 0.0
	}
	if b.HighlightThreshold <= 0 {
		b.HighlightThreshold = 1.2
	}
	// 平滑窗口默认 5，与改动前 score.go 的常量一致 —— 未配置时行为完全不变。
	if b.HighlightSmoothWindow <= 0 {
		b.HighlightSmoothWindow = 5
	}
	// 迟滞退出比：0=关（默认）；仅 (0,1) 合法，其它回落 0，避免 Select 收到非法比。
	if b.HighlightExitRatio < 0 || b.HighlightExitRatio >= 1 {
		b.HighlightExitRatio = 0
	}
	// MinAC1: 0=off; only (0,1) legal
	if b.HighlightMinAC1 < 0 || b.HighlightMinAC1 >= 1 {
		b.HighlightMinAC1 = 0
	}
	// 高光分析并行路数：<1 视为未配置回落 1（串行，历史行为）；上限 4 防止把录制饿死。
	if b.HighlightAnalyzeWorkers < 1 {
		b.HighlightAnalyzeWorkers = 1
	}
	if b.HighlightAnalyzeWorkers > 4 {
		b.HighlightAnalyzeWorkers = 4
	}
	// 姿态门：未配置→保持 nil（关闭）；enable=false 也视为关闭。开启时逐项回落到定标值。
	if b.HighlightPoseGate != nil {
		// 校验的是待发布副本，不得改动旧快照中共享的指针。
		g := *b.HighlightPoseGate
		if !g.Enable {
			b.HighlightPoseGate = nil
		} else {
			set := func(v, def, lo, hi float64) float64 {
				if v < lo || v > hi {
					return def
				}
				return v
			}
			g.DetMin = set(g.DetMin, 0.2, 0.05, 0.5)
			g.VisMin = set(g.VisMin, 0.6, 0.3, 0.9)
			g.FaceMax = set(g.FaceMax, 0.14, 0.05, 0.3)
			g.KeepRatio = set(g.KeepRatio, 0.5, 0.2, 0.9)
			if g.FPS < 1 || g.FPS > 30 {
				g.FPS = 5
			}
			if g.HeadFrac < 0.3 || g.HeadFrac > 0.9 {
				g.HeadFrac = 0.5
			}
			b.HighlightPoseGate = &g
		}
	}
	// 迟滞默认关闭（0）。仅 (0,1) 合法；其它值一律回落 0，避免 Select 收到非法 ExitRatio。
	if b.HighlightMinDur <= 0 {
		b.HighlightMinDur = 15
	}
	if b.HighlightMaxDur <= 0 {
		b.HighlightMaxDur = 180
	}
	if b.HighlightPerClip <= 0 {
		b.HighlightPerClip = 3
	}
	if b.HighlightMergeGap < 0 || (b.HighlightMergeGap == 0 && !b.HighlightMergeGapSet) {
		// 鲁棒性关键参数：太小会在候选间隔处断链，把一整支舞切成互不相连的几段。
		b.HighlightMergeGap = 20
	}
}

// defaultSourceRetentionDays 是源片兜底清理的默认保留天数。
const defaultSourceRetentionDays = 7

// SourceRetentionDays 返回生效的源片保留天数。
//
// 未配置时返回默认的 7 天；显式配置 0 或负值表示关闭清理（返回 0）。
// 之所以用指针字段 + 取值方法、而不是在 applyDefaults 里补默认值，
// 是为了让「没配过」和「明确要关掉」这两种情况区分得开。
func (b BuiltinSettings) SourceRetentionDays() int {
	if b.HighlightSourceRetentionDays == nil {
		return defaultSourceRetentionDays
	}
	if *b.HighlightSourceRetentionDays <= 0 {
		return 0
	}
	return *b.HighlightSourceRetentionDays
}

// 高光认领保留时长的默认值与钳制边界（分钟）。
const (
	// defaultHighlightClaimTTLMin 默认 120 = 历史常量 2 小时，未配置时行为完全不变。
	defaultHighlightClaimTTLMin = 120
	// minHighlightClaimTTLMin 下限 10 分钟：与磁盘告急时的 PressureTTL 同档，
	// 再短认领就失去意义（上传完立刻删，高光永远读不到文件）。
	minHighlightClaimTTLMin = 10
	// maxHighlightClaimTTLMin 上限 7 天：手滑多打一个 0 不至于把源片保留一个月，
	// 真要更久可以连着 highlight_source_retention_days 一起调。
	maxHighlightClaimTTLMin = 7 * 24 * 60
)

// ClaimTTLMinutes 返回生效的高光认领保留时长（分钟，已钳制）。
//
// 未配置（nil）或填了非法值（≤0）回落默认 120；不提供「关闭」档 ——
// 认领保留期存在的意义就是高光循环停摆时兜底删源，无限保留等于把录制盘写满
// （历史上 26G 源片堆满磁盘正是认领退化为永久保留导致的）。
func (b BuiltinSettings) ClaimTTLMinutes() int {
	if b.HighlightClaimTTLMin == nil || *b.HighlightClaimTTLMin <= 0 {
		return defaultHighlightClaimTTLMin
	}
	if *b.HighlightClaimTTLMin < minHighlightClaimTTLMin {
		return minHighlightClaimTTLMin
	}
	if *b.HighlightClaimTTLMin > maxHighlightClaimTTLMin {
		return maxHighlightClaimTTLMin
	}
	return *b.HighlightClaimTTLMin
}

// DefaultRemoteBasePath 是未配置 remoteBasePath 时的默认 OpenList 挂载根目录（兼容存量配置）。
const DefaultRemoteBasePath = "/home"

// SafeUploadSubdir 是远端挂载根目录下隔离上传产物的固定子目录名。
const SafeUploadSubdir = "_safe_uploads"

// NormalizeRemoteBasePath 规范化 OpenList 远端挂载根目录：
//   - 空串回退 "/home"（保持历史默认兼容）
//   - 统一反斜杠为正斜杠，补齐前导 "/"，去掉多余 "/"、".." 穿越与末尾斜杠
//   - 根挂载 "/" 保留为 "/"
func NormalizeRemoteBasePath(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return DefaultRemoteBasePath
	}
	s = strings.ReplaceAll(s, `\`, "/")
	if !strings.HasPrefix(s, "/") {
		s = "/" + s
	}
	cleaned := path.Clean(s)
	if cleaned == "" || cleaned == "." {
		return DefaultRemoteBasePath
	}
	return cleaned
}

// RemoteBaseDir 返回归一化后的 OpenList 远端挂载根目录（如 "/home"、"/百度网盘"、"/"）。
func (c Config) RemoteBaseDir() string {
	return NormalizeRemoteBasePath(c.RemoteBasePath)
}

// SafeBaseDir 返回实际上传使用的安全根目录前缀（如 "/home/_safe_uploads"、"/百度网盘/_safe_uploads"、"/_safe_uploads"）。
// 若用户已显式填到 "_safe_uploads" 层级，则不重复拼接。
func (c Config) SafeBaseDir() string {
	base := c.RemoteBaseDir()
	if base == "/" {
		return "/" + SafeUploadSubdir
	}
	if base == "/"+SafeUploadSubdir || strings.HasSuffix(base, "/"+SafeUploadSubdir) {
		return base
	}
	return base + "/" + SafeUploadSubdir
}

// DataDirPath 返回生效的数据目录（已补默认值）。
func (c Config) DataDirPath() string {
	if c.DataDir == "" {
		return "./data"
	}
	return c.DataDir
}

// Validate 基本合法性检查。
func (c *Config) Validate() error {
	if c.Workers < 1 {
		return fmt.Errorf("workers 必须 >= 1")
	}
	if c.ScanInterval < 1 {
		return fmt.Errorf("scanInterval 必须 >= 1")
	}
	return nil
}

// Store 是线程安全的配置单例。
type Store struct {
	mu   sync.RWMutex
	cfg  Config
	path string
}

// NewStore 创建空配置仓库，path 为 config.json 路径。
func NewStore(path string) *Store {
	return &Store{path: path}
}

func clonePtr[T any](p *T) *T {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

// clone 隔离嵌套引用，避免待保存的修改提前写入当前配置。
func (c Config) clone() Config {
	c.Dirs = slices.Clone(c.Dirs)
	c.Builtin.SavePathFallbacks = slices.Clone(c.Builtin.SavePathFallbacks)
	c.Builtin.HighlightPoseGate = clonePtr(c.Builtin.HighlightPoseGate)
	c.Builtin.HighlightSourceRetentionDays = clonePtr(c.Builtin.HighlightSourceRetentionDays)
	c.Builtin.HighlightClaimTTLMin = clonePtr(c.Builtin.HighlightClaimTTLMin)
	c.Bilibili.CoverEnable = clonePtr(c.Bilibili.CoverEnable)
	c.AI.MCPEnable = clonePtr(c.AI.MCPEnable)
	c.AI.RESTEnable = clonePtr(c.AI.RESTEnable)
	c.AI.APIKeys = slices.Clone(c.AI.APIKeys)
	return c
}

// Get 返回配置副本。
func (s *Store) Get() Config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg.clone()
}

// Replace 整体替换配置（调用前应 Validate）。
func (s *Store) Replace(c Config) {
	c.applyDefaults()
	s.mu.Lock()
	s.cfg = c
	s.mu.Unlock()
}

// Update 在锁内执行 fn 修改配置。
func (s *Store) Update(fn func(*Config)) {
	s.mu.Lock()
	fn(&s.cfg)
	s.cfg.applyDefaults()
	s.mu.Unlock()
}

// UpdateAndSave 在同一锁内生成候选配置。落盘失败时不发布修改。
func (s *Store) UpdateAndSave(fn func(*Config)) error {
	return s.UpdateAndSaveChecked(func(c *Config) error { fn(c); return nil })
}

// UpdateAndSaveChecked 在持锁期间核对最新配置，校验未通过时不改内存或磁盘。
func (s *Store) UpdateAndSaveChecked(fn func(*Config) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.cfg.clone()
	if err := fn(&next); err != nil {
		return err
	}
	next.applyDefaults()
	if err := s.write(next); err != nil {
		return err
	}
	s.cfg = next
	return nil
}

// Save 与 UpdateAndSave 互斥，避免旧快照晚于新配置落盘。
func (s *Store) Save() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.write(s.cfg)
}

func (s *Store) write(c Config) error {
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	// 文件包含控制台口令、云端凭据与录制 Cookie。每次原子替换都需限制为仅属主可读写。
	return fsutil.AtomicWrite(s.path, data, 0600)
}

// LoadFromDisk 加载文件；不存在则用 cli 生成默认并落盘。
func (s *Store) LoadFromDisk(cli CLI) error {
	c, err := Load(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return s.UpdateAndSave(func(next *Config) { *next = Default(cli) })
	}
	if err != nil {
		return err
	}
	s.Replace(c)
	return nil
}

// MigrateLegacy 把历史散落配置文件合并进当前配置并落盘，返回被迁移的文件名。
// 仅当历史文件存在且能被正确解析时才合并并改名 .bak，解析失败时原文件保持不动。
func (s *Store) MigrateLegacy() ([]string, error) {
	s.mu.Lock()
	migrated := s.cfg.MigrateLegacy()
	s.mu.Unlock()
	if len(migrated) == 0 {
		return nil, nil
	}
	return migrated, s.Save()
}

// MigrateLegacy 就地合并历史配置文件（builtin_config / builtin_cookies / bilibili_config）。
func (c *Config) MigrateLegacy() []string {
	var migrated []string

	if data, err := os.ReadFile("builtin_config.json"); err == nil {
		var b BuiltinSettings
		if json.Unmarshal(data, &b) == nil {
			// 保留已合并进来的 cookies，避免被覆盖成空
			prevCookies := c.Builtin.Cookies
			c.Builtin = b
			c.Builtin.Cookies = prevCookies
			migrated = append(migrated, "builtin_config.json")
			backupLegacy("builtin_config.json")
		}
	}

	if data, err := os.ReadFile("builtin_cookies.json"); err == nil {
		var ck BuiltinCookies
		if json.Unmarshal(data, &ck) == nil {
			c.Builtin.Cookies = ck
			migrated = append(migrated, "builtin_cookies.json")
			backupLegacy("builtin_cookies.json")
		}
	}

	if data, err := os.ReadFile("bilibili_config.json"); err == nil {
		var bi BilibiliSettings
		if json.Unmarshal(data, &bi) == nil {
			c.Bilibili = bi
			migrated = append(migrated, "bilibili_config.json")
			backupLegacy("bilibili_config.json")
		}
	}

	c.applyDefaults()
	return migrated
}

// backupLegacy 将已合并的历史文件改名为 .bak（覆盖旧备份）。
func backupLegacy(path string) {
	_ = os.Remove(path + ".bak")
	_ = os.Rename(path, path+".bak")
}
