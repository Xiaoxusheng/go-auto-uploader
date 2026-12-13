package forms

import (
	"fmt"
	"strconv"
	"strings"

	"charm.land/huh/v2"

	"upload/internal/cli/client"
)

// Tri 三态覆盖：跟随全局 / 强制开 / 强制关。数值与服务端的编码一致。
type Tri int

const (
	Follow Tri = iota
	On
	Off
)

// Label 三态的展示文案。
func (t Tri) Label() string {
	switch t {
	case On:
		return "强制开"
	case Off:
		return "强制关"
	}
	return "跟随全局"
}

// Code 三态在命令行上的写法：follow / on / off。
func (t Tri) Code() string {
	switch t {
	case On:
		return "on"
	case Off:
		return "off"
	}
	return "follow"
}

// ParseTri 解析用户输入的三态取值：follow（也认 default / 0）、on（true / 1）、off（false / 2）。
func ParseTri(s string) (Tri, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "follow", "default", "0":
		return Follow, nil
	case "on", "true", "yes", "1":
		return On, nil
	case "off", "false", "no", "2":
		return Off, nil
	}
	return Follow, fmt.Errorf("无法识别 %q（可用: follow / on / off）", s)
}

// HighlightOnlyLabel 「只传高光」三态的展示文案：它「关」的含义与别处相反（关 = 原片也传）。
func HighlightOnlyLabel(t Tri) string {
	switch t {
	case On:
		return "只传高光"
	case Off:
		return "原片与高光都传"
	}
	return "跟随全局"
}

// qualityCodes 服务端认的画质代码。
var qualityCodes = []string{"uhd", "hd", "sd"}

// ParseQuality 解析画质：follow（空）或 uhd / hd / sd，中文别名也认。
func ParseQuality(s string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "follow", "default":
		return "", nil
	case "uhd", "原画":
		return "uhd", nil
	case "hd", "高清":
		return "hd", nil
	case "sd", "标清":
		return "sd", nil
	}
	return "", fmt.Errorf("无法识别 %q（可用: follow / uhd / hd / sd）", s)
}

// QualityLabel 画质的展示文案：跟随全局 / 原画（uhd）…
func QualityLabel(code string) string {
	switch code {
	case "":
		return "跟随全局"
	case "uhd":
		return "原画（uhd）"
	case "hd":
		return "高清（hd）"
	case "sd":
		return "标清（sd）"
	}
	return code
}

// TaskFlags 单主播的 12 项参数。
type TaskFlags struct {
	Record        bool   `json:"record"`
	Screenshot    bool   `json:"screenshot"`
	ShotInterval  int    `json:"shot_interval"`
	Watermark     Tri    `json:"watermark"`
	Quality       string `json:"quality"`
	MaxDuration   int    `json:"max_duration"`
	SegmentTime   int    `json:"segment_time"`
	Window        string `json:"window"`
	Highlight     Tri    `json:"highlight"`
	HighlightOnly Tri    `json:"highlight_only"`
	TitleBlock    string `json:"title_block"`
	Danmaku       Tri    `json:"danmaku"`
}

