package cmd

import (
	"context"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"

	"upload/internal/cli/client"
	"upload/internal/cli/theme"
)

// watchSpec 一个实时视图（-w / -f）的数据约定。视图本身不关心数据从哪来：
// 首屏用 REST 拉一份快照，之后由 WS 推送增量更新，WS 不通时退回轮询。
type watchSpec struct {
	// Title 视图名，显示在底栏。
	Title string
	// Fetch 拉取一份完整快照。首屏拉取失败会直接终止视图并报错。
	Fetch func(ctx context.Context) (any, error)
	// Apply 用一条 WS 推送更新快照，返回新快照与这条事件是否引起了变化；
	// 与本视图无关的事件返回 (snap, false)。
	Apply func(ev client.Event, snap any) (any, bool)
	// Render 把快照渲染成视图正文（不含底栏）。width / height 为 0 表示不限。
	// height 是正文可用的行数（已扣除底栏）。
	Render func(snap any, th theme.Theme, width, height int) string
	// HeaderLines 可选：正文前多少行为固定表头，超出终端高度时滚屏/翻页保持表头吸顶不动。
	HeaderLines int
	// Poll WS 断开时的轮询间隔；0 取默认值 3 秒。
	Poll time.Duration
	// AlwaysPoll 为 true 时即使 WS 已连接也按 Poll 轮询——用于数据没有对应 WS 推送的视图。
	AlwaysPoll bool
	// Delta 可选：--json 模式下返回 cur 相对 prev 新增的条目（逐条输出一行）；
	// nil 表示快照每变一次就整份输出一行。
	Delta func(prev, cur any) []any
}

// requireConsole 确认标准输出是能跑 Bubble Tea 的真实终端，否则给出能照着做的提示。
func requireConsole(feature, hint string) error {
	note := ""
	if hint != "" {
		note = "（" + hint + "）"
	}
	f, ok := consoleFile()
	switch {
	case !ok:
		return fmt.Errorf("%s需要可交互终端：标准输出已被重定向%s", feature, note)
	case !theme.IsConsole(f) && theme.IsPseudoTerminal(f):
		return fmt.Errorf("%s无法在 Git Bash / mintty 的伪终端下运行："+
			"请改用 Windows Terminal / PowerShell，或在命令前加 winpty（winpty ucli …）", feature)
	case !theme.IsConsole(f):
		return fmt.Errorf("%s需要可交互终端%s", feature, note)
	}
	return nil
}

// watchDefaultPoll WS 断开时的默认轮询间隔。
const watchDefaultPoll = 3 * time.Second

// runWatch 运行一个实时视图，直到用户退出、ctx 取消或出现不可恢复的错误。
func runWatch(ctx context.Context, c *client.Client, spec watchSpec) error {
	if spec.Poll <= 0 {
		spec.Poll = watchDefaultPoll
	}
	if env.Out.JSON() {
		return watchJSON(ctx, c, spec)
	}
	return watchTUI(ctx, c, spec)
}

// watchJSON --json 模式的实时视图：快照每变化一次输出一行 JSON（NDJSON），直到 ctx 取消。
// 没有界面可以展示错误，所以刷新失败即退出，由调用方把原因报出来。
func watchJSON(ctx context.Context, c *client.Client, spec watchSpec) error {
	snap, err := spec.Fetch(ctx)
	if err != nil {
		return err
	}
	emit := func(prev, cur any) error {
		if spec.Delta == nil {
			return env.Out.JSONLine(cur)
		}
		for _, item := range spec.Delta(prev, cur) {
			if err := env.Out.JSONLine(item); err != nil {
				return err
			}
		}
		return nil
	}
	if err := emit(nil, snap); err != nil {
		return err
	}

	stream := c.NewStream()
	go stream.Run(ctx)
	defer stream.Close()
	events, states := stream.Events(), stream.States()
	connected := false
	poll := time.NewTicker(spec.Poll)
	defer poll.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case ev, ok := <-events:
			if !ok {
				events = nil
				continue
			}
			next, changed := spec.Apply(ev, snap)
			if !changed {
				continue
			}
			prev := snap
			snap = next
			if err := emit(prev, snap); err != nil {
				return err
			}
		case st, ok := <-states:
			if !ok {
				states = nil
				continue
			}
			// 刚连上（或重连成功）补拉一次：首帧拉取与 WS 订阅之间有条缝，
			// 缝里产生的日志只在服务端的 REST 结果里，推送不会重放。
			if st.Connected && !connected {
				if next, err := spec.Fetch(ctx); err == nil {
					prev := snap
					snap = next
					if err := emit(prev, snap); err != nil {
						return err
					}
				}
			}
			connected = st.Connected
		case <-poll.C:
			if connected && !spec.AlwaysPoll {
				continue
			}
			next, err := spec.Fetch(ctx)
			if err != nil {
				return err
			}
			prev := snap
			snap = next
			if err := emit(prev, snap); err != nil {
				return err
			}
		}
	}
}

