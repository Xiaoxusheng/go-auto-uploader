package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"upload/internal/cli/client"
	"upload/internal/cli/theme"
)

// newFakeSpec 一份不依赖网络的视图约定：快照是字符串，每拉取一次编号加一。
// 轮询间隔设得很短，测试里执行续期命令时不用干等。
func newFakeSpec(lines int) (watchSpec, *int) {
	fetches := 0
	return watchSpec{
		Title: "测试视图",
		Poll:  time.Millisecond,
		Fetch: func(ctx context.Context) (any, error) {
			fetches++
			return fmt.Sprintf("fetch-%d", fetches), nil
		},
		Apply: func(ev client.Event, snap any) (any, bool) {
			if ev.Type != "tick" {
				return snap, false
			}
			return fmt.Sprintf("%s+%s", snap, ev.Payload), true
		},
		Render: func(snap any, th theme.Theme, w, h int) string {
			out := make([]string, lines)
			for i := range out {
				out[i] = fmt.Sprintf("快照=%s 第%d行", snap, i+1) + strings.Repeat("很长的内容", 20)
			}
			return strings.Join(out, "\n")
		},
	}, &fetches
}

func newFakeModel(t *testing.T, lines int) (*watchModel, *int) {
	t.Helper()
	spec, fetches := newFakeSpec(lines)
	// Stream 只用来读心跳时延，不运行，不会碰网络。
	return &watchModel{
		spec:   spec,
		th:     theme.New(true),
		stream: client.New("http://127.0.0.1:1").NewStream(),
		width:  100,
		height: 20,
		now:    time.Now(),
	}, fetches
}

// key 构造一个按键消息：q / r / x 等单字符，或 esc、ctrl+c。
func key(s string) tea.KeyPressMsg {
	switch s {
	case "ctrl+c":
		return tea.KeyPressMsg(tea.Key{Code: 'c', Mod: tea.ModCtrl})
	case "esc":
		return tea.KeyPressMsg(tea.Key{Code: tea.KeyEscape})
	}
	return tea.KeyPressMsg(tea.Key{Code: rune(s[0]), Text: s})
}

// update 喂一条消息，返回模型给出的命令（不执行）。
func (m *watchModel) update(msg tea.Msg) tea.Cmd {
	model, cmd := m.Update(msg)
	*m = *model.(*watchModel)
	return cmd
}

// run 执行模型给出的一条命令，并把结果喂回去；Batch 展开一层。
// 结果若又是定时命令的产物（心跳 / 轮询续期），它给出的新定时命令不会被执行，所以停得下来。
func (m *watchModel) run(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	switch msg := cmd().(type) {
	case nil:
	case tea.BatchMsg:
		for _, sub := range msg {
			m.run(sub)
		}
	default:
		m.update(msg)
	}
}

// view 当前视图正文（已去色）。
func (m *watchModel) view() string { return ansi.Strip(m.View().Content) }

func tick(n int) client.Event {
	return client.Event{Type: "tick", Payload: json.RawMessage(`"` + strings.Repeat("x", n) + `"`)}
}

func isQuit(cmd tea.Cmd) bool { return cmd != nil && cmd() == tea.QuitMsg{} }

func TestWatchModelLifecycle(t *testing.T) {
	m, _ := newFakeModel(t, 1)

	// 首屏快照未到：显示加载中。
	if view := m.view(); !strings.Contains(view, "正在加载") {
		t.Errorf("首屏应显示加载中:\n%s", view)
	}
	m.update(fetchMsg{snap: "a"})
	if view := m.view(); !strings.Contains(view, "快照=a") {
		t.Errorf("拉取成功后应显示快照:\n%s", view)
	}

	// 拉取期间已有更新的推送到达：那份拉取结果是过期的，丢弃。
	m.update(tick(1))
	m.update(fetchMsg{snap: "stale"})
	if view := m.view(); !strings.Contains(view, `快照=a+"x"`) || strings.Contains(view, "stale") {
		t.Errorf("过期的拉取结果应被丢弃:\n%s", view)
	}
	// 修订号对得上的拉取结果正常生效。
	m.update(fetchMsg{snap: "fresh", rev: m.rev})
	if view := m.view(); !strings.Contains(view, "快照=fresh") {
		t.Errorf("最新的拉取结果应生效:\n%s", view)
	}
}