// TaskFields 单主播的 12 项参数，顺序即表格、表单与 --json 输出里的顺序。
var TaskFields = []Field{
	{Key: "record", Label: "录制视频", Flag: "record", Kind: KindBool, Hint: "true / false", Reopen: true, Note: "变化时重开会话"},
	{Key: "screenshot", Label: "定期截图", Flag: "screenshot", Kind: KindBool, Hint: "true / false", Reopen: true, Note: "变化时重开会话"},
	{Key: "shot_interval", Label: "截图间隔", Flag: "shot-interval", Kind: KindInt, Unit: "秒", Hint: "0 = 跟随全局", Note: "热生效"},
	{Key: "watermark", Label: "截图水印", Flag: "watermark", Kind: KindTri, Hint: "follow / on / off", Reopen: true, Note: "变化时重开会话"},
	{Key: "quality", Label: "画质", Flag: "quality", Kind: KindEnum, Enum: qualityCodes, Hint: "follow / uhd / hd / sd", Reopen: true, Note: "变化时重开会话"},
	{Key: "max_duration", Label: "单场最长录制", Flag: "max-duration", Kind: KindInt, Unit: "分钟", Hint: "0 = 不限制", Note: "热生效"},
	{Key: "segment_time", Label: "切片时长", Flag: "segment-time", Kind: KindInt, Unit: "分钟", Hint: "0 = 跟随全局", Reopen: true, Note: "变化时重开会话"},
	{Key: "window", Label: "录制时段", Flag: "window", Kind: KindString, Hint: "HH:MM-HH:MM，留空 = 全天", Note: "热生效"},
	{Key: "highlight", Label: "高光切片", Flag: "highlight", Kind: KindTri, Hint: "follow / on / off", Note: "热生效（离线后处理）"},
	{Key: "highlight_only", Label: "只传高光", Flag: "highlight-only", Kind: KindTri, Hint: "follow / on / off", Note: "热生效（上传策略）"},
	{Key: "title_block", Label: "标题过滤词", Flag: "title-block", Kind: KindString, Hint: "逗号或竖线分隔，留空 = 不过滤", Note: "热生效"},
	{Key: "danmaku", Label: "弹幕录制", Flag: "danmaku", Kind: KindTri, Hint: "follow / on / off", Reopen: true, Note: "变化时重开会话"},
}

// TaskFlagsFrom 取任务快照里当前的 12 项参数。
func TaskFlagsFrom(t client.BuiltinTask) TaskFlags {
	return TaskFlags{
		Record: t.Record, Screenshot: t.Screenshot, ShotInterval: t.ShotInterval,
		Watermark: Tri(t.Watermark), Quality: t.QualityOverride, MaxDuration: t.MaxDuration,
		SegmentTime: t.SegmentTime, Window: t.Window, Highlight: Tri(t.Highlight),
		HighlightOnly: Tri(t.HighlightOnly), TitleBlock: t.TitleBlock, Danmaku: Tri(t.Danmaku),
	}
}

