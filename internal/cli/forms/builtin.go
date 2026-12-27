package forms

import (
	"fmt"
	"strings"
)

// BuiltinSections 内置录制引擎的全局设置（GET / POST /api/v1/builtin_recorder/config），
// 按设置面板的小节分组。顺序即 live config get / edit 里的展示顺序。
//
// 每一项的 NoZero / Check / RestartAll 都对着服务端 apiRecorderConfig 的实际行为写：
// 服务端对「零值 = 未提交」的字段直接跳过、对越界值静默改写，客户端不拦下来用户就会以为改成功了。
var BuiltinSections = []Section{
	{
		Title: "基本",
		Fields: []Field{
			bf("quality", "默认画质", KindEnum, "", "uhd 原画 / hd 高清 / sd 标清，默认 uhd").
				enum(qualityCodes...).noZero(),
			bf("segment_time", "切片时长", KindInt, "分钟", "单个录制分片的时长"),
			bf("check_interval", "开播检测间隔", KindInt, "秒", "默认 30").readOnly(),
			bf("screenshot_interval", "定期截图间隔", KindInt, "秒", "默认 20").noZero(),
			bf("save_path", "录制落盘目录", KindString, "", "默认 ./downloads").noZero(),
		},
	},
	{
		Title: "水印",
		Fields: []Field{
			bf("watermark_enable", "截图水印", KindBool, "", "定期截图上叠加时间水印"),
			bf("video_watermark_enable", "视频烧录水印", KindBool, "", "需要重编码；修改会重开所有正在进行的录制").restartAll(),
			bf("watermark_text", "水印文本", KindString, "", "留空则只显示时间"),
			bf("watermark_format", "时间格式", KindString, "", "FFmpeg strftime 格式，默认 %Y-%m-%d %H:%M:%S"),
			bf("watermark_position", "水印位置", KindEnum, "", "").enum("top-left", "top-right", "bottom-left", "bottom-right"),
			bf("watermark_font_size", "水印字号", KindInt, "", "默认 38").noZero(),
			bf("watermark_font_color", "水印颜色", KindString, "", "FFmpeg 颜色表达式，默认 white@0.95").noZero(),
		},
	},
	{
		Title: "花屏检测",
		Fields: []Field{
			bf("flaw_detect_enable", "启用花屏检测", KindBool, "", "录制中抽样检测色度丢失（花屏）"),
			bf("flaw_detect_action", "命中后的动作", KindEnum, "", "log 只记日志 / restart 断流重录，默认 log").enum("log", "restart").noZero(),
			bf("flaw_detect_interval", "检测间隔", KindInt, "秒", "默认 30，下限 10").noZero().check(atLeast(10)),
			bf("flaw_detect_ratio", "异常纯色占比阈值", KindFloat, "", "0 ~ 1，默认 0.9").noZero().check(between(0.001, 1)),
			bf("flaw_max_restarts", "单场最多重录次数", KindInt, "次", "默认 3").noZero(),
		},
	},
	{
		Title: "高光切片",
		Check: func(values map[string]any) error {
			// 服务端按「两个权重至少一个 > 0」判定整组是否提交，同时为 0 等于没改。
			a, _ := asNumber(values["highlight_motion_weight"])
			b, _ := asNumber(values["highlight_audio_weight"])
			if a == 0 && b == 0 {
				return fmt.Errorf("画面运动量权重与音频能量权重不能同时为 0")
			}
			return nil
		},
		Fields: []Field{
			bf("highlight_enable", "启用高光切片", KindBool, "", "录制分片落盘后离线分析，自动裁出活跃片段"),
			bf("highlight_motion_weight", "画面运动量权重", KindFloat, "", "默认 1.0").check(atLeast(0)),
			bf("highlight_audio_weight", "音频能量权重", KindFloat, "", "默认 0").check(atLeast(0)),
			bf("highlight_threshold", "综合分阈值", KindFloat, "", "自适应 z 分，默认 1.2").noZero(),
			bf("highlight_min_duration", "最短高光", KindInt, "秒", "").noZero(),
			bf("highlight_max_duration", "单个高光最长", KindInt, "秒", "").noZero(),
			bf("highlight_per_clip", "每个切片最多产出", KindInt, "个", "").noZero(),
			bf("highlight_merge_gap", "相邻候选段合并间隔", KindInt, "秒", "默认 20，0 表示不合并").check(atLeast(0)),
			bf("highlight_smooth_window", "平滑窗口", KindInt, "秒", "默认 5；调大它必须同时上调阈值").noZero(),
			bf("highlight_exit_ratio", "迟滞退出比", KindFloat, "", "0 = 关闭，推荐 0.8").check(zeroOrBetween(0, 1)),
			bf("highlight_min_ac1", "段级时序门槛", KindFloat, "", "0 = 关闭，推荐 0.15").check(zeroOrBetween(0, 1)),
			bf("highlight_danmaku_weight", "弹幕密度权重", KindFloat, "", "0 = 关闭（保持双因子）").check(atLeast(0)),
			bf("highlight_only_upload", "只上传高光", KindBool, "", "开了高光的主播只传高光片段，原片留在本地"),
			bf("highlight_analyze_workers", "分析并行路数", KindInt, "路", "1 ~ 4，默认 1").noZero().check(between(1, 4)),
			bf("highlight_claim_ttl_min", "认领保留时长", KindInt, "分钟", "默认 120").noZero(),
		},
	},
	{
		Title: "存储",
		Fields: []Field{
			bf("save_path_fallbacks", "备选落盘目录", KindStrings, "", "逗号分隔；设为空即关闭。主目录快满时切到剩余空间最大的备选目录"),
			bf("min_free_gb", "主目录剩余空间阈值", KindFloat, "GB", "低于它即视为「满」；配置了备选目录且为 0 时默认 10").check(atLeast(0)),
			bf("overseas_proxy", "海外平台代理", KindString, "", "Twitch / SOOP 专用，如 http://127.0.0.1:7890；留空回退环境变量"),
		},
	},
	{
		Title: "弹幕与过滤",
		Fields: []Field{
			bf("danmaku_enable", "录制弹幕", KindBool, "", "抖音 / B站 / Twitch 录制时同步产出 .xml 弹幕"),
			bf("danmaku_upload", "弹幕随录像上传", KindBool, "", "默认关，弹幕只留在本地"),
			bf("title_block_keywords", "全局标题过滤词", KindString, "", "逗号分隔，如 回放,带货,挂机；命中则跳过不录"),
		},
	},
}

// bf 内置引擎设置的字段：参数名就是把 JSON 键里的下划线换成连字符。
func bf(key, label string, kind Kind, unit, hint string) Field {
	return Field{Key: key, Label: label, Flag: strings.ReplaceAll(key, "_", "-"), Kind: kind, Unit: unit, Hint: hint}
}

func (f Field) enum(values ...string) Field { f.Enum = values; return f }

func (f Field) noZero() Field { f.NoZero = true; return f }

func (f Field) readOnly() Field { f.ReadOnly = true; return f }

func (f Field) restartAll() Field { f.RestartAll = true; return f }

func (f Field) check(fn func(any) error) Field { f.Check = fn; return f }

// AllFields 各小节的全部字段。
func AllFields(sections []Section) []Field {
	var out []Field
	for _, sec := range sections {
		out = append(out, sec.Fields...)
	}
	return out
}
