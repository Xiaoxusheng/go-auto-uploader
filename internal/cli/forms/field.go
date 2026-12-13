// Package forms 定义 ucli 的交互表单（基于 Huh）与配套的字段目录。
//
// 命令行的交互式子命令（如 ucli live config edit）与全屏 TUI 共用这里的字段定义、取值解析与
// 校验：两种入口提交给服务端的值因此完全一致，校验规则也只写一遍。
package forms

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// Kind 字段的取值类型，决定命令行怎么解析、表单里用什么控件。
type Kind int

const (
	KindBool Kind = iota
	KindInt
	KindFloat
	KindString
	// KindEnum 取值限定在 Enum 里的字符串。
	KindEnum
	// KindStrings 字符串数组，命令行与表单里用逗号分隔。
	KindStrings
	// KindTri 三态覆盖：跟随全局 / 强制开 / 强制关，见 Tri。
	KindTri
)

// Field 一项可设置的配置字段。
type Field struct {
	// Key 标识：内置引擎设置用 JSON 键，系统配置用点路径（如 builtin.quality）。
	Key string
	// Label 中文名。
	Label string
	// Flag 命令行参数名（不含 --）；为空表示不能在命令行上直接改。
	Flag string
	Kind Kind
	// Enum KindEnum 的可选值。
	Enum []string
	// Unit 单位，如「秒」「分钟」；只用于展示。
	Unit string
	// Hint 取值说明，也是表单里的占位文本。
	Hint string
	// ReadOnly 为 true 表示服务端不接受修改，只能查看。
	ReadOnly bool
	// NoZero 为 true 表示服务端把 0 / 空值当作「未提交」：设了也不会生效，所以干脆拒绝。
	NoZero bool
	// RestartAll 为 true 表示修改会让服务端重开所有正在进行的录制（内置引擎的 video_watermark_enable）。
	RestartAll bool
	// Secret 为 true 表示是密钥，默认脱敏显示。
	Secret bool
	// Reopen 该项实际变化时，服务端会重开正在进行的录制会话。
	Reopen bool
	// Note 生效方式说明，如「热生效」。
	Note string
	// Check 取值范围校验：服务端对越界值是静默改写的，客户端要原样拦下并说明合法范围。
	Check func(any) error
}

// UnitLabel 带单位的名称：截图间隔（秒）。
func (f Field) UnitLabel() string {
	if f.Unit == "" {
		return f.Label
	}
	return f.Label + "（" + f.Unit + "）"
}

// Parse 把命令行或表单里的文本按字段类型解析成 JSON 值。
// 布尔与枚举大小写不敏感；数组允许逗号分隔，也允许直接给 JSON 数组。
// 解析之后再做两项校验：零值表示「未提交」的字段不许设零，有取值范围的字段不许越界。
func (f Field) Parse(s string) (any, error) {
	s = strings.TrimSpace(s)
	var (
		v   any
		err error
	)
	switch f.Kind {
	case KindBool:
		switch strings.ToLower(s) {
		case "true", "1", "on", "开", "是":
			v = true
		case "false", "0", "off", "关", "否":
			v = false
		default:
			return nil, fmt.Errorf("%s 需要是 true / false，实际为 %q", f.Label, s)
		}
	case KindInt:
		v, err = strconv.ParseInt(s, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("%s 需要是整数，实际为 %q", f.UnitLabel(), s)
		}
	case KindFloat:
		v, err = strconv.ParseFloat(s, 64)
		if err != nil {
			return nil, fmt.Errorf("%s 需要是数字，实际为 %q", f.UnitLabel(), s)
		}
	case KindEnum:
		for _, e := range f.Enum {
			if strings.EqualFold(e, s) {
				v = e
				break
			}
		}
		if v == nil {
			return nil, fmt.Errorf("%s 无法识别 %q（可用: %s）", f.Label, s, strings.Join(f.Enum, " / "))
		}
	case KindStrings:
		if strings.HasPrefix(s, "[") {
			var list []string
			if err := json.Unmarshal([]byte(s), &list); err != nil {
				return nil, fmt.Errorf("%s 需要是 JSON 字符串数组或逗号分隔的列表，实际为 %q", f.Label, s)
			}
			v = toList(list)
		} else {
			v = toList(splitList(s))
		}
	case KindTri:
		if v, err = ParseTri(s); err != nil {
			return nil, err
		}
	default:
		v = s
	}
	if f.NoZero && isZero(v) {
		return nil, fmt.Errorf("%s 不能设为 0 或空：服务端把零值当作「未提交」，设了也不会生效", f.Label)
	}
	if f.Check != nil {
		if err := f.Check(v); err != nil {
			return nil, fmt.Errorf("%s %w", f.UnitLabel(), err)
		}
	}
	return v, nil
}

