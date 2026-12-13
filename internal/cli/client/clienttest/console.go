// Package clienttest 在测试里启动一个「真实的 uploader 控制台」。
//
// 直接挂载仓库的 httpapi 路由与 recorder 引擎，不用 Mock：接口一旦变动，依赖它的
// 测试会立刻失败，而不是继续对着过期的假数据通过。
//
// app / recorder 的状态是进程级的，只能初始化一次，所以每个测试进程里只有一个实例
// （见 Boot），全部测试共用、串行执行。只应被 _test.go 导入。
package clienttest

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	httpapi "upload/api/http"
	"upload/internal/app"
	"upload/internal/config"
	"upload/internal/recorder"
)

// 测试账号。
const (
	User = "testUser"
	Pass = "test-pass"
	// NoOpURL 无法识别平台的地址：服务端解析不出房间号，会直接跳过，不产生任何任务。
	NoOpURL = "https://example.invalid/"
)

// Console 一个跑在 httptest 上的 uploader 控制台。
//
// 服务端的会话密钥表在内存里，没有对外暴露删除接口，所以「服务端重启」这样模拟：
// 把客户端当前持有的会话 ID 交给 Lose，请求经过时把 X-Session-Id 换成服务端不认识的值。
// 对 handler 来说与真的重启后查不到会话完全一样。
type Console struct {
	// URL 控制台地址（http://127.0.0.1:端口）。
	URL string

	srv *httpapi.Server
	// lost 模拟重启后丢失的会话 ID。
	lost sync.Map
	// HideNew 为 true 时让两个新增的只读接口返回 404，模拟旧版服务端。
	HideNew atomic.Bool
	// reqCount "方法 路径" → *atomic.Int32。
	reqCount sync.Map
	// EncWritesInPlain 服务端已转明文时仍收到密文信封的写请求次数。
	// 这种请求会被服务端当普通 JSON 解成全零值，PUT /api/v1/config 会因此清空配置，必须恒为 0。
	EncWritesInPlain atomic.Int32

	hubStops []chan struct{}
}

var (
	consoleOnce sync.Once
	console     *Console
)

// Boot 取本进程唯一的控制台，首次调用时启动。
func Boot(t testing.TB) *Console {
	consoleOnce.Do(func() { console = bootConsole(t) })
	return console
}

func bootConsole(t testing.TB) *Console {
	t.Helper()
	prevCfg := app.AppCfg()
	prevUser, prevPass := app.DashUser, app.DashPass
	t.Cleanup(func() {
		app.CfgStore.Replace(prevCfg)
		app.DashUser, app.DashPass = prevUser, prevPass
		recorder.SetHooks(recorder.Hooks{})
	})

	// 引擎初始化前先写好名单：带「#」的行是暂停态，不会启动任何平台探测协程，测试不碰网络。
	// （走 API 添加不行——服务端会用正则把行首的 # 丢掉。）
	// 名单里是两个 Twitch 任务：sakura_live（主播名 sakura）与 fallback（主播名 fallback）。
	seed := "#https://www.twitch.tv/sakura_live,主播:sakura\n" +
		"#https://www.twitch.tv/fallback,主播:fallback\n"
	if err := os.WriteFile("builtin_urls.txt", []byte(seed), 0o644); err != nil {
		t.Fatal(err)
	}

	c := &Console{}
	c.SetConfig(false)
	app.DashUser, app.DashPass = User, Pass

	mux := http.NewServeMux()
	c.srv = httpapi.New(httpapi.Options{IndexHTML: "ok"})
	c.srv.Register(mux)
	recorder.SetConfigStore(app.CfgStore)
	recorder.SetHooks(recorder.Hooks{
		Broadcast:             app.BroadcastWS,
		ParseEncryptedRequest: c.srv.ParseEncryptedRequest,
		SendJSONSuccess:       c.srv.SendJSONSuccess,
		SendJSONError:         c.srv.SendJSONError,
	})
	recorder.Init(mux)
	c.RunHub()

	// 下面三样正式环境由 Server.Start 启动，这里手动拉起等价物。
	go func() { // 日志收集
		for entry := range app.AppLogs.Chan() {
			app.AppLogs.Append(entry)
			app.BroadcastWS("newLog", entry)
		}
	}()
	go func() { // 周期广播（正式环境 2 秒一轮，这里加快）
		ticker := time.NewTicker(300 * time.Millisecond)
		defer ticker.Stop()
		for range ticker.C {
			app.BroadcastWS("systemStatus", c.srv.BuildStatusData())
			app.BroadcastWS("queueStatus", httpapi.BuildQueueData())
			app.BroadcastWS("builtinTasks", recorder.Tasks())
		}
	}()

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := r.Method + " " + r.URL.Path
		n, _ := c.reqCount.LoadOrStore(key, &atomic.Int32{})
		n.(*atomic.Int32).Add(1)

		if r.Body != nil && r.Method != http.MethodGet && r.Method != http.MethodHead {
			body, _ := io.ReadAll(r.Body)
			r.Body.Close()
			r.Body = io.NopCloser(bytes.NewReader(body))
			if !app.AppCfg().EnableEncryption && bytes.HasPrefix(bytes.TrimSpace(body), []byte(`{"encrypted"`)) {
				c.EncWritesInPlain.Add(1)
			}
		}
		if sid := r.Header.Get("X-Session-Id"); sid != "" {
			if _, lost := c.lost.Load(sid); lost {
				r.Header.Set("X-Session-Id", "sess-lost-after-restart")
			}
		}
		if c.HideNew.Load() && (r.URL.Path == "/api/v1/builtin_recorder/tasks" || r.URL.Path == "/api/v1/stats/trend") {
			http.NotFound(w, r)
			return
		}
		mux.ServeHTTP(w, r)
	})
	ts := httptest.NewServer(c.srv.Middleware(handler))
	t.Cleanup(ts.Close)
	c.URL = ts.URL
	return c
}

// SetConfig 写入一份干净的基线配置，并切换加密开关。
func (c *Console) SetConfig(encrypted bool) {
	wd, _ := os.Getwd()
	app.CfgStore.Update(func(cfg *config.Config) {
		*cfg = config.Config{}
		cfg.ScanInterval, cfg.Workers = 30, 3
		cfg.EnableLogs = true
		cfg.EnableEncryption = encrypted
		cfg.RemoteServer = "http://127.0.0.1:5244"
		cfg.RemotePass = "keep-me"
		cfg.Dirs = []string{}
		cfg.DataDir = "./data"
		cfg.LiveConfigPath = filepath.Join(wd, "URL_config.ini")
		cfg.RecorderConfigPath = filepath.Join(wd, "config.ini")
	})
}

// RunHub 重建 WS Hub 并运行。Hub 每 5 秒才刷新一次加密开关，切换开关后重建一个，省得测试干等。
func (c *Console) RunHub() {
	stop := make(chan struct{})
	c.hubStops = append(c.hubStops, stop)
	app.InitHubs()
	go app.WSHub.Run(stop)
}

// Requests 某接口被调用的次数，用来断言「重试确实发生了 / 没有多余请求」。
func (c *Console) Requests(method, path string) int {
	n, ok := c.reqCount.Load(method + " " + path)
	if !ok {
		return 0
	}
	return int(n.(*atomic.Int32).Load())
}

// Lose 模拟服务端重启：让某个加密会话 ID 失效。
func (c *Console) Lose(sessionID string) { c.lost.Store(sessionID, struct{}{}) }

// Server 底层的 httpapi 服务端。
func (c *Console) Server() *httpapi.Server { return c.srv }
