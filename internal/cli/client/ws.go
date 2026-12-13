package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"

	"upload/internal/ws"
)

// wsPingInterval 心跳间隔。是变量而非常量，仅为让测试把它调短。
var wsPingInterval = 20 * time.Second

const (
	// wsReadTimeout 这么久没收到任何消息就判定连接已死。服务端每 2 秒广播一次，60 秒静默必是断了。
	wsReadTimeout = 60 * time.Second
	// wsWriteTimeout 单帧写入超时。
	wsWriteTimeout = 10 * time.Second
	// wsDialTimeout 建连超时。
	wsDialTimeout = 10 * time.Second
	// wsReadLimit 单帧上限，与服务端一致。
	wsReadLimit = 1 << 20
	// wsEventBuf 事件缓冲；消费者停住时最多积压这么多条，之后背压到读协程。
	wsEventBuf = 256
)

// wsBackoff 断线重连的退避序列：1s → 2s → 4s → 8s → 15s → 30s，之后恒为 30s。
var wsBackoff = []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 15 * time.Second, 30 * time.Second}

// Event 一条 WS 推送。Type 见 docs/cli-implementation-guide.md §难点 2 的 14 类事件表。
type Event struct {
	Type    string
	Payload json.RawMessage
}

// StreamState 连接状态变化，供界面显示「WS 已连接 / 重连中」。
type StreamState struct {
	Connected bool
	// Err 断开原因；Connected 为 true 时为空。
	Err error
	// Fatal 为 true 表示不可恢复（令牌失效），流已经停止。
	Fatal bool
	// RetryIn 距下次重连的等待时长；已断开且非 Fatal 时有效。
	RetryIn time.Duration
}

// String 状态的一句话描述。
func (s StreamState) String() string {
	switch {
	case s.Connected:
		return "已连接"
	case s.Fatal:
		return fmt.Sprintf("连接失败: %v", s.Err)
	case s.Err != nil:
		return fmt.Sprintf("连接断开（%v），%v 后重连", s.Err, s.RetryIn)
	}
	return "未连接"
}

// Stream /ws/live 订阅流：自动握手、心跳保活、指数退避重连。
//
// 生命周期：Run 阻塞运行直到 ctx 取消、Close 被调用或遇到不可恢复错误；
// 退出时关闭 Events 与 States 通道，并回收它启动的全部 goroutine。
type Stream struct {
	c      *Client
	dialer *websocket.Dialer

	events chan Event
	states chan StreamState
	// rttNs 最近一次心跳往返时延；hasRTT 区分「还没测过」与「测出来是 0」。
	rttNs   atomic.Int64
	hasRTT  atomic.Bool
	sentAgo atomic.Int64 // 最近一次 ping 发出时刻，相对 monoBase 的纳秒数

	cancel context.CancelFunc
	done   chan struct{}
}

// monoBase 心跳计时的单调时钟基准。不能用 Unix 毫秒：回环往返常常不到 1 毫秒，
// 取整后恒为 0；也不能用墙上时钟，系统校时会让差值跳变。
var monoBase = time.Now()

// NewStream 为客户端创建一条订阅流；需调用 Run 开始运行。
func (c *Client) NewStream() *Stream {
	return &Stream{
		c:      c,
		dialer: &websocket.Dialer{HandshakeTimeout: wsDialTimeout},
		events: make(chan Event, wsEventBuf),
		states: make(chan StreamState, 8),
		done:   make(chan struct{}),
	}
}

// Events 推送事件；流停止后通道关闭。
func (s *Stream) Events() <-chan Event { return s.events }

// States 连接状态变化；流停止后通道关闭。
func (s *Stream) States() <-chan StreamState { return s.states }

// RTT 最近一次心跳往返时延；还没收到过 pong 时为 0。
// 只想判断「测到了没有」请用 Latency：回环链路往返常常不足一个时钟刻度，测出来就是 0。
func (s *Stream) RTT() time.Duration { return time.Duration(s.rttNs.Load()) }

// Latency 返回最近一次心跳往返时延，以及是否已经测到过。
func (s *Stream) Latency() (time.Duration, bool) {
	return time.Duration(s.rttNs.Load()), s.hasRTT.Load()
}

// Done 流停止时关闭。
func (s *Stream) Done() <-chan struct{} { return s.done }