// taskAccess 每一项的读值、展示、命令行写法与写入 set_flags 请求的方式，与 TaskFields 一一对应。
var taskAccess = [...]struct {
	get  func(TaskFlags) any
	show func(any) string
	spec func(any) string
	set  func(*client.BuiltinControl, any)
}{
	{func(f TaskFlags) any { return f.Record },
		func(v any) string { return Display(v) },
		func(v any) string { return strconv.FormatBool(v.(bool)) },
		func(c *client.BuiltinControl, v any) { c.Record = client.Bool(v.(bool)) }},
	{func(f TaskFlags) any { return f.Screenshot },
		func(v any) string { return Display(v) },
		func(v any) string { return strconv.FormatBool(v.(bool)) },
		func(c *client.BuiltinControl, v any) { c.Screenshot = client.Bool(v.(bool)) }},
	{func(f TaskFlags) any { return f.ShotInterval },
		func(v any) string { return nOr(v, "跟随全局", "秒") },
		func(v any) string { return strconv.Itoa(v.(int)) },
		func(c *client.BuiltinControl, v any) { c.ShotInterval = client.Int(v.(int)) }},
	{func(f TaskFlags) any { return f.Watermark },
		func(v any) string { return v.(Tri).Label() },
		func(v any) string { return v.(Tri).Code() },
		func(c *client.BuiltinControl, v any) { c.Watermark = client.Int(int(v.(Tri))) }},
	{func(f TaskFlags) any { return f.Quality },
		func(v any) string { return QualityLabel(v.(string)) },
		func(v any) string {
			if v.(string) == "" {
				return "follow"
			}
			return v.(string)
		},
		func(c *client.BuiltinControl, v any) { c.Quality = client.Str(v.(string)) }},
	{func(f TaskFlags) any { return f.MaxDuration },
		func(v any) string { return nOr(v, "不限制", "分钟") },
		func(v any) string { return strconv.Itoa(v.(int)) },
		func(c *client.BuiltinControl, v any) { c.MaxDuration = client.Int(v.(int)) }},
	{func(f TaskFlags) any { return f.SegmentTime },
		func(v any) string { return nOr(v, "跟随全局", "分钟") },
		func(v any) string { return strconv.Itoa(v.(int)) },
		func(c *client.BuiltinControl, v any) { c.SegmentTime = client.Int(v.(int)) }},
	{func(f TaskFlags) any { return f.Window },
		func(v any) string { return noneOr(v.(string), "全天") },
		func(v any) string { return v.(string) },
		func(c *client.BuiltinControl, v any) { c.Window = client.Str(v.(string)) }},
	{func(f TaskFlags) any { return f.Highlight },
		func(v any) string { return v.(Tri).Label() },
		func(v any) string { return v.(Tri).Code() },
		func(c *client.BuiltinControl, v any) { c.Highlight = client.Int(int(v.(Tri))) }},
	{func(f TaskFlags) any { return f.HighlightOnly },
		func(v any) string { return HighlightOnlyLabel(v.(Tri)) },
		func(v any) string { return v.(Tri).Code() },
		func(c *client.BuiltinControl, v any) { c.HighlightOnly = client.Int(int(v.(Tri))) }},
	{func(f TaskFlags) any { return f.TitleBlock },
		func(v any) string { return noneOr(strings.ReplaceAll(v.(string), "|", " / "), "不过滤") },
		func(v any) string { return v.(string) },
		func(c *client.BuiltinControl, v any) { c.TitleBlock = client.Str(v.(string)) }},
	{func(f TaskFlags) any { return f.Danmaku },
		func(v any) string { return v.(Tri).Label() },
		func(v any) string { return v.(Tri).Code() },
		func(c *client.BuiltinControl, v any) { c.Danmaku = client.Int(int(v.(Tri))) }},
}

func nOr(v any, zero, unit string) string {
	n := v.(int)
	if n == 0 {
		return zero
	}
	return strconv.Itoa(n) + " " + unit
}

// noneOr 空串换成一段说明文字。
func noneOr(s, empty string) string {
	if s == "" {
		return empty
	}
	return s
}

// Show 第 i 项参数的展示值。
func (f TaskFlags) Show(i int) string { return taskAccess[i].show(taskAccess[i].get(f)) }

// Get 第 i 项参数的比较用取值。
func (f TaskFlags) Get(i int) any { return taskAccess[i].get(f) }

// TaskFieldIndex 按 JSON 字段名找第几项；找不到返回 -1。
func TaskFieldIndex(key string) int {
	for i := range TaskFields {
		if TaskFields[i].Key == key {
			return i
		}
	}
	return -1
}

// Normalize 校验并归一各项取值。
//
// 归一的规则与服务端一致：画质转小写，标题过滤词去重后以竖线连接，时段只做格式校验。
// 服务端对不合法的取值是静默忽略的，所以必须在客户端先拦下来，否则用户会以为改成功了。
func (f TaskFlags) Normalize() (TaskFlags, error) {
	out := f
	var err error
	if out.Quality, err = ParseQuality(f.Quality); err != nil {
		return f, err
	}
	if err := ValidateWindow(f.Window); err != nil {
		return f, err
	}
	for _, item := range []struct {
		name string
		v    Tri
	}{{"截图水印", f.Watermark}, {"高光切片", f.Highlight}, {"只传高光", f.HighlightOnly}, {"弹幕录制", f.Danmaku}} {
		if item.v < Follow || item.v > Off {
			return f, fmt.Errorf("%s 的取值 %d 超出范围（0 跟随全局 / 1 开 / 2 关）", item.name, item.v)
		}
	}
	out.TitleBlock = normalizeKeywords(f.TitleBlock)
	return out, nil
}

