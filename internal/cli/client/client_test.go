package client

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"reflect"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"upload/internal/app"
	"upload/internal/cli/client/clienttest"
	"upload/internal/config"
	"upload/internal/logx"
	"upload/internal/recorder"
	"upload/internal/storage"
)

// testConsole 本包测试使用的控制台句柄，由 clienttest 启动。
type testConsole = clienttest.Console

// consoleFor 取全进程唯一的控制台。app / recorder 的状态是进程级的，只能初始化一次，
// 所以所有子测试共用同一个实例、串行执行。
func consoleFor(t *testing.T) *testConsole {
	return clienttest.Boot(t)
}

// newClient 新建一个已登录的客户端。
func newClient(t *testing.T, c *testConsole) *Client {
	t.Helper()
	cl := New(c.URL)
	token, expiry, err := cl.Login(context.Background(), clienttest.User, clienttest.Pass)
	if err != nil {
		t.Fatalf("登录失败: %v", err)
	}
	if token == "" || expiry <= time.Now().UnixMilli() {
		t.Fatalf("登录应返回令牌与未来过期时刻，得到 token=%q expiry=%d", token, expiry)
	}
	cl.SetToken(token)
	return cl
}

// loseSession 模拟服务端重启：让客户端当前持有的加密会话失效。
func loseSession(t *testing.T, c *testConsole, cl *Client) {
	t.Helper()
	_, _, sid, _, _, _ := cl.secSnapshot()
	if sid == "" {
		t.Fatal("加密模式下客户端应持有会话 ID")
	}
	c.Lose(sid)
}

func findTask(tasks []BuiltinTask, room string) *BuiltinTask {
	for i := range tasks {
		if tasks[i].RoomID == room {
			return &tasks[i]
		}
	}
	return nil
}