// watchTUI 行内实时视图：用 Bubble Tea 的行内渲染原地重绘，不进入备用屏幕。
func watchTUI(ctx context.Context, c *client.Client, spec watchSpec) error {
	if err := requireConsole("实时视图", "需要落盘请去掉 -w，或改用 --json"); err != nil {
		return err
	}
	out, _ := consoleFile()
	return runWatchProgram(ctx, newWatchModel(c, spec), watchIO{out: out})
}

// watchIO 实时视图运行时的外部依赖。零值字段取进程的标准输入输出与真实终端尺寸；
// 测试用内存缓冲、脚本化按键和固定尺寸跑同一条渲染管线。
type watchIO struct {
	out  io.Writer
	in   io.Reader
	size *tea.WindowSizeMsg
}

// newWatchModel 组装实时视图模型，并挂上一条尚未运行的 WS 流。
func newWatchModel(c *client.Client, spec watchSpec) *watchModel {
	return &watchModel{
		spec:   spec,
		th:     env.Out.Theme(),
		stream: c.NewStream(),
		width:  80,
		height: 24,
		now:    time.Now(),
	}
}

// runWatchProgram 把模型放进 Bubble Tea 运行，直到用户退出、ctx 取消或出现不可恢复的错误。
// 返回前保证 WS 流与转发 goroutine 全部退出。
func runWatchProgram(ctx context.Context, m *watchModel, ext watchIO) error {
	opts := []tea.ProgramOption{}
	if ext.out != nil {
		opts = append(opts, tea.WithOutput(ext.out))
	}
	if ext.in != nil {
		opts = append(opts, tea.WithInput(ext.in))
	}
	if ext.size != nil {
		opts = append(opts, tea.WithWindowSize(ext.size.Width, ext.size.Height))
	}
	if flags.noColor {
		opts = append(opts, tea.WithColorProfile(colorprofile.NoTTY))
	}
	p := tea.NewProgram(m, opts...)

	// WS 流与转发的 goroutine 独立于 Bubble Tea 的消息循环；视图退出后统一回收。
	streamCtx, stopStream := context.WithCancel(ctx)
	defer stopStream()
	var fw sync.WaitGroup
	fw.Add(2)
	go func() {
		defer fw.Done()
		m.stream.Run(streamCtx)
	}()
	go func() {
		defer fw.Done()
		events, states := m.stream.Events(), m.stream.States()
		for events != nil || states != nil {
			select {
			case ev, ok := <-events:
				if !ok {
					events = nil
					continue
				}
				p.Send(ev)
			case st, ok := <-states:
				if !ok {
					states = nil
					continue
				}
				p.Send(st)
			}
		}
		p.Send(streamEndedMsg{})
	}()
	// 外部取消（SIGTERM / 上层 ctx）：走正常退出流程，保证终端状态被还原。
	quitWatch := make(chan struct{})
	defer close(quitWatch)
	go func() {
		select {
		case <-ctx.Done():
			p.Quit()
		case <-quitWatch:
		}
	}()

	_, err := p.Run()
	stopStream()
	m.stream.Close()
	fw.Wait()
	if err != nil {
		return fmt.Errorf("实时视图异常退出: %w", err)
	}
	return m.err
}

// —— Bubble Tea Model ——

type watchModel struct {
	spec   watchSpec
	th     theme.Theme
	stream *client.Stream

	width, height int
	// scroll 行内滚屏偏移（针对除去 HeaderLines 之外的数据行），方便在多主播时上下翻看。
	scroll int
	// lastOverflow 最近一次渲染是否发生内容超出屏幕高度，用于底栏按需提示滚屏键。
	lastOverflow bool
	snap         any
	// rev 快照修订号：每应用一条推送 +1，用来识别「拉取期间已有更新的推送到达」的过期结果。
	rev     int
	now     time.Time
	err     error
	loadErr error
	state   client.StreamState
	// fetching 是否有一次拉取在途，用来合并重复触发的刷新。
	fetching bool
	// streamEnded WS 流已停止且不会再重连，此后只能靠轮询。
	streamEnded bool
}

type (
	fetchMsg struct {
		snap any
		err  error
		rev  int
	}
	clockTickMsg   time.Time
	pollTickMsg    time.Time
	streamEndedMsg struct{}
)