// ValidateWindow 校验录制时段：留空表示全天，否则必须是 HH:MM-HH:MM，起止不能相同。
// 结束侧允许 24:00；起始早于结束是普通时段，反之是跨午夜时段（如 20:00-02:00）。
func ValidateWindow(s string) error {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	if _, _, ok := parseWindow(s); !ok {
		return fmt.Errorf("录制时段 %q 格式不对：应形如 20:00-02:00（留空 = 全天，起止不能相同）", s)
	}
	return nil
}

// parseWindow 与服务端的 parseRecordWindow 判定规则一致。
func parseWindow(s string) (start, end int, ok bool) {
	l, r, found := strings.Cut(s, "-")
	if !found {
		return 0, 0, false
	}
	if start, ok = parseClock(l); !ok {
		return 0, 0, false
	}
	if end, ok = parseClock(r); !ok || start == end {
		return 0, 0, false
	}
	return start, end, true
}

// parseClock 解析 HH:MM 为当日分钟数；结束侧的 24:00 也认。
func parseClock(s string) (int, bool) {
	h, m, found := strings.Cut(strings.TrimSpace(s), ":")
	if !found {
		return 0, false
	}
	hh, err1 := strconv.Atoi(strings.TrimSpace(h))
	mm, err2 := strconv.Atoi(strings.TrimSpace(m))
	if err1 != nil || err2 != nil || mm < 0 || mm > 59 {
		return 0, false
	}
	switch {
	case hh == 24 && mm == 0:
		return 1440, true
	case hh >= 0 && hh <= 23:
		return hh*60 + mm, true
	}
	return 0, false
}

// normalizeKeywords 标题过滤词归一：按逗号 / 竖线 / 分号 / 换行拆分，去空白、按大小写去重，
// 再用竖线连回。与服务端 normalizeTitleBlock 的规则一致，这样「a,b」不会被当成对「a|b」的修改。
func normalizeKeywords(raw string) string {
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == '，' || r == '|' || r == ';' || r == '；' || r == '\n' || r == '\r'
	})
	var out []string
	seen := map[string]bool{}
	for _, p := range parts {
		p = strings.TrimSpace(p)
		key := strings.ToLower(p)
		if p == "" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, p)
	}
	return strings.Join(out, "|")
}

// Set 按字段名写入一项取值（命令行参数原文），返回写入后的参数；该字段不能设置时报错。
// 时长类的负数在这里就拦下——服务端对负数是静默忽略的。
func (f TaskFlags) Set(key, raw string) (TaskFlags, error) {
	i := -1
	for j := range TaskFields {
		if TaskFields[j].Key == key {
			i = j
		}
	}
	if i < 0 {
		return f, fmt.Errorf("未知的参数项 %q", key)
	}
	field := TaskFields[i]
	if field.Kind == KindInt {
		n, err := strconv.Atoi(strings.TrimSpace(raw))
		if err != nil {
			return f, fmt.Errorf("--%s 需要是整数，实际为 %q", field.Flag, raw)
		}
		if n < 0 {
			return f, fmt.Errorf("--%s 不能是负数（实际为 %d）", field.Flag, n)
		}
		out := f
		switch key {
		case "shot_interval":
			out.ShotInterval = n
		case "max_duration":
			out.MaxDuration = n
		case "segment_time":
			out.SegmentTime = n
		}
		return out, nil
	}
	out := f
	// 画质的「跟随全局」不是枚举里的代码，单独解析。
	if key == "quality" {
		q, err := ParseQuality(raw)
		if err != nil {
			return f, fmt.Errorf("--%s %w", field.Flag, err)
		}
		out.Quality = q
		return out, nil
	}
	v, err := field.Parse(raw)
	if err != nil {
		return f, fmt.Errorf("--%s %w", field.Flag, err)
	}
	switch key {
	case "record":
		out.Record = v.(bool)
	case "screenshot":
		out.Screenshot = v.(bool)
	case "watermark":
		out.Watermark = v.(Tri)
	case "window":
		out.Window = strings.TrimSpace(raw)
	case "highlight":
		out.Highlight = v.(Tri)
	case "highlight_only":
		out.HighlightOnly = v.(Tri)
	case "title_block":
		out.TitleBlock = raw
	case "danmaku":
		out.Danmaku = v.(Tri)
	}
	return out, nil
}