// nonEmptyValues 返回 map 里取值非空串的键（字典序）。
func nonEmptyValues(m map[string]any) []string {
	var out []string
	for k, v := range m {
		if s, ok := v.(string); ok && s != "" {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

func TestClientIntegration(t *testing.T) {
	// config.json / builtin_urls.txt 都相对工作目录落盘，整体切到临时目录，不在仓库里留残留。
	t.Chdir(t.TempDir())
	c := consoleFor(t)

	for _, enc := range []bool{false, true} {
		mode := map[bool]string{false: "明文", true: "加密"}[enc]
		t.Run(mode, func(t *testing.T) {
			c.SetConfig(enc)
			c.RunHub()
			t.Cleanup(func() { c.SetConfig(false) })

			t.Run("登录鉴权", func(t *testing.T) { testAuth(t, c) })
			t.Run("只读接口", func(t *testing.T) { testReadAPIs(t, c) })
			t.Run("直播任务增改", func(t *testing.T) { testBuiltinTasks(t, c) })
			t.Run("Cookie 与外置名单", func(t *testing.T) { testCookiesAndStreamers(t, c) })
			t.Run("日志与导出", func(t *testing.T) { testLogs(t, c, enc) })
			t.Run("WS 订阅与心跳", func(t *testing.T) { testWebSocket(t, c) })
		})
	}

	t.Run("切换加密开关", func(t *testing.T) { testEncryptionToggle(t, c) })
	t.Run("服务端重启后自动重协商", func(t *testing.T) { testSessionLost(t, c) })
	t.Run("旧版服务端回退WS", func(t *testing.T) { testRESTFallbackToWS(t, c) })
	t.Run("WS 断线重连与令牌失效", func(t *testing.T) { testWSReconnect(t, c) })

	if n := c.EncWritesInPlain.Load(); n != 0 {
		t.Errorf("全程出现 %d 次「服务端明文、客户端仍发密文」的写请求，会清空配置", n)
	}
}

func testAuth(t *testing.T, c *testConsole) {
	ctx := context.Background()

	anon := New(c.URL)
	if _, err := anon.Status(ctx); !IsUnauthenticated(err) {
		t.Errorf("未登录访问应返回 ErrUnauthenticated，实际 %v", err)
	}
	if _, _, err := anon.Login(ctx, clienttest.User, "wrong"); !errors.Is(err, ErrInvalidCredentials) {
		t.Errorf("错误口令应返回 ErrInvalidCredentials，实际 %v", err)
	}

	cl := newClient(t, c)
	if got := cl.Encrypted(); got != app.AppCfg().EnableEncryption {
		t.Errorf("握手后 Encrypted=%v，与服务端开关 %v 不一致", got, app.AppCfg().EnableEncryption)
	}
	if err := cl.Logout(ctx); err != nil {
		t.Fatalf("退出登录失败: %v", err)
	}
	if _, err := cl.Status(ctx); !IsUnauthenticated(err) {
		t.Errorf("令牌吊销后应返回 ErrUnauthenticated，实际 %v", err)
	}
}

func testReadAPIs(t *testing.T, c *testConsole) {
	ctx := context.Background()
	cl := newClient(t, c)

	st, err := cl.Status(ctx)
	if err != nil {
		t.Fatalf("Status 失败: %v", err)
	}
	if st.Workers != 3 || st.ScanningInterval != 30 || st.Rate != 0 {
		t.Errorf("Status 字段解析错误: %+v", st)
	}
	if _, err := cl.Queue(ctx); err != nil {
		t.Errorf("Queue 失败: %v", err)
	}
	if _, err := cl.Dirs(ctx); err != nil {
		t.Errorf("Dirs 失败: %v", err)
	}
	trend, err := cl.StatsTrend(ctx)
	if err != nil || len(trend.Trend) != 7 {
		t.Errorf("StatsTrend 应返回 7 天趋势，实际 %+v err=%v", trend, err)
	}
	cfg, err := cl.Config(ctx)
	if err != nil {
		t.Fatalf("Config 失败: %v", err)
	}
	if cfg["remotePass"] != "keep-me" {
		t.Errorf("Config 应原样返回配置，remotePass=%v", cfg["remotePass"])
	}

	if err := cl.Control(ctx, "start"); err != nil {
		t.Errorf("Control(start) 失败: %v", err)
	}
	if after, _ := cl.Status(ctx); !after.Running {
		t.Error("Control(start) 之后系统应为运行中")
	}
	if err := cl.Control(ctx, "rm -rf"); err == nil {
		t.Error("未知控制指令应被客户端拦截，不该发给服务端")
	}

	if s, err := cl.ExtStatus(ctx); err != nil || s != "未配置" {
		t.Errorf("ExtStatus 应为 未配置，实际 %q err=%v", s, err)
	}
	if err := cl.ExtControl(ctx, "explode"); err == nil || IsNetwork(err) {
		t.Errorf("非法容器指令应在客户端被拦截，实际 %v", err)
	}
	if hl, err := cl.HighlightLive(ctx); err != nil || hl.Workers != 1 {
		t.Errorf("HighlightLive 失败: %+v err=%v", hl, err)
	}
	if _, err := cl.PoseSummary(ctx); err != nil {
		t.Logf("PoseSummary（本机无训练产物时允许失败）: %v", err)
	}
}

func testBuiltinTasks(t *testing.T, c *testConsole) {
	ctx := context.Background()
	cl := newClient(t, c)

	tasks, err := cl.BuiltinTasks(ctx)
	if err != nil {
		t.Fatalf("BuiltinTasks 失败: %v", err)
	}
	task := findTask(tasks, "sakura_live")
	if task == nil {
		t.Fatalf("应在任务列表里找到预置的暂停任务，实际 %+v", tasks)
	}
	if task.Platform != "Twitch" || task.AnchorName != "sakura" || task.Status != "已暂停" || !task.IsPaused {
		t.Errorf("任务字段解析错误: %+v", *task)
	}

	// set_flags：只提交提供的字段，其余保持原值。
	if err := cl.BuiltinControl(ctx, BuiltinControl{
		Action: "set_flags", Platform: task.Platform, RoomID: task.RoomID,
		Quality: Str("uhd"), SegmentTime: Int(60), Highlight: Int(1),
	}); err != nil {
		t.Fatalf("set_flags 失败: %v", err)
	}
	tasks, _ = cl.BuiltinTasks(ctx)
	if task = findTask(tasks, "sakura_live"); task == nil {
		t.Fatal("set_flags 后任务不见了")
	}
	if task.QualityOverride != "uhd" || task.SegmentTime != 60 || task.Highlight != 1 {
		t.Errorf("set_flags 未生效: %+v", *task)
	}
	if !task.Record || !task.Screenshot || task.Danmaku != 0 {
		t.Errorf("未提交的字段应保持原值: %+v", *task)
	}

	// 已暂停的任务不能探测：服务端回 400 + 中文文案，应原样透出。
	err = cl.BuiltinControl(ctx, BuiltinControl{Action: "probe_now", Platform: task.Platform, RoomID: task.RoomID})
	var ae *APIError
	if !errors.As(err, &ae) || ae.Status != http.StatusBadRequest || !strings.Contains(ae.Message, "已暂停") {
		t.Errorf("已暂停任务探测应返回 400 + 服务端文案，实际 %v", err)
	}
	if err := cl.BuiltinControlAll(ctx, "pause_all"); err != nil {
		t.Errorf("pause_all 失败: %v", err)
	}
	// 刻意不测 resume_all：它会把暂停任务唤醒并启动平台探测协程，测试不碰真实网络。

	// 全局设置：读 → 改一项 → 写回，其余字段不应变化。
	before, err := cl.BuiltinConfig(ctx)
	if err != nil {
		t.Fatalf("BuiltinConfig 失败: %v", err)
	}
	// 设置面板不下发 Cookie：cookies 段必须 5 个平台齐全且都是空串。
	cookies, _ := before["cookies"].(map[string]any)
	if len(cookies) != 5 || len(nonEmptyValues(cookies)) != 0 {
		t.Errorf("内置设置的 GET 应带 5 个平台的空 cookies 段，实际 %v", before["cookies"])
	}
	before["segment_time"] = 77
	if err := cl.PutBuiltinConfig(ctx, before); err != nil {
		t.Fatalf("PutBuiltinConfig 失败: %v", err)
	}
	after, err := cl.BuiltinConfig(ctx)
	if err != nil {
		t.Fatalf("BuiltinConfig 失败: %v", err)
	}
	if after["segment_time"] != float64(77) {
		t.Errorf("segment_time 应写回 77，实际 %v", after["segment_time"])
	}
	for _, key := range []string{"quality", "watermark_text", "highlight_threshold", "flaw_detect_action"} {
		if after[key] != before[key] {
			t.Errorf("写回后 %s 被改动: %v → %v", key, before[key], after[key])
		}
	}

	if stats, err := cl.BuiltinStats(ctx); err != nil || stats.GeneratedAt == "" {
		t.Errorf("BuiltinStats 失败: %+v err=%v", stats, err)
	}

	// 添加接口的写路径：无法识别平台的地址会被服务端跳过，成功且无副作用。
	if err := cl.BuiltinAdd(ctx, "", []string{clienttest.NoOpURL}); err != nil {
		t.Errorf("BuiltinAdd 失败: %v", err)
	}
}

func testCookiesAndStreamers(t *testing.T, c *testConsole) {
	ctx := context.Background()
	cl := newClient(t, c)

	ck, err := cl.BuiltinCookies(ctx)
	if err != nil {
		t.Fatalf("BuiltinCookies 失败: %v", err)
	}
	// 只改抖音与快手：这两个平台更新后不会触发对外探活。
	ck.Douyin, ck.Kuaishou = "ttwid=1%7Cxyz; sessionid=abc", "kuaishou.server.web_st=ChT"
	if err := cl.PutBuiltinCookies(ctx, ck); err != nil {
		t.Fatalf("PutBuiltinCookies 失败: %v", err)
	}
	t.Cleanup(func() {
		_ = cl.PutBuiltinCookies(ctx, config.BuiltinCookies{})
		_ = cl.PutStreamers(ctx, nil)
	})
	got, err := cl.BuiltinCookies(ctx)
	if err != nil || got.Douyin != ck.Douyin || got.Kuaishou != ck.Kuaishou {
		t.Errorf("Cookie 写回后读回不一致: %+v err=%v", got, err)
	}
	health, err := cl.CookieHealth(ctx)
	if err != nil {
		t.Fatalf("CookieHealth 失败: %v", err)
	}
	if h, ok := health["Douyin"]; !ok || (h.State != "unknown" && h.State != "ok") {
		t.Errorf("已配置 Cookie 的平台应出现在健康结果里，实际 %+v", health)
	}

	list, err := cl.Streamers(ctx)
	if err != nil {
		t.Fatalf("Streamers 失败: %v", err)
	}
	list = append(list, Streamer{URL: "https://live.douyin.com/1", Name: "甲", Active: true})
	if err := cl.PutStreamers(ctx, list); err != nil {
		t.Fatalf("PutStreamers 失败: %v", err)
	}
	gotList, err := cl.Streamers(ctx)
	if err != nil || len(gotList) != 1 || gotList[0].Name != "甲" || !gotList[0].Active {
		t.Errorf("外置名单写回后读回不一致: %+v err=%v", gotList, err)
	}
}

func testLogs(t *testing.T, c *testConsole, enc bool) {
	ctx := context.Background()
	cl := newClient(t, c)

	keyword := "ucli-probe-" + map[bool]string{false: "plain", true: "enc"}[enc]
	app.AppLogs.Add("info", "集成测试 info 日志 "+keyword, "")
	app.AppLogs.Add("error", "集成测试 error 日志 "+keyword, "boom")

	// 日志先入队再由收集协程落库，等它可见。
	var p *Page[logx.Entry]
	var err error
	deadline := time.Now().Add(3 * time.Second)
	for {
		if p, err = cl.Logs(ctx, 1, 50, "", keyword); err == nil && p.Total == 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("应能查到 2 条测试日志，实际 %+v err=%v", p, err)
		}
		time.Sleep(50 * time.Millisecond)
	}
	// 只取 error 级。
	p, err = cl.Logs(ctx, 1, 50, "error", keyword)
	if err != nil || p.Total != 1 || p.Items[0].Error != "boom" {
		t.Errorf("按级别过滤错误: %+v err=%v", p, err)
	}
	if _, err := cl.Logs(ctx, 1, 50, "verbose", ""); err == nil {
		t.Error("非法日志级别应被客户端拦截")
	}
	tail, err := cl.LogTail(ctx, 50, "", keyword)
	if err != nil || len(tail) != 2 || tail[0].Level != "info" || tail[1].Level != "error" {
		t.Errorf("LogTail 应按时间正序返回 2 条，实际 %+v err=%v", tail, err)
	}

	export, err := cl.LogsExport(ctx, 0, "", keyword)
	if err != nil {
		t.Fatalf("LogsExport 失败: %v", err)
	}
	text := string(export)
	if !strings.Contains(text, "集成测试 info 日志") || !strings.Contains(text, "Error: boom") {
		t.Errorf("导出的日志内容不对:\n%s", text)
	}
	if strings.Contains(text, "encrypted") || strings.Contains(text, "\x1b") {
		t.Errorf("导出内容应是已解密的明文日志，实际:\n%.80s", text)
	}
}

func testWebSocket(t *testing.T, c *testConsole) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cl := newClient(t, c)

	prevPing := wsPingInterval
	wsPingInterval = 100 * time.Millisecond
	t.Cleanup(func() { wsPingInterval = prevPing })

	st := cl.NewStream()
	go st.Run(ctx)
	t.Cleanup(func() { st.Close(); <-st.Done() })
	waitState(t, st, func(s StreamState) bool { return s.Connected })

	app.BroadcastWS("systemAlert", map[string]any{"level": "warn", "title": "磁盘告急", "message": "剩余不足 1GB"})
	var gotTasks, gotAlert, gotPong bool
	deadline := time.After(5 * time.Second)
	for !gotTasks || !gotAlert || !gotPong {
		select {
		case ev, ok := <-st.Events():
			if !ok {
				t.Fatalf("WS 意外关闭: %v", st.lastErr())
			}
			switch ev.Type {
			case "builtinTasks":
				var tasks []BuiltinTask
				if err := json.Unmarshal(ev.Payload, &tasks); err != nil || findTask(tasks, "sakura_live") == nil {
					t.Errorf("builtinTasks 帧解析错误: %.120s err=%v", ev.Payload, err)
				}
				gotTasks = true
			case "systemAlert":
				var alert SystemAlert
				if err := json.Unmarshal(ev.Payload, &alert); err != nil || alert.Title != "磁盘告急" {
					t.Errorf("systemAlert 帧解析错误: %s err=%v", ev.Payload, err)
				}
				gotAlert = true
			case "pong":
				t.Error("pong 是心跳应答，不应作为业务事件投递")
			}
		case <-deadline:
			rtt, measured := st.Latency()
			t.Fatalf("5 秒内未收齐（tasks=%v alert=%v 心跳已测得=%v rtt=%v）: %v", gotTasks, gotAlert, measured, rtt, st.lastErr())
		}
		// 回环往返常常不足一个时钟刻度，测得 0 也算数；只要求确实收到过 pong。
		if _, measured := st.Latency(); measured {
			gotPong = true
		}
	}
	if rtt, _ := st.Latency(); rtt > 5*time.Second {
		t.Errorf("心跳测出的 RTT 不合理: %v", rtt)
	}
}

// lastErr 读取流最近一次的状态变化（诊断用）。
func (s *Stream) lastErr() error {
	select {
	case state := <-s.States():
		return state.Err
	default:
		return nil
	}
}

func waitState(t *testing.T, st *Stream, match func(StreamState) bool) StreamState {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		select {
		case s, ok := <-st.States():
			if !ok {
				t.Fatal("WS 状态通道已关闭")
			}
			if s.Fatal {
				t.Fatalf("WS 进入不可恢复状态: %v", s.Err)
			}
			if match(s) {
				return s
			}
		case <-deadline:
			t.Fatalf("5 秒内未等到目标连接状态（rtt=%v）", st.RTT())
		}
	}
}