// Run 运行订阅流（阻塞）。返回前保证所有 goroutine 已退出、连接已关闭。
//
// 连上过一次就清零退避计数：长时间稳定运行后的偶发断线应该尽快重连，
// 而不是沿用之前连续失败攒出来的 30 秒等待。
func (s *Stream) Run(ctx context.Context) {
	ctx, cancel := context.WithCancel(ctx)
	s.cancel = cancel
	defer func() {
		cancel()
		close(s.done)
		close(s.states)
		close(s.events)
	}()

	failures := 0
	for {
		if ctx.Err() != nil {
			return
		}
		connected, err := s.connectOnce(ctx)
		if ctx.Err() != nil {
			return
		}
		if IsUnauthenticated(err) {
			// 令牌失效，重连多少次都一样：报致命错误并停止，由上层提示重新登录。
			s.emit(StreamState{Err: err, Fatal: true})
			return
		}
		if connected {
			failures = 0
		}
		wait := wsBackoff[min(failures, len(wsBackoff)-1)]
		failures++
		s.emit(StreamState{Err: err, RetryIn: wait})
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

// Close 停止订阅流；Run 会在连接关闭、goroutine 回收完毕后返回。
func (s *Stream) Close() {
	if s.cancel != nil {
		s.cancel()
	}
}

// emit 非阻塞投递状态；没人消费时丢弃即可。
func (s *Stream) emit(st StreamState) {
	select {
	case s.states <- st:
	default:
	}
}

// connectOnce 握手 → 建连 → 收发，直到连接断开或 ctx 取消。
// connected 表示是否成功连上过（用于区分「连不上」与「连上后又断了」）。
func (s *Stream) connectOnce(ctx context.Context) (connected bool, err error) {
	// 重连前先握手：服务端重启后旧 session_id 会拒连，这里换成新会话。
	if err := s.c.Handshake(ctx); err != nil {
		return false, err
	}
	conn, err := s.dial(ctx)
	if err != nil {
		return false, err
	}
	defer conn.Close()
	s.emit(StreamState{Connected: true})
	return true, s.serve(ctx, conn)
}

// wsURL 由 HTTP 基址推出 WS 地址。
func (c *Client) wsURL() (*url.URL, error) {
	u, err := url.Parse(c.BaseURL)
	if err != nil || u.Host == "" {
		return nil, fmt.Errorf("服务端地址 %q 无效", c.BaseURL)
	}
	if u.Scheme == "https" {
		u.Scheme = "wss"
	} else {
		u.Scheme = "ws"
	}
	u.Path = strings.TrimRight(u.Path, "/") + "/ws/live"
	u.RawQuery, u.Fragment = "", ""
	return u, nil
}

// dial 建立连接。令牌与会话 ID 走请求头而非 URL：服务端本来就支持，
// 又能避免令牌落进反向代理的访问日志。
func (s *Stream) dial(ctx context.Context) (*websocket.Conn, error) {
	u, err := s.c.wsURL()
	if err != nil {
		return nil, err
	}
	header := http.Header{}
	if s.c.Token != "" {
		header.Set("Authorization", "Bearer "+s.c.Token)
	}
	if _, _, sid, _, _, _ := s.c.secSnapshot(); sid != "" {
		header.Set("X-Session-Id", sid)
	}
	if s.c.UserAgent != "" {
		header.Set("User-Agent", s.c.UserAgent)
	}
	dialCtx, cancel := context.WithTimeout(ctx, wsDialTimeout)
	defer cancel()
	conn, resp, err := s.dialer.DialContext(dialCtx, u.String(), header)
	if err != nil {
		return nil, dialError(u.String(), resp, err)
	}
	conn.SetReadLimit(wsReadLimit)
	return conn, nil
}

// dialError 把握手失败归类为「需要重新登录」或普通的连接失败。
func dialError(u string, resp *http.Response, err error) error {
	if resp == nil {
		return &NetworkError{Op: "WS 建连", URL: u, Err: err}
	}
	// 刚握手完就 401：多半是令牌失效。会话 ID 失效的情况这里其实遇不到（握手在前），
	// 但服务端恰好在握手与建连之间重启时会出现，读一下响应体把两种情况分开。
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
	resp.Body.Close()
	text := string(body)
	if resp.StatusCode == http.StatusUnauthorized && !strings.Contains(text, "Session") {
		return fmt.Errorf("%w: %s", ErrUnauthenticated, strings.TrimSpace(text))
	}
	if resp.StatusCode == http.StatusUnauthorized {
		// 会话失效：按普通断线处理，下一轮重连会重新握手。
		return fmt.Errorf("WS 会话失效（HTTP 401），需重新握手")
	}
	hint := strings.TrimSpace(text)
	if len(hint) > 120 {
		hint = hint[:120] + "…"
	}
	return &NetworkError{Op: "WS 握手", URL: u, Err: fmt.Errorf("HTTP %d %s", resp.StatusCode, hint)}
}

// serve 读循环 + 心跳。返回前保证 ping 协程与关连接协程都已退出。
func (s *Stream) serve(ctx context.Context, conn *websocket.Conn) error {
	// ctx 取消时主动关连接，让阻塞中的 ReadMessage / WriteMessage 立即返回。
	closed := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			_ = conn.Close()
		case <-closed:
		}
	}()
	defer close(closed)

	pingCtx, stopPing := context.WithCancel(ctx)
	pingDone := make(chan struct{})
	go func() {
		defer close(pingDone)
		s.pingLoop(pingCtx, conn)
	}()

	readErr := s.readLoop(ctx, conn)
	// 先停心跳再关连接：并发关连接与写帧是安全的，但停掉心跳可以避免它报出无意义的写错误。
	stopPing()
	_ = conn.Close()
	<-pingDone
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return readErr
}

