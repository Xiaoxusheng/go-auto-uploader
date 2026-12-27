package forms

import (
	"strings"
	"testing"

	"upload/internal/cli/client"
)

func TestFieldParse(t *testing.T) {
	// 布尔：中英文与 0/1 都认。
	bf := Field{Key: "b", Label: "开关", Kind: KindBool}
	for _, s := range []string{"true", "TRUE", "1", "on", "开", "是"} {
		if v, err := bf.Parse(s); err != nil || v != true {
			t.Errorf("Parse(%q) = %v, %v; want true", s, v, err)
		}
	}
	for _, s := range []string{"false", "0", "off", "关", "否"} {
		if v, err := bf.Parse(s); err != nil || v != false {
			t.Errorf("Parse(%q) = %v, %v; want false", s, v, err)
		}
	}
	if _, err := bf.Parse("maybe"); err == nil {
		t.Error("非法布尔值应报错")
	}

	// 整数 / 浮点 + NoZero + Check。
	intF := Field{Key: "n", Label: "间隔", Unit: "秒", Kind: KindInt, NoZero: true, Check: atLeast(10)}
	if v, err := intF.Parse("30"); err != nil || v != int64(30) {
		t.Errorf("Parse(30) = %v, %v", v, err)
	}
	if _, err := intF.Parse("0"); err == nil || !strings.Contains(err.Error(), "不能设为 0") {
		t.Errorf("NoZero 对 0 应报错，得到 %v", err)
	}
	if _, err := intF.Parse("5"); err == nil || !strings.Contains(err.Error(), "不能小于 10") {
		t.Errorf("atLeast(10) 对 5 应报错，得到 %v", err)
	}
	if _, err := intF.Parse("abc"); err == nil {
		t.Error("非整数应报错")
	}

	fltF := Field{Key: "r", Label: "迟滞", Kind: KindFloat, Check: zeroOrBetween(0, 1)}
	if v, err := fltF.Parse("0"); err != nil || v != float64(0) {
		t.Errorf("zeroOrBetween 对 0 应允许，得到 %v, %v", v, err)
	}
	if v, err := fltF.Parse("0.8"); err != nil || v != 0.8 {
		t.Errorf("zeroOrBetween 对 0.8 = %v, %v", v, err)
	}
	if _, err := fltF.Parse("1"); err == nil {
		t.Error("zeroOrBetween(0, 1) 对 1 应报错")
	}
	if _, err := fltF.Parse("-0.1"); err == nil {
		t.Error("zeroOrBetween(0, 1) 对负数应报错")
	}

	betF := Field{Key: "w", Label: "并行", Kind: KindInt, Check: between(1, 4)}
	if _, err := betF.Parse("4"); err != nil {
		t.Errorf("between(1,4) 对 4 不应报错: %v", err)
	}
	if _, err := betF.Parse("5"); err == nil {
		t.Error("between(1,4) 对 5 应报错")
	}

	// 枚举：大小写不敏感，返回规范值。
	enF := Field{Key: "q", Label: "画质", Kind: KindEnum, Enum: []string{"uhd", "hd", "sd"}, NoZero: true}
	if v, err := enF.Parse("UHD"); err != nil || v != "uhd" {
		t.Errorf("枚举 Parse(UHD) = %v, %v", v, err)
	}
	if _, err := enF.Parse("4k"); err == nil {
		t.Error("未知枚举值应报错")
	}

	// 数组：中英文逗号与 JSON 数组都认。
	arrF := Field{Key: "dirs", Label: "目录", Kind: KindStrings}
	v, err := arrF.Parse("/a，/b,  /c ")
	if err != nil || Display(v) != "/a, /b, /c" {
		t.Errorf("逗号数组解析 = %v, %v", v, err)
	}
	v, err = arrF.Parse(`["/x","/y"]`)
	if err != nil || Display(v) != "/x, /y" {
		t.Errorf("JSON 数组解析 = %v, %v", v, err)
	}
	v, err = arrF.Parse("")
	if err != nil || len(DisplayList(v)) != 0 {
		t.Errorf("空数组解析 = %v, %v", v, err)
	}
	if _, err := arrF.Parse(`[bad json`); err == nil {
		t.Error("损坏 JSON 数组应报错")
	}

	// 三态。
	triF := Field{Key: "t", Label: "水印", Kind: KindTri}
	if v, err := triF.Parse("on"); err != nil || v != On {
		t.Errorf("三态 Parse(on) = %v, %v", v, err)
	}
	if v, err := triF.Parse("off"); err != nil || v != Off {
		t.Errorf("三态 Parse(off) = %v, %v", v, err)
	}
	if v, err := triF.Parse("follow"); err != nil || v != Follow {
		t.Errorf("三态 Parse(follow) = %v, %v", v, err)
	}
	if _, err := triF.Parse("bogus"); err == nil {
		t.Error("非法三态应报错")
	}
}