func testEncryptionToggle(t *testing.T, c *testConsole) {
	ctx := context.Background()
	c.SetConfig(false)
	cl := newClient(t, c)
	if _, err := cl.Status(ctx); err != nil {
		t.Fatalf("明文模式 Status 失败: %v", err)
	}

	// 明文 → 加密：客户端不重启，下一次请求自动重新握手。
	c.SetConfig(true)
	c.RunHub()
	if _, err := cl.Status(ctx); err != nil {
		t.Fatalf("服务端开启加密后 Status 应自动重协商，实际 %v", err)
	}
	if !cl.Encrypted() {
		t.Error("重协商后客户端应处于加密状态")
	}
	// 写请求必须带密文：明文会被服务端 400 拒绝。
	if err := cl.BuiltinAdd(ctx, "", []string{clienttest.NoOpURL}); err != nil {
		t.Fatalf("服务端开启加密后的写请求失败: %v", err)
	}

	// 加密 → 明文。最危险的情形紧接着出现：这是一次 `ucli config set workers 5`，
	// 而客户端上次握手时是加密、此刻仍以为在加密。它的读请求拿到的是明文 JSON
	// （要能识别），它的写请求是 PUT /api/v1/config——写之前若不重新确认开关，
	// 发出去的 {"encrypted":...} 会被服务端当普通 JSON 解成全零配置，
	// dirs / remotePass 当场被清空。
	c.SetConfig(false)
	cfg, err := cl.Config(ctx)
	if err != nil {
		t.Fatalf("服务端关闭加密后 GET /api/v1/config 失败: %v", err)
	}
	if cfg["enableEncryption"] != false {
		t.Errorf("读请求应拿到服务端的最新开关，实际 %v", cfg["enableEncryption"])
	}
	cfg["workers"] = 5
	if err := cl.PutConfig(ctx, cfg); err != nil {
		t.Fatalf("服务端关闭加密后的 PUT /api/v1/config 失败: %v", err)
	}
	after, err := cl.Config(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if after["remotePass"] != "keep-me" || after["workers"] != float64(5) || after["remoteServer"] != "http://127.0.0.1:5244" {
		t.Errorf("切换加密后保存配置，结果被破坏: remotePass=%v workers=%v remoteServer=%v",
			after["remotePass"], after["workers"], after["remoteServer"])
	}
	if n := c.EncWritesInPlain.Load(); n != 0 {
		t.Errorf("出现 %d 次「服务端明文、客户端仍发密文」的写请求", n)
	}
	c.SetConfig(false)
	c.RunHub()
}

func testSessionLost(t *testing.T, c *testConsole) {
	ctx := context.Background()
	c.SetConfig(true)
	c.RunHub()
	cl := newClient(t, c)
	if _, err := cl.Status(ctx); err != nil {
		t.Fatal(err)
	}

	// 读请求：会话失效回 401 Session Invalid，应自动重协商并成功。
	loseSession(t, c, cl)
	if _, err := cl.Status(ctx); err != nil {
		t.Errorf("会话失效后读请求应自动重协商，实际 %v", err)
	}

	// 写请求：会话失效时服务端回的是 400，也要能识别并重试成功，且恰好重试一次。
	loseSession(t, c, cl)
	before := c.Requests("POST", "/api/v1/builtin_recorder/add")
	if err := cl.BuiltinAdd(ctx, "", []string{clienttest.NoOpURL}); err != nil {
		t.Errorf("会话失效后写请求应自动重协商并成功，实际 %v", err)
	}
	if got := c.Requests("POST", "/api/v1/builtin_recorder/add") - before; got != 2 {
		t.Errorf("写请求应恰好发送 2 次（首次 400 + 重试），实际 %d 次", got)
	}

	// 多个协程同时撞上同一个失效会话：只应重新换钥一次。
	// 先握住握手锁，让所有协程都在门口等齐，再一起放行，结果才是确定的。
	exchanges := c.Requests("POST", "/api/v1/sec/exchange")
	loseSession(t, c, cl)
	cl.hsMu.Lock()
	var wg sync.WaitGroup
	errs := make([]error, 4)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = cl.Status(ctx)
		}()
	}
	time.Sleep(200 * time.Millisecond) // 等所有协程都完成失败判定并阻塞在握手锁上
	cl.hsMu.Unlock()
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Errorf("并发请求 %d 失败: %v", i, err)
		}
	}
	if n := c.Requests("POST", "/api/v1/sec/exchange") - exchanges; n != 1 {
		t.Errorf("并发撞上同一失效会话时只应重新换钥 1 次，实际 %d 次", n)
	}
	c.SetConfig(false)
	c.RunHub()
}

