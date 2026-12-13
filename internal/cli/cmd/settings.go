package cmd

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"upload/internal/cli/forms"
	"upload/internal/cli/theme"
)

// 本文件是「改设置」的通用流程：算出实际改动 → 提交 → 回读核对。
// 内置引擎设置（live config set / edit）与系统配置（config set / edit）共用，
// 两边只是「一份配置怎么按字段取值、怎么提交」不同。

// accessor 一份配置里按字段 Key 取值 / 写值的方式。
// 内置引擎设置是平铺的 JSON 键；系统配置是点路径（builtin.quality）。
type accessor struct {
	get func(values map[string]any, key string) any
	set func(values map[string]any, key string, v any)
}

// flatAccessor 平铺键：直接查 map。
var flatAccessor = accessor{
	get: func(values map[string]any, key string) any { return values[key] },
	set: func(values map[string]any, key string, v any) { values[key] = v },
}

// dotAccessor 点路径键（如 builtin.highlight_source_retention_days），
// 读不到中间层时返回 nil，写入时自动补齐缺失的嵌套 map。
var dotAccessor = accessor{
	get: getDotPath,
	set: setDotPath,
}

func getDotPath(values map[string]any, key string) any {
	parts := strings.Split(key, ".")
	var cur any = values
	for _, p := range parts {
		m, ok := cur.(map[string]any)
		if !ok || m == nil {
			return nil
		}
		cur = m[p]
	}
	return cur
}

func setDotPath(values map[string]any, key string, v any) {
	parts := strings.Split(key, ".")
	cur := values
	for i := 0; i < len(parts)-1; i++ {
		sub, ok := cur[parts[i]].(map[string]any)
		if !ok || sub == nil {
			sub = map[string]any{}
			cur[parts[i]] = sub
		}
		cur = sub
	}
	cur[parts[len(parts)-1]] = v
}

// deepCloneMap 深拷贝 JSON map 与切片，保证 planSettings 写嵌套点路径时不污染原快照 cur。
func deepCloneMap(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = deepCloneVal(v)
	}
	return out
}

func deepCloneVal(v any) any {
	switch x := v.(type) {
	case map[string]any:
		return deepCloneMap(x)
	case []any:
		cp := make([]any, len(x))
		for i, item := range x {
			cp[i] = deepCloneVal(item)
		}
		return cp
	default:
		return v
	}
}

// settingChange 一项设置的前后值。
type settingChange struct {
	Field forms.Field
	From  any
	To    any
}

// settingJSON settingChange 在 --json 输出里的形态。
type settingJSON struct {
	Field string `json:"field"`
	Label string `json:"label"`
	From  string `json:"from"`
	To    string `json:"to"`
}

// settingPlan 一次修改的计划：要改哪些项、改完的整份配置、是否会重开录制。
type settingPlan struct {
	Changes []settingChange
	// Next 提交给服务端的完整配置（当前配置 + 改动）。服务端是按字段合并或整包替换的，
	// 没改的字段必须原样带上。
	Next map[string]any
	// RestartAll 改动里有会让服务端重开所有正在进行的录制的项。
	RestartAll bool
}

// planSettings 把改动套在当前配置上：去掉「值没变」的项，再跑一遍各小节的跨字段约束。
// 一项实际改动都没有时返回 nil。
func planSettings(sections []forms.Section, acc accessor, cur, edits map[string]any) (*settingPlan, error) {
	next := deepCloneMap(cur)
	var (
		changes []settingChange
		restart bool
	)
	for _, f := range forms.AllFields(sections) {
		if f.ReadOnly || f.Flag == "" {
			continue
		}
		v, ok := edits[f.Key]
		if !ok || forms.Same(acc.get(cur, f.Key), v) {
			continue
		}
		acc.set(next, f.Key, v)
		changes = append(changes, settingChange{Field: f, From: acc.get(cur, f.Key), To: v})
		restart = restart || f.RestartAll
	}
	for _, sec := range sections {
		if sec.Check == nil {
			continue
		}
		values := map[string]any{}
		for _, f := range sec.Fields {
			values[f.Key] = acc.get(next, f.Key)
		}
		if err := sec.Check(values); err != nil {
			return nil, fmt.Errorf("%s：%w", sec.Title, err)
		}
	}
	if len(changes) == 0 {
		return nil, nil
	}
	return &settingPlan{Changes: changes, Next: next, RestartAll: restart}, nil
}

