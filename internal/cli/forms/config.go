package forms

import "strings"

// ConfigSections 系统全局配置（GET / PUT /api/v1/config）的字段目录，
// 按网页版设置页的五大章节分组，并附上姿态语义门与只读保留项。
//
// 服务端 PUT /api/v1/config 是整包替换，只自动回填 dashboardUser/Pass、bilibili 与 nil 姿态门；
// 其余字段必须通过 raw map 的 Read-Modify-Write 完整保留。
var ConfigSections = []Section{
	{
		Title: "引擎对接",
		Fields: []Field{
			cf("remoteServer", "远端服务地址", "remote-server", KindString, "", "OpenList / AList 地址，如 http://127.0.0.1:5244"),
			cf("remoteUser", "远端账号", "remote-user", KindString, "", "OpenList 登录用户名"),
			cf("remotePass", "远端密码", "remote-pass", KindString, "", "OpenList 登录密码").secret(),
			cf("remoteBasePath", "远端挂载根目录", "remote-base-path", KindString, "", "默认 /home，如 /百度网盘、/115网盘、/"),
			cf("liveConfigPath", "外置名单路径", "live-config-path", KindString, "", "外置 DouyinLiveRecorder 的 URL_config.ini 路径"),
			cf("recorderContainer", "外置容器名", "recorder-container", KindString, "", "外置录制 Docker 容器名"),
			cf("recorderConfigPath", "外置主配置路径", "recorder-config-path", KindString, "", "外置录制引擎 config.ini 路径"),
			cf("dataDir", "运行时数据目录", "data-dir", KindString, "", "默认 ./data（存放哈希库、成功日志与会话）"),
		},
	},
	{
		Title: "传输策略",
		Fields: []Field{
			cf("enableUpload", "启用自动上传", "enable-upload", KindBool, "", "扫描到的录像自动上传到 OpenList"),
			cf("convertMP4", "TS 转封装 MP4", "convert-mp4", KindBool, "", "上传前无损把 .ts 转封装为 .mp4"),
			cf("workers", "上传并发数", "workers", KindInt, "个", "同时上传文件的 Worker 数，至少 1").noZero().check(atLeast(1)),
			cf("rate", "手动全局限速", "rate", KindInt, "MB/s", "0 = 按白天/夜间时段自动切换").check(atLeast(0)),
			cf("dayRate", "白天限速", "day-rate", KindInt, "MB/s", "0 = 不限速").check(atLeast(0)),
			cf("nightRate", "夜间限速", "night-rate", KindInt, "MB/s", "0 = 不限速").check(atLeast(0)),
			cf("enableEncryption", "启用通信加密", "enable-encryption", KindBool, "", "控制台与 API 走 RSA-2048 + AES-256-GCM 隧道"),
		},
	},
	{
		Title: "监控目录",
		Fields: []Field{
			cf("dirs", "扫描目录列表", "dirs", KindStrings, "", "逗号分隔的本地扫描目录"),
			cf("scanInterval", "基础扫描间隔", "scan-interval", KindInt, "分钟", "默认 30，至少 1").noZero().check(atLeast(1)),
		},
	},
	{
		Title: "任务策略",
		Fields: []Field{
			cf("running", "上传扫描运行态", "running", KindBool, "", "控制目录扫描与上传是否运行"),
			cf("autoRetry", "失败自动重试", "auto-retry", KindBool, "", "上传失败后自动重入队列"),
			cf("maxRetry", "最大重试次数", "max-retry", KindInt, "次", "单个文件失败后的重试上限").check(atLeast(0)),
			cf("enableLogs", "记录运行日志", "enable-logs", KindBool, "", "是否向控制台环形日志缓冲写入日志"),
			cf("logLevel", "日志级别", "log-level", KindEnum, "", "info / warn / error").enum("info", "warn", "error"),
			cf("builtin.highlight_source_retention_days", "高光源片保留天数", "source-retention-days", KindInt, "天", "0 = 关闭兜底清理，默认 7").check(atLeast(0)),
		},
	},
	{
		Title: "通知推送",
		Fields: []Field{
			cf("wechatToken", "微信 PushPlus Token", "wechat-token", KindString, "", "留空则不推送微信").secret(),
			cf("telegramToken", "Telegram Bot Token", "telegram-token", KindString, "", "留空则不启用 Telegram 机器人").secret(),
			cf("telegramChatID", "Telegram Chat ID", "telegram-chat-id", KindInt, "", "接收通知的群组或个人 ID"),
			cf("emailInterval", "邮件汇总间隔", "email-interval", KindInt, "分钟", "0 = 关闭定时邮件汇报").check(atLeast(0)),
			cf("mailFrom", "发件邮箱", "mail-from", KindString, "", ""),
			cf("mailAuthCode", "邮箱授权码", "mail-auth-code", KindString, "", "SMTP 授权码").secret(),
			cf("mailTo", "收件邮箱", "mail-to", KindString, "", ""),
			cf("mailSmtpHost", "SMTP 服务器", "mail-smtp-host", KindString, "", "默认 smtp.qq.com"),
			cf("mailSmtpPort", "SMTP 端口", "mail-smtp-port", KindInt, "", "默认 587").check(between(1, 65535)),
		},
	},
	{
		Title: "保留项（仅配置文件修改）",
		Fields: []Field{
			cf("dashboardUser", "控制台账号", "", KindString, "", "服务端不经此接口修改").readOnly(),
			cf("dashboardPass", "控制台密码", "", KindString, "", "服务端不经此接口修改").readOnly().secret(),
			cf("bilibili.sessdata", "B站投稿 SESSDATA", "", KindString, "", "仅 cmd/bpublish 读取，保存时自动保留").readOnly().secret(),
			cf("bilibili.bili_jct", "B站投稿 bili_jct", "", KindString, "", "仅 cmd/bpublish 读取，保存时自动保留").readOnly().secret(),
			cf("bilibili.dedeuserid", "B站投稿 DedeUserID", "", KindString, "", "仅 cmd/bpublish 读取，保存时自动保留").readOnly().secret(),
		},
	},
}

func cf(key, label, flag string, kind Kind, unit, hint string) Field {
	return Field{Key: key, Label: label, Flag: flag, Kind: kind, Unit: unit, Hint: hint}
}

func (f Field) secret() Field { f.Secret = true; return f }

// ConfigSecretPaths GET /api/v1/config 返回的原始 JSON 中包含的所有敏感点路径。
// 默认输出（含 --json）必须把这些路径全部脱敏，只有 --reveal 才显示原文。
var ConfigSecretPaths = []string{
	"remotePass",
	"mailAuthCode",
	"wechatToken",
	"telegramToken",
	"dashboardPass",
	"builtin.cookies.douyin",
	"builtin.cookies.kuaishou",
	"builtin.cookies.soop",
	"builtin.cookies.bilibili",
	"builtin.cookies.twitch",
	"bilibili.sessdata",
	"bilibili.bili_jct",
	"bilibili.dedeuserid",
}

// LookupConfig 按 JSON 键（支持点路径与大小写不敏感）或命令行参数名查找系统配置字段。
func LookupConfig(key string) (Field, bool) {
	if f, ok := Lookup(ConfigSections, key); ok {
		return f, true
	}
	norm := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(key), "--"))
	norm = strings.ReplaceAll(norm, "_", "-")
	for _, f := range AllFields(ConfigSections) {
		if strings.EqualFold(strings.ReplaceAll(f.Key, "_", "-"), norm) {
			return f, true
		}
	}
	return Field{}, false
}