func TestWatchModelKeys(t *testing.T) {
	for _, k := range []string{"q", "esc", "ctrl+c"} {
		m, _ := newFakeModel(t, 1)
		if got := key(k).String(); got != k {
			t.Fatalf("测试构造的按键 %q 解析成了 %q", k, got)
		}
		if !isQuit(m.update(key(k))) {
			t.Errorf("按 %s 应退出", k)
		}
	}

	m, fetches := newFakeModel(t, 1)
	if cmd := m.update(key("x")); cmd != nil {
		t.Error("无关按键不应产生命令")
	}
	// 输入不是终端时，Ctrl+C 以信号消息的形式到达。
	if !isQuit(m.update(tea.InterruptMsg{})) {
		t.Error("收到中断信号应退出")
	}

	// r：手动刷新，确实发起了拉取。
	before := *fetches
	m.run(m.update(key("r")))
	if *fetches != before+1 {
		t.Errorf("按 r 后拉取次数应 +1，实际 %d → %d", before, *fetches)
	}
	// 已有拉取在途时不重复发起。
	m.fetching = true
	if cmd := m.update(key("r")); cmd != nil {
		t.Error("已有拉取在途时不应重复发起")
	}
}

func TestWatchModelRecovery(t *testing.T) {
	m, fetches := newFakeModel(t, 1)
	before := *fetches

	// 重连成功：即使已有拉取在途也强制补拉，接上首帧拉取与订阅之间的缝。
	m.fetching = true
	m.run(m.update(client.StreamState{Connected: true}))
	if *fetches != before+1 {
		t.Errorf("重连后拉取次数应 +1，实际 %d → %d", before, *fetches)
	}
	// 已连接：底栏是「实时」，不是「断开」。
	if view := m.view(); !strings.Contains(view, "● 实时") || strings.Contains(view, "断开") {
		t.Errorf("已连接时底栏不符:\n%s", view)
	}
	// 已连接时轮询只自我续期，不拉取（推送每 2 秒就来）。
	m.run(m.update(pollTickMsg(time.Now())))
	if *fetches != before+1 {
		t.Errorf("已连接时轮询不应拉取，实际拉取次数 %d → %d", before, *fetches)
	}

	// 断开：不退出，底栏说明在重连；轮询到点时发起拉取。
	if cmd := m.update(client.StreamState{RetryIn: 3 * time.Second}); cmd != nil {
		t.Fatal("连接状态变化本身不应带出命令")
	}
	m.run(m.update(pollTickMsg(time.Now())))
	if *fetches != before+2 {
		t.Errorf("断开后轮询应拉取一次，实际拉取次数 %d", *fetches)
	}

	// 视图声明「总是轮询」时，连着也轮询。
	m.spec.AlwaysPoll = true
	m.run(m.update(client.StreamState{Connected: true})) // 重连本身补拉一次
	if *fetches != before+3 {
		t.Errorf("重连后拉取次数应 +1，实际拉取次数 %d", *fetches)
	}
	if cmd := m.update(client.StreamState{Connected: true}); cmd != nil {
		t.Fatal("已连接状态下的重复连接通知不应再补拉")
	}
	m.run(m.update(pollTickMsg(time.Now())))
	if *fetches != before+4 {
		t.Errorf("总是轮询时每次到点都应拉取，实际拉取次数 %d", *fetches)
	}

	// 流报告不可恢复错误：记下原因并退出。
	cmd := m.update(client.StreamState{Fatal: true, Err: client.ErrUnauthenticated})
	if !isQuit(cmd) {
		t.Fatal("不可恢复的流错误应退出")
	}
	if !errors.Is(m.err, client.ErrUnauthenticated) {
		t.Errorf("退出原因应保留原错误，得到 %v", m.err)
	}
}