// outcome 一项改动提交后的核实结果。
type outcome int

const (
	// outcomeApplied 服务端已按提交值生效。
	outcomeApplied outcome = iota
	// outcomeNormalized 已生效，但服务端做了归一（如路径清洗、数值钳制），实际值与提交值不同。
	outcomeNormalized
	// outcomeRejected 服务端没有接受：提交之后这项仍是原值。
	outcomeRejected
)

// settingOutcome 一项改动与服务端核实后的实际结果。
type settingOutcome struct {
	change    settingChange
	Effective any
	State     outcome
}

// submitSettings 提交计划并回读核对。
//
// 服务端对不合法的取值是静默忽略或改写的，回执里看不出来，所以提交后必须重新拉一次配置，
// 逐项比对实际值；「提交后仍是原值」才算被拒绝。reload 失败时不核对，按已提交处理。
func submitSettings(ctx context.Context, plan *settingPlan, acc accessor,
	post func(context.Context, map[string]any) error,
	reload func(context.Context) (map[string]any, error)) ([]settingOutcome, error) {
	if err := post(ctx, plan.Next); err != nil {
		return nil, err
	}
	after, err := reload(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]settingOutcome, len(plan.Changes))
	for i, ch := range plan.Changes {
		effective := acc.get(after, ch.Field.Key)
		switch {
		case forms.Same(effective, ch.To):
			out[i] = settingOutcome{change: ch, Effective: ch.To, State: outcomeApplied}
		case forms.Same(effective, ch.From):
			out[i] = settingOutcome{change: ch, Effective: ch.From, State: outcomeRejected}
		default:
			out[i] = settingOutcome{change: ch, Effective: effective, State: outcomeNormalized}
		}
	}
	return out, nil
}

// settingsJSON 修改设置的 --json 结果。
type settingsJSON struct {
	OK      bool          `json:"ok"`
	Changed []settingJSON `json:"changed"`
	// Rejected 服务端没有接受的字段。
	Rejected []settingJSON `json:"rejected"`
	// RestartAll 这次修改是否让服务端重开了所有正在进行的录制。
	RestartAll bool `json:"restart_all"`
}

// settingsResult 汇总核实结果：已生效的（含被归一的）与被拒绝的分开列。
func settingsResult(outcomes []settingOutcome, restart bool) settingsJSON {
	res := settingsJSON{Changed: []settingJSON{}, Rejected: []settingJSON{}, RestartAll: restart}
	for _, o := range outcomes {
		ch := o.change
		item := settingJSON{Field: ch.Field.Key, Label: ch.Field.Label,
			From: valueText(ch.Field, ch.From), To: valueText(ch.Field, ch.To)}
		if o.State == outcomeRejected {
			res.Rejected = append(res.Rejected, item)
			continue
		}
		if o.State == outcomeNormalized {
			item.To = valueText(ch.Field, o.Effective)
		}
		res.Changed = append(res.Changed, item)
	}
	res.OK = len(res.Rejected) == 0
	return res
}

// reportSettings 人类可读的修改回执：逐项列出旧值 → 新值，被拒绝的单独报错。
func reportSettings(outcomes []settingOutcome, th theme.Theme) {
	applied := 0
	for _, o := range outcomes {
		ch, f := o.change, o.change.Field
		from, to := valueText(f, ch.From), valueText(f, ch.To)
		switch o.State {
		case outcomeRejected:
			env.Out.Fail(fmt.Sprintf("%s：%s → %s 未被服务端接受（当前仍为 %s）", f.Label, from, to, from))
			continue
		case outcomeNormalized:
			to += th.Paint(th.Muted(), "（服务端归一为 "+valueText(f, o.Effective)+"）")
		}
		applied++
		env.Out.Println(th.Paint(th.Muted(), th.Icons().Bullet+" "+theme.Pad(f.Label, 16)) +
			th.Paint(th.Muted(), from) + " " + th.Paint(th.Muted(), th.Icons().Arrow) + " " +
			th.PaintBold(th.Primary(), to))
	}
	switch n := len(outcomes); {
	case applied == 0:
		// 一项都没生效：上面已经逐项报过。
	case applied < n:
		env.Out.Warn(fmt.Sprintf("设置只生效了一部分：%d 项成功，%d 项被服务端忽略", applied, n-applied))
	default:
		env.Out.OK(fmt.Sprintf("已更新 %d 项设置", n))
	}
}