func (m *watchModel) Init() tea.Cmd {
	return tea.Batch(m.startFetch(), m.clockTick(), m.pollTick())
}

func (m *watchModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case tea.KeyPressMsg:
		switch msg.String() {
		case "q", "esc", "ctrl+c":
			return m, tea.Quit
		case "r":
			return m, m.startFetch()
		case "down", "j":
			m.scroll++
		case "up", "k":
			if m.scroll > 0 {
				m.scroll--
			}
		case "pgdown", "space", " ", "right", "f":
			m.scroll += m.scrollPageStep()
		case "pgup", "left", "b":
			m.scroll = max(m.scroll-m.scrollPageStep(), 0)
		case "home", "g":
			m.scroll = 0
		case "end", "G":
			// 设为一个足够大的值，渲染时自动钳位到真实最大偏移。
			m.scroll = 1 << 20
		}
	case tea.InterruptMsg:
		return m, tea.Quit
	case fetchMsg:
		m.fetching = false
		switch {
		case msg.err != nil:
			m.loadErr = msg.err
			if client.IsUnauthenticated(msg.err) {
				m.err = msg.err
				return m, tea.Quit
			}
		case msg.rev != m.rev:
			// 拉取期间已经有更新的推送到达，这份快照是过期的，丢弃。
		default:
			m.loadErr, m.snap = nil, msg.snap
			m.now = time.Now()
		}
	case clockTickMsg:
		m.now = time.Time(msg)
		return m, m.clockTick()
	case pollTickMsg:
		m.now = time.Time(msg)
		// WS 连着就有推送（没有对应推送的视图除外），不必再轮询。
		if m.fetching || (m.state.Connected && !m.streamEnded && !m.spec.AlwaysPoll) {
			return m, m.pollTick()
		}
		return m, tea.Batch(m.pollTick(), m.startFetch())
	case client.Event:
		if m.snap != nil && m.spec.Apply != nil {
			if next, changed := m.spec.Apply(msg, m.snap); changed {
				m.snap, m.now = next, time.Now()
				m.rev++
				// 推送在正常到达就说明数据是新鲜的，上一次拉取失败的提示不再成立。
				m.loadErr = nil
			}
		}
	case client.StreamState:
		// 刚连上（或重连成功）强制补拉一次：首帧拉取与 WS 订阅之间有条缝，
		// 缝里的日志只在服务端的 REST 结果里，推送不会重放。
		reconnected := msg.Connected && !m.state.Connected
		m.state = msg
		if msg.Fatal {
			// 令牌失效之类的问题 REST 同样会遇到，留在实时视图里只会一遍遍报同一个错。
			m.err = msg.Err
			return m, tea.Quit
		}
		if reconnected {
			m.fetching = false
			return m, m.startFetch()
		}
	case streamEndedMsg:
		m.streamEnded = true
	}
	return m, nil
}

func (m *watchModel) scrollPageStep() int {
	h := m.bodyHeight()
	step := h - m.spec.HeaderLines - 2
	return max(step, 5)
}

func (m *watchModel) View() tea.View {
	var body []string
	if m.snap != nil {
		body = strings.Split(m.spec.Render(m.snap, m.th, m.width, m.bodyHeight()), "\n")
	} else if m.loadErr == nil {
		// 首屏快照还没回来。
		body = []string{m.th.Paint(m.th.Muted(), m.th.Icons().Busy+" 正在加载…")}
	}
	var prefix []string
	if m.loadErr != nil {
		notice := m.th.PaintBold(m.th.Danger(), m.th.Icons().Error+" 刷新失败："+m.loadErr.Error())
		prefix = append(prefix, notice+m.th.Paint(m.th.Muted(), "（正在重试）"))
	}

	// 严格以总可用正文行数（m.height - 1）为上限：即使出现报错条也绝不超出窗口高度，
	// 防止行内渲染把旧表头顶进终端历史区。放不下时保留吸顶表头，支持 ↑/↓、PgUp/PgDn 翻看全部行。
	overflow := false
	if totalH := m.totalBodyHeight(); totalH > 0 {
		avail := max(totalH-len(prefix), 1)
		if len(body) > avail {
			overflow = true
			hdrN := min(max(m.spec.HeaderLines, 0), max(avail-2, 0))
			header := body[:hdrN]
			data := body[hdrN:]
			// 给底部翻页提示预留 1 行
			winH := max(avail-hdrN-1, 1)
			maxScroll := max(len(data)-winH, 0)
			if m.scroll > maxScroll {
				m.scroll = maxScroll
			}
			if m.scroll < 0 {
				m.scroll = 0
			}
			end := min(m.scroll+winH, len(data))
			below := len(data) - end
			var hint string
			if m.scroll == 0 {
				hint = fmt.Sprintf("… 还有 %d 行未显示（第 1-%d/%d 行 · ↑/↓ 滚动 · PgUp/PgDn 翻页 · g/G 首尾）",
					below, end, len(data))
			} else {
				hint = fmt.Sprintf("… 第 %d-%d / 共 %d 行（上方 %d · 下方 %d · ↑/↓ 滚动 · PgUp/PgDn 翻页 · g/G 首尾）",
					m.scroll+1, end, len(data), m.scroll, below)
			}
			sliced := make([]string, 0, avail)
			sliced = append(sliced, header...)
			sliced = append(sliced, data[m.scroll:end]...)
			sliced = append(sliced, m.th.Paint(m.th.Muted(), hint))
			body = sliced
		} else {
			m.scroll = 0
		}
	}
	m.lastOverflow = overflow
	all := append(prefix, body...)
	for i, line := range all {
		all[i] = m.th.Fit(line, m.width)
	}
	return tea.NewView(strings.Join(all, "\n") + "\n" + m.footer(overflow))
}