// Change 一项参数的变更。
type Change struct {
	Field
	// From / To 变更前后的展示值。
	From, To string
	// Spec 新值在命令行上的写法，如 --quality uhd。
	Spec string
}

// Changes cur 相对 prev 实际改动的项，按 TaskFields 的顺序。
func Changes(prev, cur TaskFlags) []Change {
	var out []Change
	for i := range TaskFields {
		a, b := taskAccess[i].get(prev), taskAccess[i].get(cur)
		if a == b {
			continue
		}
		out = append(out, Change{
			Field: TaskFields[i],
			From:  taskAccess[i].show(a),
			To:    taskAccess[i].show(b),
			Spec:  "--" + TaskFields[i].Flag + " " + quoteArg(taskAccess[i].spec(b)),
		})
	}
	return out
}

// ChangeJSON 一项变更在 --json 输出里的形态。
type ChangeJSON struct {
	Field   string `json:"field"`
	Label   string `json:"label"`
	From    string `json:"from"`
	To      string `json:"to"`
	Spec    string `json:"spec"`
	Reopens bool   `json:"reopens"`
}

// JSON 变更的 --json 形态。
func (c Change) JSON() ChangeJSON {
	return ChangeJSON{Field: c.Key, Label: c.Label, From: c.From, To: c.To, Spec: c.Spec, Reopens: c.Reopen}
}

// quoteArg 值里有空白、竖线，或者为空时加引号，保证回显出来的命令可以原样复制执行。
func quoteArg(s string) string {
	if s == "" || strings.ContainsAny(s, " \t|,;") {
		return strconv.Quote(s)
	}
	return s
}

// Reopens 变更里会让服务端重开录制会话的字段名；空表示都是热生效。
func Reopens(changes []Change) []string {
	var out []string
	for _, c := range changes {
		if c.Reopen {
			out = append(out, c.Label)
		}
	}
	return out
}

// Control 生成 set_flags 请求：只带上 cur 相对 prev 实际改动的项，其余字段保持不动。
// ok 为 false 表示没有任何改动。
func Control(platform, roomID string, prev, cur TaskFlags) (ctl client.BuiltinControl, ok bool) {
	ctl = client.BuiltinControl{Action: "set_flags", Platform: platform, RoomID: roomID}
	for i := range TaskFields {
		a, b := taskAccess[i].get(prev), taskAccess[i].get(cur)
		if a == b {
			continue
		}
		taskAccess[i].set(&ctl, b)
		ok = true
	}
	return ctl, ok
}

// TaskFlagsEditor 单主播参数的交互表单。打开时读入当前值，提交后用 Apply 取回结果。
type TaskFlagsEditor struct {
	Form *huh.Form

	record, screenshot                     bool
	shotInterval, maxDuration, segmentTime string
	watermark, highlight, highlightOnly    Tri
	danmaku                                Tri
	quality, window, titleBlock            string
}