func TestSameAndDisplay(t *testing.T) {
	if !Same(float64(60), int64(60)) {
		t.Error("float64(60) 与 int64(60) 应判相等")
	}
	if !Same(nil, nil) || Same(nil, "") {
		t.Error("nil 比较异常")
	}
	if Same(true, false) || !Same(true, true) {
		t.Error("bool 比较异常")
	}
	if got := Display(float64(12)); got != "12" {
		t.Errorf("整数浮点应去掉小数点，得到 %q", got)
	}
	if got := Display(1.25); got != "1.25" {
		t.Errorf("小数应保留精度，得到 %q", got)
	}
	if got := Text(Field{Kind: KindBool}, true); got != "true" {
		t.Errorf("Text(bool, true) = %q", got)
	}
	if got := Text(Field{Kind: KindBool}, false); got != "false" {
		t.Errorf("Text(bool, false) = %q", got)
	}
}

func TestValidateWindow(t *testing.T) {
	okCases := []string{"", "  ", "08:00-22:00", "20:00-02:00", "00:00-24:00", "18:30-24:00"}
	for _, s := range okCases {
		if err := ValidateWindow(s); err != nil {
			t.Errorf("ValidateWindow(%q) 不应报错: %v", s, err)
		}
	}
	badCases := []string{"08:00-08:00", "24:00-24:00", "25:00-26:00", "08:60-09:00", "08:00", "24:01-01:00", "ab:cd-ef:gh", "-1:00-02:00"}
	for _, s := range badCases {
		if err := ValidateWindow(s); err == nil {
			t.Errorf("ValidateWindow(%q) 应报错", s)
		}
	}
}

func TestNormalizeKeywords(t *testing.T) {
	cases := [][2]string{
		{"", ""},
		{"带货,回放", "带货|回放"},
		{"带货，回放；挂机|带货\n睡觉", "带货|回放|挂机|睡觉"},
		{"PK, pk, Pk", "PK"},
		{" , | ; ", ""},
	}
	for _, c := range cases {
		if got := normalizeKeywords(c[0]); got != c[1] {
			t.Errorf("normalizeKeywords(%q) = %q, want %q", c[0], got, c[1])
		}
	}
}