func TestWatchModelErrorBanner(t *testing.T) {
	m, _ := newFakeModel(t, 1)
	m.update(fetchMsg{snap: "a"})
	m.update(fetchMsg{err: errors.New("boom")})
	if view := m.view(); !strings.Contains(view, "刷新失败：boom") || !strings.Contains(view, "正在重试") {
		t.Errorf("拉取失败应显示错误条:\n%s", view)
	} else if !strings.Contains(view, "快照=a") {
		t.Errorf("拉取失败不应清空已有数据:\n%s", view)
	}
	// 推送恢复正常后，错误条消失。
	m.update(tick(1))
	if view := m.view(); strings.Contains(view, "刷新失败") {
		t.Errorf("推送恢复后错误条应消失:\n%s", view)
	}
	// 未认证是致命的：重试没有意义。
	m2, _ := newFakeModel(t, 1)
	cmd := m2.update(fetchMsg{err: client.ErrUnauthenticated})
	if !isQuit(cmd) || !errors.Is(m2.err, client.ErrUnauthenticated) {
		t.Error("未认证的拉取失败应直接退出并带上原因")
	}
}

func TestWatchViewFitsTerminal(t *testing.T) {
	// 视图给了 10 行，终端只有 6 行：正文 5 行（前 4 行 + 省略提示）+ 底栏。
	m, _ := newFakeModel(t, 10)
	m.height = 6
	m.update(fetchMsg{snap: "a"})
	view := m.view()
	lines := strings.Split(view, "\n")
	if len(lines) != 6 {
		t.Fatalf("视图应恰好占满 6 行，实际 %d 行:\n%s", len(lines), view)
	}
	for _, want := range []string{"第1行", "第4行", "还有 6 行未显示"} {
		if !strings.Contains(view, want) {
			t.Errorf("视图应包含 %q:\n%s", want, view)
		}
	}
	if strings.Contains(view, "第5行") {
		t.Errorf("放不下的行应被省略:\n%s", view)
	}
	for i, line := range lines {
		if w := ansi.StringWidth(line); w > 100 {
			t.Errorf("第 %d 行宽 %d，超过终端 100 列", i, w)
		}
	}
	if !strings.Contains(lines[5], "[q] 退出") {
		t.Errorf("底栏应留在最后一行:\n%s", view)
	}

	// 高度未知（0）时不截断。
	m.height = 0
	if view := m.view(); !strings.Contains(view, "第10行") {
		t.Errorf("高度未知时不应截断:\n%s", view)
	}
}