func testRESTFallbackToWS(t *testing.T, c *testConsole) {
	ctx := context.Background()
	c.SetConfig(false)
	cl := newClient(t, c)

	// 新版服务端：直接走 REST，不碰 WS。
	before := c.Requests("GET", "/ws/live")
	tasks, err := cl.BuiltinTasks(ctx)
	if err != nil || findTask(tasks, "fallback") == nil {
		t.Fatalf("新版服务端应经 REST 拿到任务列表: %+v err=%v", tasks, err)
	}
	if c.Requests("GET", "/ws/live") != before {
		t.Error("REST 可用时不应连 WS")
	}

	// 旧版服务端：两个 GET 都是 404 → 回退 WS 首帧。
	c.HideNew.Store(true)
	t.Cleanup(func() { c.HideNew.Store(false) })
	ws := c.Requests("GET", "/ws/live")
	tasks, err = cl.BuiltinTasks(ctx)
	if err != nil || findTask(tasks, "fallback") == nil {
		t.Fatalf("404 回退 WS 后仍应拿到任务列表，实际 %+v err=%v", tasks, err)
	}
	if c.Requests("GET", "/ws/live")-ws != 1 {
		t.Errorf("REST 404 后应短连一次 WS，实际新增 %d 次连接", c.Requests("GET", "/ws/live")-ws)
	}
	var still []BuiltinTask
	if err := cl.Get(ctx, "/api/v1/builtin_recorder/tasks", nil, &still); !IsNotFound(err) {
		t.Errorf("旧版服务端应返回可识别的 404，实际 %v", err)
	}

	// 删除任务（写路径的真实接口），确认列表里消失。
	task := findTask(tasks, "fallback")
	if err := cl.BuiltinControl(ctx, BuiltinControl{Action: "delete", Platform: task.Platform, RoomID: task.RoomID}); err != nil {
		t.Fatalf("delete 失败: %v", err)
	}
	c.HideNew.Store(false)
	if tasks, _ = cl.BuiltinTasks(ctx); findTask(tasks, "fallback") != nil {
		t.Error("删除后任务不应再出现在列表里")
	}
}