func TestTaskFlagsFlow(t *testing.T) {
	task := client.BuiltinTask{
		Platform:        "Douyin",
		RoomID:          "1001",
		Record:          true,
		Screenshot:      true,
		QualityOverride: "hd",
		TitleBlock:      "回放|带货",
	}
	prev, err := TaskFlagsFrom(task).Normalize()
	if err != nil {
		t.Fatalf("Normalize 失败: %v", err)
	}

	// 同义标题词「回放,带货」归一后与「回放|带货」相同，不应视为改动。
	same, err := prev.Set("title_block", "回放,带货")
	if err != nil {
		t.Fatal(err)
	}
	same, err = same.Normalize()
	if err != nil {
		t.Fatal(err)
	}
	if ch := Changes(prev, same); len(ch) != 0 {
		t.Errorf("同义标题词不应产生改动，得到 %+v", ch)
	}
	if _, ok := Control("Douyin", "1001", prev, same); ok {
		t.Error("无改动时 Control 应返回 ok=false")
	}

	// 修改画质（重开会话）+ 录制时段（热生效）。
	cur, err := prev.Set("quality", "uhd")
	if err != nil {
		t.Fatal(err)
	}
	cur, err = cur.Set("window", "20:00-02:00")
	if err != nil {
		t.Fatal(err)
	}
	cur, err = cur.Set("highlight_only", "on")
	if err != nil {
		t.Fatal(err)
	}
	cur, err = cur.Normalize()
	if err != nil {
		t.Fatal(err)
	}

	changes := Changes(prev, cur)
	if len(changes) != 3 {
		t.Fatalf("应有 3 项改动，得到 %d: %+v", len(changes), changes)
	}
	reopens := Reopens(changes)
	if len(reopens) != 1 || reopens[0] != "画质" {
		t.Errorf("Reopens = %v, want [画质]", reopens)
	}

	// Control 只应携带实际改动的 3 个指针字段，其余保持 nil。
	ctl, ok := Control("Douyin", "1001", prev, cur)
	if !ok {
		t.Fatal("有改动时 Control 应返回 ok=true")
	}
	if ctl.Action != "set_flags" || ctl.Quality == nil || *ctl.Quality != "uhd" ||
		ctl.Window == nil || *ctl.Window != "20:00-02:00" ||
		ctl.HighlightOnly == nil || *ctl.HighlightOnly != int(On) {
		t.Errorf("Control 改动字段不符: %+v", ctl)
	}
	if ctl.Record != nil || ctl.Screenshot != nil || ctl.SegmentTime != nil || ctl.Danmaku != nil {
		t.Errorf("未改动字段必须为 nil: %+v", ctl)
	}

	// 非法取值：负数 / 越界三态 / 非法画质 / 未知键。
	if _, err := prev.Set("segment_time", "-1"); err == nil {
		t.Error("负数切片时长应报错")
	}
	if _, err := prev.Set("quality", "4k"); err == nil {
		t.Error("非法画质应报错")
	}
	if _, err := prev.Set("unknown_key", "1"); err == nil {
		t.Error("未知参数键应报错")
	}
	bad := prev
	bad.Watermark = Tri(9)
	if _, err := bad.Normalize(); err == nil {
		t.Error("越界三态 Normalize 应报错")
	}
}

func TestDraftValuesAndSet(t *testing.T) {
	// 当前值里某些 NoZero 字段恰好是 0（例如旧配置缺失），没动过这些字段时不该拦住整张表单。
	cur := map[string]any{
		"quality":                 "uhd",
		"segment_time":            float64(60),
		"check_interval":          float64(30),
		"screenshot_interval":     float64(0), // 故意不满足 NoZero
		"save_path":               "./downloads",
		"highlight_motion_weight": float64(1.0),
		"highlight_audio_weight":  float64(0),
	}
	draft := NewDraft(cur, BuiltinSections)
	// 只改 segment_time 为 90，不动 screenshot_interval。
	*draft.text["segment_time"] = "90"
	vals, err := draft.Values(BuiltinSections)
	if err != nil {
		t.Fatalf("未改动非法初始值不应阻止提交: %v", err)
	}
	if !Same(vals["segment_time"], int64(90)) {
		t.Errorf("segment_time = %v, want 90", vals["segment_time"])
	}
	if !Same(vals["screenshot_interval"], float64(0)) {
		t.Errorf("未改动字段应原样带回，得到 %v", vals["screenshot_interval"])
	}

	// 把画面与音频权重同时改成 0：应触发高光小节的跨字段 Check。
	*draft.text["highlight_motion_weight"] = "0"
	if _, err := draft.Values(BuiltinSections); err == nil || !strings.Contains(err.Error(), "不能同时为 0") {
		t.Errorf("两权重同时为 0 应被小节约束拦下，得到 %v", err)
	}

	// Lookup / Set 校验只读与未知字段。
	if err := Set(map[string]any{}, BuiltinSections, "highlight_merge_gap", "0"); err != nil {
		t.Fatalf("合并间隔允许 0: %v", err)
	}
	if err := Set(map[string]any{}, BuiltinSections, "highlight_merge_gap", "-1"); err == nil {
		t.Fatal("合并间隔不能为负数")
	}
	if f, ok := Lookup(BuiltinSections, "--segment-time"); !ok || f.Key != "segment_time" {
		t.Errorf("Lookup(--segment-time) = %+v, %v", f, ok)
	}
	if err := Set(map[string]any{}, BuiltinSections, "check_interval", "10"); err == nil || !strings.Contains(err.Error(), "配置文件") {
		t.Errorf("只读字段应报错，得到 %v", err)
	}
	if err := Set(map[string]any{}, BuiltinSections, "not_exist", "1"); err == nil {
		t.Error("未知字段应报错")
	}
	if names := FlagNames(BuiltinSections); len(names) == 0 {
		t.Error("FlagNames 不应为空")
	}
}