// totalBodyHeight 除底栏外整屏正文（含报错条）允许的最大行数；0 表示不限。
func (m *watchModel) totalBodyHeight() int {
	if m.height <= 1 {
		return 0
	}
	return max(m.height-1, 1)
}

// bodyHeight 正文可用的行数（已扣底栏与报错条）；0 表示不限。
func (m *watchModel) bodyHeight() int {
	h := m.totalBodyHeight()
	if h == 0 {
		return 0
	}
	if m.loadErr != nil {
		h--
	}
	return max(h, 1)
}

// footer 底栏：连接状态、视图名、更新时刻，右端是按键提示。
// 终端变窄时按「更新时刻 → [r] 刷新 提示 → 视图名」的顺序舍弃，尽量让「q 退出」留在屏幕上。
func (m *watchModel) footer(overflow bool) string {
	th := m.th
	ic := th.Icons()
	muted := func(s string) string { return th.Paint(th.Muted(), s) }

	state := th.PaintBold(th.Success(), ic.Rec+" 实时")
	switch {
	case m.state.Connected:
		if rtt, ok := m.stream.Latency(); ok {
			state += muted(" · WS " + rtt.Round(time.Millisecond).String())
		}
	case m.streamEnded:
		state = th.PaintBold(th.Warning(), ic.Busy+" 实时推送不可用 · 轮询刷新中")
	default:
		// 断开原因可能很长（一整串 dial 错误），底栏只留结论，原因由 REST 的错误条负责展示。
		state = th.PaintBold(th.Warning(), ic.Busy+" 实时推送断开")
		if m.state.RetryIn > 0 {
			state += muted(" · " + m.state.RetryIn.Round(time.Second).String() + " 后重连")
		}
	}
	right := muted("[r] 刷新  [q] 退出")
	if overflow {
		right = muted("[↑/↓] 滚屏  [r] 刷新  [q] 退出")
	}
	stamp := muted(" · 更新于 " + m.now.Format("15:04:05"))
	left := state
	if title := strings.TrimSpace(m.spec.Title); title != "" {
		left += muted(" · " + title)
	}
	if m.width <= 0 {
		return left + stamp + "  " + right
	}
	// 按取舍顺序逐个试：先丢更新时刻，再把按键提示缩成只剩「q 退出」，然后才丢视图名。
	// 「q 退出」留到最后——找不到怎么退出是最让人着急的。
	short := muted("[q] 退出")
	for _, c := range [][2]string{{left + stamp, right}, {left, right}, {left, short}, {state, right}, {state, short}} {
		if gap := m.width - theme.Width(c[0]) - theme.Width(c[1]); gap >= 2 {
			return c[0] + strings.Repeat(" ", gap) + c[1]
		}
	}
	return m.th.Fit(state, m.width)
}

// startFetch 触发一次快照拉取；已有拉取在途时不重复发起。
func (m *watchModel) startFetch() tea.Cmd {
	if m.fetching {
		return nil
	}
	m.fetching = true
	rev := m.rev
	timeout := max(flags.timeout, 10*time.Second)
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		snap, err := m.spec.Fetch(ctx)
		return fetchMsg{snap: snap, err: err, rev: rev}
	}
}

func (m *watchModel) clockTick() tea.Cmd {
	return tea.Tick(time.Second, func(t time.Time) tea.Msg { return clockTickMsg(t) })
}

func (m *watchModel) pollTick() tea.Cmd {
	return tea.Tick(m.spec.Poll, func(t time.Time) tea.Msg { return pollTickMsg(t) })
}