func TestWatchFooterAdaptsToWidth(t *testing.T) {
	m, _ := newFakeModel(t, 1)
	footer := func() string {
		view := m.view()
		return view[strings.LastIndex(view, "\n")+1:]
	}

	// 已连接时的底栏。
	m.update(client.StreamState{Connected: true})

	// 宽终端：状态、视图名、更新时刻齐全，按键提示贴右，整行恰好占满。
	m.width = 100
	if f := footer(); !strings.Contains(f, "● 实时 · 测试视图 · 更新于") || ansi.StringWidth(f) != 100 ||
		!strings.HasSuffix(f, "[r] 刷新  [q] 退出") {
		t.Errorf("宽终端底栏不符（宽 %d）: %q", ansi.StringWidth(f), f)
	}
	// 变窄时按「更新时刻 → [r] 刷新 提示 → 视图名」的顺序舍弃，整行始终恰好占满，「q 退出」留到最后。
	m.width = 38
	if f := footer(); strings.Contains(f, "更新于") || !strings.Contains(f, "测试视图") ||
		!strings.HasSuffix(f, "[r] 刷新  [q] 退出") || ansi.StringWidth(f) != 38 {
		t.Errorf("38 列底栏应保留视图名与完整按键: %q", f)
	}
	m.width = 34
	if f := footer(); !strings.Contains(f, "测试视图") || strings.Contains(f, "[r] 刷新") ||
		!strings.HasSuffix(f, "[q] 退出") || ansi.StringWidth(f) != 34 {
		t.Errorf("34 列底栏应保留视图名、把按键缩成「q 退出」: %q", f)
	}
	m.width = 24
	if f := footer(); strings.Contains(f, "测试视图") || !strings.HasSuffix(f, "[q] 退出") || ansi.StringWidth(f) != 24 {
		t.Errorf("24 列底栏应只留状态与「q 退出」: %q", f)
	}
	m.width = 12
	if f := footer(); ansi.StringWidth(f) > 12 {
		t.Errorf("窄到放不下时底栏也不应超宽（宽 %d）: %q", ansi.StringWidth(f), f)
	}
	// 断开状态：只给结论与重连倒计时，不把一长串 dial 错误塞进底栏。
	m.width = 100
	const dialErr = "dial tcp 127.0.0.1:8080: connectex: No connection could be made because the target machine actively refused it."
	m.update(client.StreamState{Err: errors.New(dialErr), RetryIn: 3 * time.Second})
	if f := footer(); !strings.Contains(f, "实时推送断开") || !strings.Contains(f, "3s 后重连") || strings.Contains(f, "dial tcp") {
		t.Errorf("断开状态的底栏不符: %q", f)
	}
	// 流彻底停了：说明改为轮询。
	m.update(streamEndedMsg{})
	if f := footer(); !strings.Contains(f, "轮询刷新中") {
		t.Errorf("推送不可用时底栏应说明改用轮询: %q", f)
	}
}

func TestWatchScrollingWithStickyHeader(t *testing.T) {
	// 模拟 39 个主播 + 4 行吸顶表头（共 43 行），窗口只有 12 行。
	m, _ := newFakeModel(t, 43)
	m.spec.HeaderLines = 4
	m.height = 12
	m.update(fetchMsg{snap: "s"})

	// 首屏应保留第 1~4 行表头，显示数据行（第 5~10 行），底栏提示滚屏。
	v0 := m.view()
	if lines := strings.Split(v0, "\n"); len(lines) != 12 {
		t.Fatalf("首屏应严格为 12 行，实际 %d 行", len(lines))
	}
	if !strings.Contains(v0, "第1行") || !strings.Contains(v0, "第4行") || !strings.Contains(v0, "[↑/↓] 滚屏") {
		t.Errorf("首屏应含固定表头与滚屏提示:\n%s", v0)
	}

	// 按 G 跳到底部：第 43 行必须可见，且第 1~4 行表头依然吸顶可见！
	m.update(key("G"))
	vEnd := m.view()
	if !strings.Contains(vEnd, "第1行") || !strings.Contains(vEnd, "第4行") || !strings.Contains(vEnd, "第43行") {
		t.Errorf("按 G 滚到底部后应保留吸顶表头并显示第 43 行:\n%s", vEnd)
	}
	if strings.Contains(vEnd, "第5行") {
		t.Errorf("滚到底部后首条数据第 5 行不应仍在视口内:\n%s", vEnd)
	}

	// 出现刷新失败报错条时，总行数依然严格不超过窗口高度 12 行（防止残留旧抬头）。
	m.update(fetchMsg{err: errors.New("conn refused")})
	vErr := m.view()
	if lines := strings.Split(vErr, "\n"); len(lines) != 12 {
		t.Fatalf("出现报错条时总行数仍应严格为 12 行，实际 %d 行:\n%s", len(lines), vErr)
	}
	if !strings.Contains(vErr, "刷新失败：conn refused") {
		t.Errorf("应显示刷新失败条:\n%s", vErr)
	}

	// 按 g 回到顶部。
	m.update(key("g"))
	if m.scroll != 0 {
		t.Errorf("按 g 后 scroll 应归零，实际 %d", m.scroll)
	}
}