// pingLoop 每 wsPingInterval 发一个 ping，payload 为发出时刻的 Unix 毫秒。
func (s *Stream) pingLoop(ctx context.Context, conn *websocket.Conn) {
	ticker := time.NewTicker(wsPingInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			data, err := s.c.encodeWS(ws.Message{Type: "ping", Payload: time.Now().UnixMilli()})
			if err != nil {
				return
			}
			s.sentAgo.Store(int64(time.Since(monoBase)))
			_ = conn.SetWriteDeadline(time.Now().Add(wsWriteTimeout))
			if err := conn.WriteMessage(websocket.TextMessage, data); err != nil {
				return
			}
		}
	}
}

// readLoop 持续读帧并投递事件。
func (s *Stream) readLoop(ctx context.Context, conn *websocket.Conn) error {
	for {
		_ = conn.SetReadDeadline(time.Now().Add(wsReadTimeout))
		_, data, err := conn.ReadMessage()
		if err != nil {
			return normalizeReadErr(err)
		}
		msg, err := s.c.decodeWS(data)
		if err != nil {
			// 解不开帧：服务端中途切换了加密开关。断开后重连会重新握手。
			return fmt.Errorf("%w: %v", errStaleSecurity, err)
		}
		if msg.Type == "pong" {
			s.recordRTT()
			continue
		}
		select {
		case s.events <- Event{Type: msg.Type, Payload: msg.Payload}:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// recordRTT 用「现在」减去最近一次 ping 的发出时刻，得到往返时延。
// 心跳间隔 20 秒、往返只有毫秒级，同一时刻最多只有一个未返回的 ping，无需按序号配对。
func (s *Stream) recordRTT() {
	sent := s.sentAgo.Load()
	if sent == 0 {
		return
	}
	if rtt := time.Since(monoBase) - time.Duration(sent); rtt >= 0 {
		s.rttNs.Store(rtt.Nanoseconds())
		s.hasRTT.Store(true)
	}
}

// normalizeReadErr 把 gorilla 的关闭错误压成简短文案。
func normalizeReadErr(err error) error {
	var ce *websocket.CloseError
	if errors.As(err, &ce) {
		return fmt.Errorf("服务端关闭了连接（code=%d %s）", ce.Code, ce.Text)
	}
	return fmt.Errorf("读取推送失败: %w", err)
}

// AwaitEvent 连上 WS 并等待第一条指定类型的推送，拿到即关闭连接。
// 用于 REST 不存在（旧版服务端返回 404）时回退取 WS 首帧。
func (c *Client) AwaitEvent(ctx context.Context, timeout time.Duration, types ...string) (Event, error) {
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	st := c.NewStream()
	go st.Run(ctx)
	defer st.Close()

	want := make(map[string]bool, len(types))
	for _, t := range types {
		want[t] = true
	}
	// lastErr 记住最近一次连接失败的原因：超时退出时把它带出去，比「等待超时」有用得多。
	var lastErr error
	for {
		select {
		case <-ctx.Done():
			if lastErr != nil {
				return Event{}, fmt.Errorf("等待 WS 推送 %s 失败: %w", strings.Join(types, "/"), lastErr)
			}
			return Event{}, fmt.Errorf("等待 WS 推送 %s 超时", strings.Join(types, "/"))
		case state, ok := <-st.States():
			if !ok {
				return Event{}, fmt.Errorf("WS 连接已关闭，未收到推送 %s", strings.Join(types, "/"))
			}
			if state.Err != nil {
				lastErr = state.Err
			}
		case ev, ok := <-st.Events():
			if !ok {
				return Event{}, fmt.Errorf("WS 连接已关闭，未收到推送 %s", strings.Join(types, "/"))
			}
			if want[ev.Type] {
				return ev, nil
			}
		}
	}
}