func testWSReconnect(t *testing.T, c *testConsole) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c.SetConfig(false)
	cl := newClient(t, c)

	// 先连不上，再放行：应按退避序列自动重连。
	st := cl.NewStream()
	var blocked atomic.Bool
	blocked.Store(true)
	st.dialer = &websocket.Dialer{
		NetDialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			if blocked.Load() {
				return nil, errors.New("注入的拨号失败")
			}
			return (&net.Dialer{}).DialContext(ctx, network, addr)
		},
	}
	go st.Run(ctx)
	t.Cleanup(func() { st.Close(); <-st.Done() })

	down := waitState(t, st, func(s StreamState) bool { return !s.Connected && s.Err != nil })
	if down.RetryIn != time.Second {
		t.Errorf("首次失败应在 1 秒后重试，实际 %v", down.RetryIn)
	}
	if !IsNetwork(down.Err) {
		t.Errorf("拨号失败应归类为连接层错误，实际 %v", down.Err)
	}
	blocked.Store(false)
	waitState(t, st, func(s StreamState) bool { return s.Connected })

	// 令牌失效：不可恢复，流应自行停止并关闭通道。
	bad := New(c.URL)
	bad.SetToken("forged-token")
	st2 := bad.NewStream()
	go st2.Run(ctx)
	select {
	case s := <-st2.States():
		if !s.Fatal || !IsUnauthenticated(s.Err) {
			t.Errorf("令牌失效应报致命的 ErrUnauthenticated，实际 %+v", s)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("令牌失效后 5 秒内未报错")
	}
	select {
	case _, ok := <-st2.Events():
		if ok {
			t.Error("流停止后事件通道应已关闭")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("流停止后事件通道应关闭")
	}
}

// —— 镜像类型防漂移 ——

// jsonShape 列出结构体对外的全部 JSON 叶子字段路径，用来比对镜像类型与服务端真实类型。
func jsonShape(t reflect.Type) []string {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	var out []string
	var walk func(prefix string, ft reflect.Type)
	walk = func(prefix string, ft reflect.Type) {
		for ft.Kind() == reflect.Pointer || ft.Kind() == reflect.Slice || ft.Kind() == reflect.Map {
			ft = ft.Elem()
		}
		if ft.Kind() != reflect.Struct {
			out = append(out, prefix)
			return
		}
		for i := 0; i < ft.NumField(); i++ {
			f := ft.Field(i)
			if f.PkgPath != "" {
				continue // 未导出字段
			}
			name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
			if name == "-" {
				continue
			}
			walk(strings.TrimPrefix(prefix+"."+name, "."), f.Type)
		}
	}
	walk("", t)
	sort.Strings(out)
	return out
}

func TestMirrorTypesMatchServer(t *testing.T) {
	pairs := []struct {
		name   string
		mirror any
		real   any
	}{
		{"BuiltinTask", BuiltinTask{}, recorder.BuiltinTaskStatus{}},
		{"CookieHealth", CookieHealth{}, recorder.CookieHealth{}},
		{"AnchorStat", AnchorStat{}, recorder.AnchorStat{}},
		{"DailyStat", DailyStat{}, recorder.DailyStat{}},
		{"RecorderStats", RecorderStats{}, recorder.RecorderStats{}},
		{"HighlightQueueItem", HighlightQueueItem{}, app.HighlightQueueItem{}},
		{"HighlightCurrent", HighlightCurrent{}, app.HighlightCurrent{}},
		{"HighlightDoneItem", HighlightDoneItem{}, app.HighlightDoneItem{}},
		{"HighlightToday", HighlightToday{}, app.HighlightToday{}},
		{"HighlightSnapshot", HighlightSnapshot{}, app.HighlightQueueSnapshot{}},
		{"DirStatus", DirStatus{}, storage.DirStatus{}},
	}
	for _, p := range pairs {
		got, want := jsonShape(reflect.TypeOf(p.mirror)), jsonShape(reflect.TypeOf(p.real))
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s 与服务端类型不一致（服务端改了字段就要同步镜像，否则 ucli 会静默丢数据）:\n 镜像: %v\n 服务端: %v", p.name, got, want)
		}
	}
}