// isZero 是否为零值 / 空值 / 空数组。
func isZero(v any) bool {
	if x, ok := asNumber(v); ok {
		return x == 0
	}
	if v == nil {
		return true
	}
	return strings.TrimSpace(Display(v)) == ""
}

// between 取值必须落在 [lo, hi] 内。
func between(lo, hi float64) func(any) error {
	return func(v any) error {
		if x, _ := asNumber(v); x < lo || x > hi {
			return fmt.Errorf("需要落在 %s ~ %s 之间，实际为 %s", Display(lo), Display(hi), Display(v))
		}
		return nil
	}
}

// atLeast 取值不能小于 lo。
func atLeast(lo float64) func(any) error {
	return func(v any) error {
		if x, _ := asNumber(v); x < lo {
			return fmt.Errorf("不能小于 %s，实际为 %s", Display(lo), Display(v))
		}
		return nil
	}
}

// zeroOrBetween 0 表示关闭，否则必须落在 (lo, hi) 内。
func zeroOrBetween(lo, hi float64) func(any) error {
	return func(v any) error {
		x, _ := asNumber(v)
		if x == 0 {
			return nil
		}
		if x < lo || x >= hi {
			return fmt.Errorf("需要是 0（关闭）或落在 %s ~ %s 之间，实际为 %s", Display(lo), Display(hi), Display(v))
		}
		return nil
	}
}

// splitList 按英文 / 中文逗号拆分列表，去掉首尾空白与空项。
func splitList(s string) []string {
	var out []string
	for _, part := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == '，' }) {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

// toList []string → []any，方便与 JSON 解出的数组统一处理。
func toList(items []string) []any {
	out := make([]any, len(items))
	for i, s := range items {
		out[i] = s
	}
	return out
}

// Display 把 JSON 值渲染成一行展示文本：布尔显示为 开 / 关，数字去掉多余的 0。
func Display(v any) string {
	switch v := v.(type) {
	case nil:
		return ""
	case bool:
		if v {
			return "开"
		}
		return "关"
	case string:
		return v
	case float64:
		if v == float64(int64(v)) {
			return strconv.FormatInt(int64(v), 10)
		}
		return strconv.FormatFloat(v, 'f', -1, 64)
	case int:
		return strconv.Itoa(v)
	case int64:
		return strconv.FormatInt(v, 10)
	case []any:
		parts := make([]string, len(v))
		for i, item := range v {
			parts[i] = Display(item)
		}
		return strings.Join(parts, ", ")
	case []string:
		return strings.Join(v, ", ")
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	return string(raw)
}

// DisplayList 数组逐项显示，用于一行一个值的场景（如监控目录、备选目录）。
func DisplayList(v any) []string {
	switch v := v.(type) {
	case []any:
		out := make([]string, len(v))
		for i, item := range v {
			out[i] = Display(item)
		}
		return out
	case []string:
		return append([]string(nil), v...)
	}
	if s := Display(v); s != "" {
		return []string{s}
	}
	return nil
}

// Same 两个 JSON 值是否相等。数字统一按数值比较：GET 解出来是 float64，
// 命令行解析出来可能是 int64，不能直接用 == 比。
func Same(a, b any) bool {
	if x, ok := asNumber(a); ok {
		y, ok := asNumber(b)
		return ok && x == y
	}
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return Display(a) == Display(b)
}

// asNumber 把各种数值类型统一成 float64。
func asNumber(v any) (float64, bool) {
	switch v := v.(type) {
	case float64:
		return v, true
	case float32:
		return float64(v), true
	case int:
		return float64(v), true
	case int64:
		return float64(v), true
	case json.Number:
		x, err := v.Float64()
		return x, err == nil
	}
	return 0, false
}

// Text 把 JSON 值转成表单里的初始文本：数组用逗号拼回，布尔给对应的文本。
func Text(f Field, v any) string {
	if f.Kind == KindBool {
		if b, ok := v.(bool); ok && b {
			return "true"
		}
		return "false"
	}
	return Display(v)
}