// valueText 一项设置的展示值：密钥字段脱敏，带上单位，空值给个占位。
func valueText(f forms.Field, v any) string {
	if forms.Display(v) == "" {
		return "（空）"
	}
	if f.Secret {
		return Mask(forms.Display(v))
	}
	if f.Unit != "" {
		return forms.Display(v) + " " + f.Unit
	}
	return forms.Display(v)
}

// sectionsKV 把一份配置按小节渲染成键值清单。只读项与空值用次文本色标注。
func sectionsKV(sections []forms.Section, acc accessor, values map[string]any, reveal func(forms.Field) bool, th theme.Theme) string {
	blocks := make([]string, 0, len(sections))
	for _, sec := range sections {
		rows := make([][2]string, 0, len(sec.Fields))
		shown := false
		for _, f := range sec.Fields {
			v := acc.get(values, f.Key)
			if f.Secret && (reveal == nil || !reveal(f)) {
				// 密钥默认脱敏：只透露「有没有设」和长度。
				if forms.Display(v) == "" {
					rows = append(rows, [2]string{f.Label, muted(th, "（未设置）")})
					shown = true
				} else {
					rows = append(rows, [2]string{f.Label, Mask(forms.Display(v))})
					shown = true
				}
				continue
			}
			switch list := v.(type) {
			case []any:
				// 数组一行一个值，标签只写在第一行。
				items := forms.DisplayList(list)
				if len(items) == 0 {
					rows = append(rows, [2]string{f.Label, muted(th, "（空）")})
					shown = true
					break
				}
				for i, item := range items {
					label := ""
					if i == 0 {
						label = f.Label
					}
					rows = append(rows, [2]string{label, item})
				}
				shown = true
			default:
				text := forms.Display(v)
				style := func(s string) string { return s }
				if f.ReadOnly {
					style = func(s string) string { return s + muted(th, "（只读）") }
				} else if text == "" {
					text, style = "（空）", func(s string) string { return muted(th, s) }
				}
				rows = append(rows, [2]string{f.Label, style(text)})
				shown = true
			}
		}
		if shown {
			blocks = append(blocks, th.PaintBold(th.Primary(), sec.Title)+"\n"+th.KV(rows, 2))
		}
	}
	return strings.Join(blocks, "\n\n")
}

// fieldsByKey 按 Key 建索引。
func fieldsByKey(sections []forms.Section) map[string]forms.Field {
	out := map[string]forms.Field{}
	for _, f := range forms.AllFields(sections) {
		out[f.Key] = f
	}
	return out
}

// unknownSetting 「未知的设置项」报错，附上拼写相近的候选。
func unknownSetting(sections []forms.Section, key string) error {
	err := fmt.Errorf("未知的设置项 %q", key)
	var names []string
	for _, f := range forms.AllFields(sections) {
		names = append(names, f.Key)
		if f.Flag != "" {
			names = append(names, "--"+f.Flag)
		}
	}
	if near := closestNames(names, key, 3); len(near) > 0 {
		err = fmt.Errorf("%w，是否想输入: %s", err, strings.Join(near, " / "))
	}
	return err
}

// closestNames 与 key 拼写相近的名字，最多 limit 个：忽略大小写后前缀或包含匹配的，
// 以及编辑距离不超过 2 的。用来给「把参数名打错了」指出正确的写法。
func closestNames(names []string, key string, limit int) []string {
	key = strings.ToLower(strings.TrimSpace(key))
	scores := map[string]int{}
	for _, n := range names {
		low := strings.ToLower(n)
		switch {
		case strings.HasPrefix(low, key), strings.Contains(low, key):
			scores[n] = 0
		case levenshtein(low, key) <= 2:
			scores[n] = 1
		}
	}
	out := make([]string, 0, len(scores))
	for n := range scores {
		out = append(out, n)
	}
	sort.Slice(out, func(i, j int) bool {
		if scores[out[i]] != scores[out[j]] {
			return scores[out[i]] < scores[out[j]]
		}
		return out[i] < out[j]
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

// levenshtein 两个字符串的编辑距离（按 rune 计）。
func levenshtein(a, b string) int {
	x, y := []rune(a), []rune(b)
	prev := make([]int, len(y)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(x); i++ {
		cur := make([]int, len(y)+1)
		cur[0] = i
		for j := 1; j <= len(y); j++ {
			cost := 1
			if x[i-1] == y[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev = cur
	}
	return prev[len(y)]
}
