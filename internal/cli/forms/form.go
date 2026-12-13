package forms

import (
	"fmt"
	"strings"

	"charm.land/huh/v2"
)

// Section 表单的一节：标题 + 若干字段。只读字段不进表单。
type Section struct {
	Title  string
	Fields []Field
	// Check 可选：字段之间的约束（如两个权重不能同时为 0），在全部字段解析完之后对整节的值运行。
	Check func(values map[string]any) error
}

// Draft 表单的草稿：字段 → 当前取值。
//
// 布尔单独存放是为了直接绑定到开关控件；其余字段统一是文本，提交时再按字段类型解析，
// 这样输入框里打到一半的非法值不会让表单构造失败。
type Draft struct {
	text map[string]*string
	bool map[string]*bool
	// cur / raw0 打开表单时的取值与文本，用来分辨哪些字段用户动过。
	cur  map[string]any
	raw0 map[string]string
}

// NewDraft 由当前值建草稿。cur 的键是 Field.Key、值是 JSON 值；缺的字段按空值起步。
func NewDraft(cur map[string]any, sections []Section) *Draft {
	d := &Draft{text: map[string]*string{}, bool: map[string]*bool{}, cur: cur, raw0: map[string]string{}}
	for _, sec := range sections {
		for _, f := range sec.Fields {
			if f.ReadOnly {
				continue
			}
			if f.Kind == KindBool {
				v, _ := cur[f.Key].(bool)
				d.bool[f.Key] = &v
				continue
			}
			s := Text(f, cur[f.Key])
			d.text[f.Key] = &s
			d.raw0[f.Key] = s
		}
	}
	return d
}

// Form 按小节生成表单：布尔是开关，枚举是单选，其余是带校验的输入框。
func (d *Draft) Form(sections []Section, theme huh.Theme, width int) *huh.Form {
	groups := make([]*huh.Group, 0, len(sections))
	for _, sec := range sections {
		fields := make([]huh.Field, 0, len(sec.Fields))
		for _, f := range sec.Fields {
			if f.ReadOnly {
				continue
			}
			switch f.Kind {
			case KindBool:
				fields = append(fields, huh.NewConfirm().
					Title(f.Label).Description(f.Hint).
					Value(d.bool[f.Key]).Affirmative("开").Negative("关"))
			case KindEnum:
				opts := make([]huh.Option[string], 0, len(f.Enum)+1)
				if cur := *d.text[f.Key]; cur == "" || !containsFold(f.Enum, cur) {
					opts = append(opts, huh.NewOption("（默认）", ""))
				}
				for _, e := range f.Enum {
					opts = append(opts, huh.NewOption(e, e))
				}
				fields = append(fields, huh.NewSelect[string]().
					Title(f.Label).Description(f.Hint).
					Options(opts...).Value(d.text[f.Key]))
			default:
				initial := d.raw0[f.Key]
				in := huh.NewInput().Title(f.UnitLabel()).Description(f.Hint).
					Value(d.text[f.Key]).Placeholder(f.Hint)
				if f.Kind != KindString {
					in = in.Validate(func(s string) error {
						// 没动过的字段不校验：它的当前值可能本来就不满足提交规则
						//（比如默认为 0 的可选权重），不能因此把光标卡在这里。
						if s == initial {
							return nil
						}
						_, err := f.Parse(s)
						return err
					})
				}
				fields = append(fields, in)
			}
		}
		if len(fields) == 0 {
			continue
		}
		groups = append(groups, huh.NewGroup(fields...).Title(sec.Title))
	}
	form := huh.NewForm(groups...).WithTheme(theme)
	if width > 0 {
		form = form.WithWidth(width)
	}
	return form
}

// Values 取回表单里全部字段的 JSON 值，最后跑一遍各小节的跨字段约束。
func (d *Draft) Values(sections []Section) (map[string]any, error) {
	out := map[string]any{}
	for _, sec := range sections {
		for _, f := range sec.Fields {
			if f.ReadOnly {
				continue
			}
			if f.Kind == KindBool {
				out[f.Key] = *d.bool[f.Key]
				continue
			}
			raw := *d.text[f.Key]
			// 没动过的字段原样带回：理由同 Form，当前值可能本来就不满足提交校验。
			if raw == d.raw0[f.Key] {
				out[f.Key] = d.cur[f.Key]
				continue
			}
			v, err := f.Parse(raw)
			if err != nil {
				return nil, err
			}
			out[f.Key] = v
		}
		if sec.Check != nil {
			if err := sec.Check(out); err != nil {
				return nil, fmt.Errorf("%s：%w", sec.Title, err)
			}
		}
	}
	return out, nil
}

// containsFold 枚举里是否有这个值（大小写不敏感）。
func containsFold(enum []string, s string) bool {
	for _, e := range enum {
		if strings.EqualFold(e, s) {
			return true
		}
	}
	return false
}

// Lookup 在小节里按 Key 或命令行参数名找字段。
func Lookup(sections []Section, key string) (Field, bool) {
	key = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(key)), "--")
	for _, sec := range sections {
		for _, f := range sec.Fields {
			if strings.EqualFold(f.Key, key) || strings.EqualFold(f.Flag, key) {
				return f, true
			}
		}
	}
	return Field{}, false
}

// FlagNames 全部可在命令行上设置的字段名（含 -- 前缀），用于「是否想输入」的建议。
func FlagNames(sections []Section) []string {
	var out []string
	for _, sec := range sections {
		for _, f := range sec.Fields {
			if f.Flag != "" {
				out = append(out, "--"+f.Flag)
			}
		}
	}
	return out
}

// Set 把一项修改写进 values：键是 Field.Key，值是命令行原文。
// 只读字段与未知字段都报错，避免悄悄写出服务端根本不认的东西。
func Set(values map[string]any, sections []Section, key, raw string) error {
	f, ok := Lookup(sections, key)
	if !ok {
		return fmt.Errorf("未知的设置项 %q", key)
	}
	if f.ReadOnly {
		return fmt.Errorf("%s（%s）只能在网页端或配置文件里修改", f.Label, f.Key)
	}
	v, err := f.Parse(raw)
	if err != nil {
		return fmt.Errorf("--%s %w", f.Flag, err)
	}
	values[f.Key] = v
	return nil
}