// NewTaskFlagsEditor 为当前值 cur 建一张 12 项参数的表单。
func NewTaskFlagsEditor(cur TaskFlags, theme huh.Theme, width int) *TaskFlagsEditor {
	e := &TaskFlagsEditor{
		record: cur.Record, screenshot: cur.Screenshot,
		shotInterval: strconv.Itoa(cur.ShotInterval), maxDuration: strconv.Itoa(cur.MaxDuration),
		segmentTime: strconv.Itoa(cur.SegmentTime),
		watermark:   cur.Watermark, highlight: cur.Highlight, highlightOnly: cur.HighlightOnly,
		danmaku: cur.Danmaku, quality: cur.Quality, window: cur.Window, titleBlock: cur.TitleBlock,
	}
	tri := func(title string, v *Tri, only bool) *huh.Select[Tri] {
		labels := [3]string{"跟随全局", "强制开", "强制关"}
		if only {
			labels = [3]string{"跟随全局", "只传高光", "原片与高光都传"}
		}
		return huh.NewSelect[Tri]().
			Title(title).
			Options(huh.NewOption(labels[0], Follow), huh.NewOption(labels[1], On), huh.NewOption(labels[2], Off)).
			Value(v)
	}
	number := func(title, hint string, v *string) *huh.Input {
		return huh.NewInput().Title(title).Value(v).Placeholder(hint).Validate(func(s string) error {
			if _, err := ParseNonNegative(title, s); err != nil {
				return err
			}
			return nil
		})
	}
	e.Form = huh.NewForm(
		huh.NewGroup(
			huh.NewConfirm().Title("录制视频").Value(&e.record).Affirmative("开").Negative("关"),
			huh.NewSelect[string]().
				Title("画质").
				Options(
					huh.NewOption("跟随全局", ""), huh.NewOption("原画（uhd）", "uhd"),
					huh.NewOption("高清（hd）", "hd"), huh.NewOption("标清（sd）", "sd"),
				).
				Value(&e.quality),
			number("切片时长（分钟）", "0 = 跟随全局", &e.segmentTime),
			number("单场最长录制（分钟）", "0 = 不限制", &e.maxDuration),
			huh.NewInput().Title("录制时段").Value(&e.window).Placeholder("HH:MM-HH:MM，留空 = 全天").Validate(ValidateWindow),
		).Title("录制"),
		huh.NewGroup(
			huh.NewConfirm().Title("定期截图").Value(&e.screenshot).Affirmative("开").Negative("关"),
			number("截图间隔（秒）", "0 = 跟随全局", &e.shotInterval),
			tri("截图水印", &e.watermark, false),
			tri("弹幕录制", &e.danmaku, false),
		).Title("截图与弹幕"),
		huh.NewGroup(
			tri("高光切片", &e.highlight, false),
			tri("只传高光", &e.highlightOnly, true),
		).Title("高光与上传"),
		huh.NewGroup(
			huh.NewInput().Title("标题过滤词").Value(&e.titleBlock).Placeholder("逗号或竖线分隔，留空 = 不过滤"),
		).Title("过滤"),
	).WithTheme(theme)
	if width > 0 {
		e.Form = e.Form.WithWidth(width)
	}
	return e
}

// ParseNonNegative 解析非负整数，报错里带上字段名。
func ParseNonNegative(name, s string) (int, error) {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return 0, fmt.Errorf("%s 需要是非负整数，实际为 %q", name, s)
	}
	if n < 0 {
		return 0, fmt.Errorf("%s 不能是负数（实际为 %d）", name, n)
	}
	return n, nil
}

// Apply 取回表单里的值。输入框在填写时就已校验，这里只是把文本转成数值。
func (e *TaskFlagsEditor) Apply() (TaskFlags, error) {
	f := TaskFlags{
		Record: e.record, Screenshot: e.screenshot, Watermark: e.watermark, Quality: e.quality,
		Window: strings.TrimSpace(e.window), Highlight: e.highlight, HighlightOnly: e.highlightOnly,
		TitleBlock: e.titleBlock, Danmaku: e.danmaku,
	}
	for _, item := range []struct {
		name string
		dst  *int
		src  string
	}{
		{"截图间隔（秒）", &f.ShotInterval, e.shotInterval},
		{"单场最长录制（分钟）", &f.MaxDuration, e.maxDuration},
		{"切片时长（分钟）", &f.SegmentTime, e.segmentTime},
	} {
		n, err := ParseNonNegative(item.name, item.src)
		if err != nil {
			return f, err
		}
		*item.dst = n
	}
	return f.Normalize()
}
