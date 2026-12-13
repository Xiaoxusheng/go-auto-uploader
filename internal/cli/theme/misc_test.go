package theme

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestStripEmoji(t *testing.T) {
	cases := map[string]string{
		// Emoji 去掉，前后的正文与空格原样保留。
		"[BUILTIN] 🔄 已热加载 ✅": "[BUILTIN]  已热加载 ",
		"警示 ⚠ 与箭头 ⬆":         "警示  与箭头 ",
		// 组合序列整体去掉：一家人（零宽连接符拼接）、键帽序号。
		"👨‍👩‍👧 家庭": " 家庭",
		"1️⃣ 序号":   "1 序号",
		// 数字、#、* 虽然也能当 Emoji 基础字符，但它们首先就是正文。
		"1 #2 *3": "1 #2 *3",
		// 常用的纯文本符号不是 Emoji：圆点、箭头、版权号。
		"● → ©": "● → ©",
		// 没有 Emoji 时原样返回。
		"纯文本": "纯文本",
	}
	for in, want := range cases {
		if got := StripEmoji(in); got != want {
			t.Errorf("StripEmoji(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestKVAlignsLabels(t *testing.T) {
	out := ansi.Strip(New(true).KV([][2]string{{"Profile", "prod"}, {"登录状态", "✔ 已登录"}}, 2))
	if want := "Profile   prod\n登录状态  ✔ 已登录"; out != want {
		t.Errorf("KV = %q, want %q", out, want)
	}
}

func TestSideBySide(t *testing.T) {
	// 左块最宽 6 列 + 间距 2：右块从第 8 列开始，短的行补齐。
	out := ansi.Strip(SideBySide(2, "甲\n乙乙乙", "右一\n右二"))
	if want := "甲      右一\n乙乙乙  右二"; out != want {
		t.Errorf("SideBySide = %q, want %q", out, want)
	}
}

func TestClassStyleMatchesStatusBadges(t *testing.T) {
	th := New(true)
	for _, cls := range []StatusClass{ClassLive, ClassIdle, ClassTransient, ClassPaused, ClassSkipped, ClassError, ClassUnknown} {
		if st := th.ClassStyle(cls); st.Icon == "" || st.Color == nil {
			t.Errorf("状态大类 %v 缺少图标或颜色", cls)
		}
	}
	// 大类的图标取该类里最有代表性状态的图标，概况行与状态列看起来是同一套符号。
	for status, cls := range map[string]StatusClass{
		"录制中":    ClassLive,
		"监控中":    ClassIdle,
		"花屏重录中":  ClassTransient,
		"已暂停":    ClassPaused,
		"非录制时段":  ClassSkipped,
		"磁盘空间不足": ClassError,
	} {
		if a, b := th.Status(status).Icon, th.ClassStyle(cls).Icon; a != b {
			t.Errorf("%s 的徽章图标 %q 与大类 %v 的图标 %q 不一致", status, a, cls, b)
		}
		if got := ClassOf(status); got != cls {
			t.Errorf("ClassOf(%q) = %v, want %v", status, got, cls)
		}
	}
}

func TestASCIIModeStripsEmojiInCells(t *testing.T) {
	th := New(true).WithASCII(true)
	tb := Table{Columns: []Column{{Title: "主播"}, {Title: "标题"}}, Rows: [][]string{{"爱喝旺仔", "🔄 今晚热舞专场 ✅"}}}
	out := ansi.Strip(tb.Render(th, 0))
	if strings.ContainsAny(out, "🔄✅") {
		t.Errorf("--ascii 下表格单元格里仍残留 Emoji:\n%s", out)
	}
	// 去掉 Emoji 后列宽按剩余内容算，下一列紧跟着对齐。
	if !strings.Contains(out, "爱喝旺仔  今晚热舞专场") {
		t.Errorf("--ascii 下的列对齐不符:\n%s", out)
	}
}

func TestModuleColorSuffixes(t *testing.T) {
	th := New(true)
	// lipgloss 的颜色值本身就是它渲染出的转义序列，可以直接比。
	// 同一模块的调试标签用次文本色，与普通标签区分得开。
	if a, b := fmt.Sprint(th.ModuleColor("TG-BOT")), fmt.Sprint(th.ModuleColor("TG-BOT-DEBUG")); a == b {
		t.Errorf("-DEBUG 后缀应换成次文本色，实际两者都是 %s", a)
	}
	if a, b := fmt.Sprint(th.ModuleColor("BUILTIN")), fmt.Sprint(th.ModuleColor("BUILTIN-ERROR")); a == b {
		t.Errorf("-ERROR 后缀应换成危险色，实际两者都是 %s", a)
	}
}
