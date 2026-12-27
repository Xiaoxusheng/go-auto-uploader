package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"upload/internal/app"
	"upload/internal/cli/client"
	"upload/internal/cli/client/clienttest"
	"upload/internal/cli/profile"
	"upload/internal/config"
)

// cliResult 一次 ucli 执行的结果。
type cliResult struct {
	code   int
	stdout string
	stderr string
}

// runCLI 像真实进程那样执行一次 ucli：两路输出进内存缓冲，返回退出码。
// 输出被重定向时必须自动去色，所以这里顺带断言 stdout 里没有 ANSI 转义。
func runCLI(t *testing.T, args ...string) cliResult {
	t.Helper()
	return runCLIUntil(t, context.Background(), args...)
}

// runCLIUntil 同 runCLI，但会等到 ctx 取消才返回（用于实时模式）。
func runCLIUntil(t *testing.T, ctx context.Context, args ...string) cliResult {
	t.Helper()
	var out, errOut bytes.Buffer
	prevOut, prevErr := stdout, stderr
	stdout, stderr = &out, &errOut
	t.Cleanup(func() { stdout, stderr = prevOut, prevErr })

	code := Execute(ctx, args)
	r := cliResult{code: code, stdout: out.String(), stderr: errOut.String()}
	if strings.ContainsRune(r.stdout, '\x1b') {
		t.Errorf("ucli %s：输出被重定向时仍带有 ANSI 转义：\n%s", strings.Join(args, " "), r.stdout)
	}
	// 补全脚本是 Cobra 生成的原样文本，不在这条规则的管辖范围内。
	if len(args) == 0 || args[0] != "completion" {
		for name, s := range map[string]string{"stdout": r.stdout, "stderr": r.stderr} {
			if strings.Contains(s, " \n") || strings.HasSuffix(s, " ") {
				t.Errorf("ucli %s：%s 里有行尾空格:\n%s", strings.Join(args, " "), name, s)
			}
		}
	}
	return r
}

// expect 一次执行的期望：退出码，以及两路输出里应当 / 不应当出现的片段。
type expect struct {
	code      int
	stdout    []string
	notStdout []string
	stderr    []string
}

// check 执行 args 并逐项断言，返回执行结果供进一步检查。
func (e expect) check(t *testing.T, args ...string) cliResult {
	t.Helper()
	r := runCLI(t, args...)
	name := "ucli " + strings.Join(args, " ")
	if r.code != e.code {
		t.Errorf("%s：退出码 = %d, want %d\n--- stdout ---\n%s\n--- stderr ---\n%s", name, r.code, e.code, r.stdout, r.stderr)
	}
	for _, s := range e.stdout {
		if !strings.Contains(r.stdout, s) {
			t.Errorf("%s：stdout 应包含 %q\n--- stdout ---\n%s", name, s, r.stdout)
		}
	}
	for _, s := range e.notStdout {
		if strings.Contains(r.stdout, s) {
			t.Errorf("%s：stdout 不应包含 %q\n--- stdout ---\n%s", name, s, r.stdout)
		}
	}
	for _, s := range e.stderr {
		if !strings.Contains(r.stderr, s) {
			t.Errorf("%s：stderr 应包含 %q\n--- stderr ---\n%s", name, s, r.stderr)
		}
	}
	return r
}

// feedStdin 把 s 当作这段时间的标准输入（等价于 echo s | ucli …）。
func feedStdin(t *testing.T, s string) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.WriteString(s); err != nil {
		t.Fatal(err)
	}
	w.Close()
	prev := os.Stdin
	os.Stdin = r
	t.Cleanup(func() {
		os.Stdin = prev
		r.Close()
	})
}

// decodeJSON stdout 是单个 JSON 对象。
func decodeJSON(t *testing.T, r cliResult) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(r.stdout), &m); err != nil {
		t.Fatalf("stdout 不是合法的 JSON 对象: %v\n%s", err, r.stdout)
	}
	return m
}

// decodeJSONLines stdout 是逐行 JSON（NDJSON），返回全部非空行，并校验每行都是合法 JSON。
func decodeJSONLines(t *testing.T, r cliResult) []string {
	t.Helper()
	var lines []string
	for _, line := range strings.Split(strings.TrimSpace(r.stdout), "\n") {
		if line = strings.TrimSpace(line); line == "" {
			continue
		}
		if !json.Valid([]byte(line)) {
			t.Fatalf("实时输出里有一行不是合法 JSON: %q", line)
		}
		lines = append(lines, line)
	}
	return lines
}

// waitLogs 等含 keyword 的日志达到 n 条。日志收集是异步的，写入后要等它落进环形缓冲。
func waitLogs(t *testing.T, url, keyword string, n int) {
	t.Helper()
	c := client.New(url)
	if _, p, err := mustStore(t).Current(); err == nil {
		c.SetToken(p.Token)
	}
	for range 100 {
		if p, err := c.Logs(context.Background(), 1, 500, "", keyword); err == nil && p.Total >= n {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("等待 %d 条含 %q 的日志超时", n, keyword)
}

// mustStore 当前凭据仓库。
func mustStore(t *testing.T) *profile.Store {
	t.Helper()
	store, err := profile.Open()
	if err != nil {
		t.Fatal(err)
	}
	return store
}

// TestCommands 用仓库真实的 httpapi 服务端把子命令端到端跑一遍。
//
// 服务端状态是进程级的，所有子测试共用同一个控制台、按声明顺序执行；
// 会改变任务列表的操作放在最后。
func TestCommands(t *testing.T) {
	// config.json / builtin_urls.txt 相对工作目录落盘，整体切到临时目录，不在仓库里留残留。
	t.Chdir(t.TempDir())
	t.Setenv(profile.EnvDir, t.TempDir())
	console := clienttest.Boot(t)
	URL := console.URL

	t.Run("未配置时的引导", func(t *testing.T) {
		expect{code: ExitFailure, stderr: []string{"ucli login"}}.check(t, "status")
		expect{code: ExitOK, stdout: []string{"尚未配置"}}.check(t, "whoami")
		expect{code: ExitOK, stdout: []string{"还没有任何 Profile"}}.check(t, "profile", "list")
		expect{code: ExitOK, stdout: []string{"ucli " + Version}}.check(t, "version")
	})

	t.Run("登录", func(t *testing.T) {
		feedStdin(t, clienttest.Pass+"\n")
		r := expect{code: ExitOK, stdout: []string{"已登录", URL, "当前 Profile"}}.check(t, "login", "-s", URL, "-u", clienttest.User)

		// 令牌只落盘、不输出：stdout / stderr 里都不能出现它的值。
		store := mustStore(t)
		_, p, err := store.Current()
		if err != nil || p.Token == "" {
			t.Fatalf("登录后当前 Profile 应保存令牌: %v", err)
		}
		if strings.Contains(r.stdout, p.Token) || strings.Contains(r.stderr, p.Token) {
			t.Error("登录输出里出现了令牌明文")
		}
		info, err := os.Stat(store.Path())
		if err != nil {
			t.Fatal(err)
		}
		if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
			t.Errorf("凭据文件权限 = %v, want 0600", info.Mode().Perm())
		}

		// 登录之后不再需要 -s。
		expect{code: ExitOK, stdout: []string{"已登录", "可达"}}.check(t, "whoami")

		// 密码错误不影响已保存的登录。
		feedStdin(t, "wrong-password\n")
		expect{code: ExitFailure, stderr: []string{"账号或密码错误"}}.check(t, "login", "-u", clienttest.User)
		expect{code: ExitOK, stdout: []string{"已登录"}}.check(t, "whoami")

		// 非交互环境又没有输入：报错并说明怎么传密码。
		expect{code: ExitFailure, stderr: []string{"未读到密码", "管道"}}.check(t, "login")

		// --from-file 读第一行，容忍 CRLF。
		file := filepath.Join(t.TempDir(), "pass.txt")
		if err := os.WriteFile(file, []byte(clienttest.Pass+"\r\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		expect{code: ExitOK, stdout: []string{"已登录"}}.check(t, "login", "--from-file", file, "-u", clienttest.User)

		// --json：结果是结构化的，提示不进 stdout。
		feedStdin(t, clienttest.Pass+"\n")
		r = expect{code: ExitOK, stdout: []string{`"ok":true`}}.check(t, "login", "-s", URL, "-u", clienttest.User, "--json")
		if m := decodeJSON(t, r); m["server"] != URL || m["profile"] == "" {
			t.Errorf("--json 登录结果 = %v", m)
		}
	})

	t.Run("Profile 管理", func(t *testing.T) {
		expect{code: ExitOK, stdout: []string{"已登记 Profile「backup」"}}.check(t, "profile", "add", "backup", "http://127.0.0.1:1")
		expect{code: ExitOK, stdout: []string{"backup"}}.check(t, "profile", "list")
		// 指向没有服务的端口：连接被拒，属于网络错误。
		expect{code: ExitNetwork, stderr: []string{"uploader 正在运行"}}.check(t, "-p", "backup", "status")
		expect{code: ExitOK, stdout: []string{"backup"}}.check(t, "profile", "rm", "backup")
		expect{code: ExitFailure, stderr: []string{"不存在"}}.check(t, "profile", "rm", "backup")
		expect{code: ExitFailure, stderr: []string{"不存在"}}.check(t, "profile", "use", "nosuch")
		// 其余 Profile 不受影响。
		expect{code: ExitOK, stdout: []string{"已登录"}}.check(t, "whoami")
	})

	t.Run("令牌失效", func(t *testing.T) {
		t.Setenv(profile.EnvDir, t.TempDir())
		store := mustStore(t)
		if _, err := store.Add("stale", URL); err != nil {
			t.Fatal(err)
		}
		if err := store.SetToken("stale", "not-a-real-token", 0); err != nil {
			t.Fatal(err)
		}
		expect{code: ExitAuth, stderr: []string{"重新登录"}}.check(t, "status")
		// --json 下 stdout 必须干净：没有数据就不输出，不输出半个结果。
		r := expect{code: ExitAuth}.check(t, "status", "--json")
		if strings.TrimSpace(r.stdout) != "" {
			t.Errorf("未认证时不应输出任何数据: %q", r.stdout)
		}
	})

	t.Run("退出登录", func(t *testing.T) {
		expect{code: ExitOK, stdout: []string{"已退出登录"}}.check(t, "logout")
		expect{code: ExitOK, stdout: []string{"当前未登录"}}.check(t, "logout")
		// 令牌吊销后拿旧令牌也不行。
		expect{code: ExitAuth}.check(t, "status")
		feedStdin(t, clienttest.Pass+"\n")
		expect{code: ExitOK}.check(t, "login", "-u", clienttest.User)
	})

	for _, enc := range []bool{false, true} {
		mode := map[bool]string{false: "明文", true: "加密"}[enc]
		t.Run(mode, func(t *testing.T) {
			console.SetConfig(enc)
			console.RunHub()
			t.Cleanup(func() {
				console.SetConfig(false)
				console.RunHub()
			})

			r := expect{code: ExitOK, stdout: []string{"并发 3", "上传队列", "监控目录", "OpenList"}}.check(t, "status")
			if strings.Contains(r.stdout, "keep-me") {
				t.Error("总览不应出现配置里的密码")
			}
			m := decodeJSON(t, expect{code: ExitOK}.check(t, "status", "--json"))
			if st, _ := m["status"].(map[string]any); st["workers"] != float64(3) {
				t.Errorf("status --json 的 status.workers = %v, want 3", st["workers"])
			}
			// whoami 报告的加密状态应与服务端开关一致。
			whoami := expect{code: ExitOK}.check(t, "whoami", "--json")
			if got, _ := decodeJSON(t, whoami)["encrypted"].(bool); got != enc {
				t.Errorf("%s 模式下 whoami --json 的 encrypted = %v", mode, got)
			}

			expect{code: ExitOK}.check(t, "dirs")
			r = expect{code: ExitOK}.check(t, "dirs", "--json")
			if !strings.HasPrefix(strings.TrimSpace(r.stdout), "[") {
				t.Errorf("dirs --json 应输出数组: %q", r.stdout)
			}

			expect{code: ExitOK, stdout: []string{"已暂停目录扫描与上传"}}.check(t, "ctl", "pause")
			expect{code: ExitOK, stdout: []string{"已触发深度重新扫描"}}.check(t, "ctl", "rescan")
			paused := expect{code: ExitOK}.check(t, "ctl", "pause", "--json")
			if m := decodeJSON(t, paused); m["action"] != "pause" {
				t.Errorf("ctl --json 结果 = %v", m)
			}
			// 未知指令是用法错误：报错并附上列出可用指令的用法。
			expect{code: ExitFailure, stderr: []string{"未知的指令", "用法:", "relogin"}}.check(t, "ctl", "bogus")

			r = expect{code: ExitOK, stdout: []string{"sakura", "fallback", "共 2 个主播"}}.check(t, "live", "ls")
			if strings.Contains(r.stdout, "example") {
				t.Error("任务表不应出现占位地址")
			}
			r = expect{code: ExitOK}.check(t, "live", "ls", "--json")
			var tasks []map[string]any
			if err := json.Unmarshal([]byte(r.stdout), &tasks); err != nil || len(tasks) != 2 {
				t.Errorf("live ls --json 应是 2 个任务的数组: %v\n%s", err, r.stdout)
			}

			// Phase 2a：单主播参数 / 内置引擎设置 / 录制统计（明文与加密各跑一轮真修改）。
			expect{code: ExitOK, stdout: []string{"录制视频", "画质", "录制时段"}}.check(t, "live", "flags", "sakura", "--show")
			flagSeg, cfgSeg := "60", "90"
			if enc {
				flagSeg, cfgSeg = "45", "75"
			}
			r = expect{code: ExitOK, stdout: []string{`"ok":true`}}.check(t, "live", "flags", "sakura",
				"--quality", "uhd", "--segment-time", flagSeg, "--window", "20:00-02:00", "--title-block", "带货,回放", "--json")
			if m := decodeJSON(t, r); m["ok"] != true {
				t.Errorf("live flags --json 结果不符: %v", m)
			} else if ch, _ := m["changed"].([]any); len(ch) == 0 {
				t.Errorf("live flags --json 应记录实际改动: %v", m)
			} else if fl, _ := m["flags"].(map[string]any); fl["title_block"] != "带货|回放" {
				t.Errorf("标题过滤词应按服务端规则归一为 带货|回放，得到 %v", fl["title_block"])
			}
			// 再次提交等价取值（含未归一的逗号写法）：判定为未做修改。
			expect{code: ExitOK, stdout: []string{"已经是目标值，未做修改"}}.check(t, "live", "flags", "sakura",
				"--quality", "uhd", "--segment-time", flagSeg, "--title-block", "带货，回放")

			expect{code: ExitOK, stdout: []string{"默认画质", "切片时长", "花屏检测"}}.check(t, "live", "config", "get")
			cfgBefore := decodeJSON(t, expect{code: ExitOK}.check(t, "live", "config", "get", "--json"))
			r = expect{code: ExitOK, stdout: []string{`"ok":true`}}.check(t, "live", "config", "set", "--segment-time", cfgSeg, "--json")
			if ch, _ := decodeJSON(t, r)["changed"].([]any); len(ch) != 1 {
				t.Errorf("live config set 应仅改 1 项，得到 %v", ch)
			}
			// RMW 核对：只改 segment_time 时其余字段（save_path / quality）保持不变。
			cfgAfter := decodeJSON(t, expect{code: ExitOK}.check(t, "live", "config", "get", "--json"))
			if cfgAfter["save_path"] != cfgBefore["save_path"] || cfgAfter["quality"] != cfgBefore["quality"] {
				t.Errorf("live config set 破坏了未修改字段: before=%v after=%v", cfgBefore["save_path"], cfgAfter["save_path"])
			}
			expect{code: ExitOK, stdout: []string{"还没有录制数据"}}.check(t, "live", "stats")
			if m := decodeJSON(t, expect{code: ExitOK}.check(t, "live", "stats", "--json")); m["total_files"] != float64(0) {
				t.Errorf("live stats --json = %v", m)
			}

			// Phase 2b：上传队列 / 历史 / 高光 / 加密与明文日志导出。
			expect{code: ExitOK, stdout: []string{"上传队列"}}.check(t, "upload", "ls")
			expect{code: ExitOK, stdout: []string{"上传队列"}}.check(t, "upload", "queue")
			expect{code: ExitFailure, stderr: []string{"已暂停"}}.check(t, "upload", "retry-fail")
			app.SetRunning(true)
			expect{code: ExitFailure, stderr: []string{"先开启自动上传"}}.check(t, "upload", "retry-fail")
			app.CfgStore.Update(func(c *config.Config) { c.EnableUpload = true })
			expect{code: ExitOK, stdout: []string{"已触发重扫"}}.check(t, "upload", "retry-fail")
			app.CfgStore.Update(func(c *config.Config) { c.EnableUpload = false })
			app.SetRunning(false)
			expect{code: ExitFailure, stderr: []string{"--yes"}}.check(t, "upload", "clear-fail")
			expect{code: ExitOK, stdout: []string{"已清空失败任务队列"}}.check(t, "upload", "clear-fail", "-y")
			expect{code: ExitOK, stdout: []string{"已清空成功任务队列"}}.check(t, "upload", "clear-success", "-y")

			expect{code: ExitOK, stdout: []string{"没有匹配的上传历史"}}.check(t, "history")
			if m := decodeJSON(t, expect{code: ExitOK}.check(t, "history", "--json")); m["total"] != float64(0) {
				t.Errorf("history --json = %v", m)
			}
			expect{code: ExitFailure, stderr: []string{"--page"}}.check(t, "history", "--page", "0")

			expect{code: ExitOK, stdout: []string{"高光判定", "今日统计"}}.check(t, "highlight", "live")
			if m := decodeJSON(t, expect{code: ExitOK}.check(t, "highlight", "live", "--json")); m["pending"] != float64(0) {
				t.Errorf("highlight live --json = %v", m)
			}
			expect{code: ExitFailure, stderr: []string{"高光源片缩略图"}}.check(t, "highlight", "thumb", "no-such-clip.ts")

			exportFile := filepath.Join(t.TempDir(), "export.log")
			exportMarker := "export-check-" + mode
			app.AppLogs.Add("info", "[BUILTIN] "+exportMarker, "")
			waitLogs(t, URL, exportMarker, 1)
			expect{code: ExitOK, stdout: []string{"已导出"}}.check(t, "logs", "export", "--out", exportFile, "--grep", exportMarker)
			rawLog, rerr := os.ReadFile(exportFile)
			if rerr != nil || !strings.Contains(string(rawLog), exportMarker) {
				t.Errorf("%s 模式下 logs export 文件未包含预期内容 (%v): %q", mode, rerr, string(rawLog))
			}

			// Phase 2c：Cookie 凭证（脱敏 / --reveal / --from-file / RMW）与外置引擎（状态 / 名单 CRUD）。
			dyCk := "ttwid=secret-douyin-token-1234567890-" + mode
			ksCk := "did=secret-kuaishou-token-abcdef1234-" + mode
			ckFile := filepath.Join(t.TempDir(), "ks.ck")
			if err := os.WriteFile(ckFile, []byte(ksCk+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			feedStdin(t, dyCk+"\n")
			r = expect{code: ExitOK, stdout: []string{"已更新 抖音 的内置 Cookie"}, notStdout: []string{dyCk}}.check(t, "cookie", "set", "dy")
			expect{code: ExitOK, stdout: []string{"已更新 快手 的内置 Cookie"}, notStdout: []string{ksCk}}.check(t, "cookie", "set", "kuaishou", "--from-file", ckFile)
			// 默认脱敏（含 --json），不能泄漏明文；同时验证两个平台都保留（RMW 未覆盖）。
			expect{code: ExitOK, stdout: []string{"抖音", "快手", "已配置"}, notStdout: []string{dyCk, ksCk}}.check(t, "cookie", "ls")
			expect{code: ExitOK, notStdout: []string{dyCk, ksCk}}.check(t, "cookie", "ls", "--json")
			expect{code: ExitOK, stdout: []string{dyCk, ksCk}}.check(t, "cookie", "ls", "--reveal")
			expect{code: ExitOK, stdout: []string{"抖音", "快手"}}.check(t, "cookie", "health")
			expect{code: ExitFailure, stderr: []string{"--yes"}}.check(t, "cookie", "set", "kuaishou", "--clear")
			expect{code: ExitOK, stdout: []string{"已清空 快手 的内置 Cookie"}}.check(t, "cookie", "set", "kuaishou", "--clear", "-y")
			// 清空快手后，抖音必须仍在。
			expect{code: ExitOK, stdout: []string{dyCk}, notStdout: []string{ksCk}}.check(t, "cookie", "ls", "--reveal")

			// 外置 config.ini 凭证：先写入基线 config.ini，测试 ext-set 局部合并与 ext-get 脱敏。
			if err := os.WriteFile("config.ini", []byte("[base]\nlive_path=/old/path\n[cookie]\ndouyin_cookie=old_dy_secret_9999999\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			expect{code: ExitOK, stdout: []string{"/old/path"}, notStdout: []string{"old_dy_secret_9999999"}}.check(t, "cookie", "ext-get")
			expect{code: ExitOK, stdout: []string{"old_dy_secret_9999999"}}.check(t, "cookie", "ext-get", "--reveal")
			expect{code: ExitOK, stdout: []string{"已更新外置引擎凭证"}}.check(t, "cookie", "ext-set", "--save-path", "/new/path")
			// 仅改 save-path 后，旧 douyin_cookie 必须保留。
			expect{code: ExitOK, stdout: []string{"/new/path", "old_dy_secret_9999999"}}.check(t, "cookie", "ext-get", "--reveal")

			// 外置引擎状态与外置名单 CRUD。
			expect{code: ExitOK, stdout: []string{"外置 Docker 容器"}}.check(t, "ext", "status")
			expect{code: ExitFailure, stderr: []string{"--yes"}}.check(t, "ext", "stop")
			u1 := "https://live.douyin.com/ext100-" + mode
			u2 := "https://live.douyin.com/ext200-" + mode
			expect{code: ExitOK, stdout: []string{"已添加到外置名单"}}.check(t, "ext", "streamers", "add", u1, "--name", "外置主播甲")
			expect{code: ExitOK, stdout: []string{"已添加到外置名单"}}.check(t, "ext", "streamers", "add", u2, "--name", "外置主播乙", "--disabled")
			expect{code: ExitOK, stdout: []string{"外置主播甲", "外置主播乙", "启用", "禁用"}}.check(t, "ext", "streamers", "ls")
			expect{code: ExitOK, stdout: []string{"已禁用外置主播"}}.check(t, "ext", "streamers", "toggle", "外置主播甲")
			expect{code: ExitFailure, stderr: []string{"--yes"}}.check(t, "ext", "streamers", "rm", "外置主播乙")
			expect{code: ExitOK, stdout: []string{"已从外置名单删除"}}.check(t, "ext", "streamers", "rm", "外置主播乙", "-y")
			expect{code: ExitOK, stdout: []string{"已从外置名单删除"}}.check(t, "ext", "streamers", "rm", "外置主播甲", "-y")

			// Phase 2d：姿态训练命令 + 系统配置（脱敏 / RMW 保留 dirs/remotePass/bilibili/姿态门 / check-remote）。
			expect{code: ExitOK, stdout: []string{"姿态训练总览", "生产姿态门参数"}}.check(t, "pose", "summary")
			expect{code: ExitOK, stdout: []string{"姿态训练实时过程"}}.check(t, "pose", "live")
			expect{code: ExitOK}.check(t, "pose", "clips", "--json")
			expect{code: ExitOK, stdout: []string{"sample-clip"}}.check(t, "pose", "clip", "sample-clip")
			r = expect{code: ExitFailure}.check(t, "pose", "apply-best")
			if !strings.Contains(r.stderr, "姿态语义门") && !strings.Contains(r.stderr, "重定标") {
				t.Errorf("pose apply-best 未给出预期拦截提示: %s", r.stderr)
			}
			expect{code: ExitFailure, stderr: []string{"--yes"}}.check(t, "pose", "auto-apply", "on")
			expect{code: ExitFailure, stderr: []string{"未找到该训练切片"}}.check(t, "pose", "thumb", "no-such-pose-clip")

			// 先往服务端注入 dirs / remotePass / bilibili / 姿态门，验证 config get 脱敏与 config set RMW 完整保留。
			app.CfgStore.Update(func(cfg *config.Config) {
				cfg.Dirs = []string{"/rec/dir1", "/rec/dir2"}
				cfg.RemotePass = "super-secret-remote-pass-9876"
				cfg.Bilibili.SessData = "bili-sess-secret-123456"
				cfg.Bilibili.BiliJct = "bili-jct-secret-654321"
				cfg.Bilibili.DedeUserID = "99887766"
				cfg.Builtin.HighlightPoseGate = &config.HighlightPoseGateConfig{
					Enable: true, DetMin: 0.3, VisMin: 0.6, FaceMax: 0.12, KeepRatio: 0.3, FPS: 5,
				}
			})
			expect{code: ExitOK, stdout: []string{"引擎对接", "传输策略"}, notStdout: []string{"super-secret-remote-pass-9876", "bili-sess-secret-123456"}}.check(t, "config", "get")
			expect{code: ExitOK, notStdout: []string{"super-secret-remote-pass-9876", "bili-sess-secret-123456"}}.check(t, "config", "get", "--json")
			expect{code: ExitOK, stdout: []string{"super-secret-remote-pass-9876", "bili-sess-secret-123456"}}.check(t, "config", "get", "--reveal")
			expect{code: ExitOK, stdout: []string{"上传并发数"}}.check(t, "config", "get", "workers")
			expect{code: ExitFailure, stderr: []string{"不能通过控制台 API 修改"}}.check(t, "config", "set", "bilibili.sessdata", "hack")

			wantWorkers := "5"
			if enc {
				wantWorkers = "6"
			}
			r = expect{code: ExitOK, stdout: []string{`"ok":true`}}.check(t, "config", "set", "workers", wantWorkers, "--json")
			if ch, _ := decodeJSON(t, r)["changed"].([]any); len(ch) != 1 {
				t.Errorf("config set workers 应仅改 1 项，得到 %v", ch)
			}
			// 关键验收：修改 workers 后，dirs / remotePass / bilibili / highlight_pose_gate 必须全部完整保留！
			afterCfg := app.AppCfg()
			if afterCfg.RemotePass != "super-secret-remote-pass-9876" ||
				len(afterCfg.Dirs) != 2 || afterCfg.Dirs[0] != "/rec/dir1" ||
				afterCfg.Bilibili.SessData != "bili-sess-secret-123456" ||
				afterCfg.Bilibili.BiliJct != "bili-jct-secret-654321" ||
				afterCfg.Bilibili.DedeUserID != "99887766" ||
				afterCfg.Builtin.HighlightPoseGate == nil || !afterCfg.Builtin.HighlightPoseGate.Enable ||
				afterCfg.Builtin.HighlightPoseGate.VisMin != 0.6 {
				t.Errorf("%s 模式下 config set workers 后丢掉了保留字段: %+v", mode, afterCfg)
			}
			// 远端路径预检安全边界：更换目标地址但不给新凭据必须被拒绝（防止向新地址泄漏旧密码）。
			expect{code: ExitFailure, stderr: []string{"完整的新凭据"}}.check(t, "config", "check-remote",
				"--remote-server", "http://127.0.0.1:1", "--remote-base", "/百度网盘", "--json")
			// 提供独立新凭据指向不可达端口：应返回 ok=false 与非零退出码，同时 --json 干净输出结构。
			probePassFile := filepath.Join(t.TempDir(), "probe_pass.txt")
			if err := os.WriteFile(probePassFile, []byte("brand-new-probe-pass\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			r = expect{code: ExitFailure, stderr: []string{"预检未通过"}}.check(t, "config", "check-remote",
				"--remote-server", "http://127.0.0.1:1", "--remote-user", "probeuser", "--remote-pass-file", probePassFile,
				"--remote-base", "/百度网盘", "--json")
			if m := decodeJSON(t, r); m["ok"] != false || m["resolved_base"] != "/百度网盘" {
				t.Errorf("check-remote --json = %v", m)
			}
			expect{code: ExitFailure, stderr: []string{"不是交互终端"}}.check(t, "config", "edit")
			// 恢复 workers=3 以免影响后面用例（如 status 断言 "并发 3"）。
			expect{code: ExitOK}.check(t, "config", "set", "workers", "3")

			expect{code: ExitOK}.check(t, "logs", "-n", "5", "--json")
		})
	}

	t.Run("行内实时视图（无头）", func(t *testing.T) {
		// 开发机没有交互终端，但 Bubble Tea 可以把画面写进内存缓冲、从管道读按键：
		// 这样仍然能把真实的渲染管线、消息循环、WS 接线整条跑一遍。
		c, err := env.Client()
		if err != nil {
			t.Fatal(err)
		}
		run := func(cl *client.Client, spec watchSpec, ready func(string) bool, keys string) (*watchModel, string, error) {
			t.Helper()
			var screen syncBuffer
			inR, inW := io.Pipe()
			defer inW.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			m := newWatchModel(cl, spec)
			done := make(chan error, 1)
			go func() {
				done <- runWatchProgram(ctx, m, watchIO{out: &screen, in: inR, size: &tea.WindowSizeMsg{Width: 120, Height: 40}})
			}()
			// 等首帧画出来再按键。视图也可能不等按键就自己退出（不可恢复的错误），那就直接带出结果。
			deadline := time.Now().Add(15 * time.Second)
			for !ready(ansi.Strip(screen.String())) {
				select {
				case err := <-done:
					return m, ansi.Strip(screen.String()), err
				default:
				}
				if time.Now().After(deadline) {
					cancel()
					<-done
					t.Fatalf("实时视图在 15 秒内没有画出预期的画面:\n%s", tail(screen.String(), 2000))
					return nil, "", nil
				}
				time.Sleep(30 * time.Millisecond)
			}
			if keys != "" {
				if _, err := io.WriteString(inW, keys); err != nil {
					t.Fatal(err)
				}
			}
			select {
			case err := <-done:
				return m, ansi.Strip(screen.String()), err
			case <-time.After(15 * time.Second):
				cancel()
				<-done
				t.Fatalf("实时视图在按键 %q 后没有退出:\n%s", keys, screen.String())
				return nil, "", nil
			}
		}

		// 直播任务：首帧是任务表，按 q 退出；退出后 WS 流必须随之关闭。
		m, screen, err := run(c, liveWatchSpec(c, taskFilter{}), func(f string) bool {
			return strings.Contains(f, "sakura") && strings.Contains(f, "平台")
		}, "q")
		if err != nil {
			t.Fatalf("live ls -w 异常退出: %v\n%s", err, screen)
		}
		for _, want := range []string{"sakura", "共 2 个主播", "[r] 刷新", "[q] 退出"} {
			if !strings.Contains(screen, want) {
				t.Errorf("画面应包含 %q:\n%s", want, tail(screen, 1500))
			}
		}
		select {
		case <-m.stream.Done():
		default:
			t.Error("视图退出后 WS 流没有关闭（goroutine 泄漏）")
		}

		// 实时日志：先出首帧，再跟上新到的日志；Ctrl+C 也能退出。
		const marker = "inline-marker-55"
		app.AppLogs.Add("info", "[BUILTIN] "+marker+" 首帧", "")
		waitLogs(t, URL, marker, 1)
		go func() {
			for i := 0; i < 20; i++ {
				time.Sleep(150 * time.Millisecond)
				app.AppLogs.Add("info", fmt.Sprintf("[BUILTIN] %s 新到 %d", marker, i), "")
			}
		}()
		_, screen, err = run(c, logWatchSpec(c, "", marker, 50), func(f string) bool {
			// 首帧之后要等至少一条 WS 推送来的新日志画出来，才说明实时追加真的在工作。
			return strings.Contains(f, marker+" 新到 ")
		}, "\x03")
		if err != nil {
			t.Fatalf("logs -f 异常退出: %v\n%s", err, screen)
		}
		if !strings.Contains(screen, marker+" 新到 ") {
			t.Errorf("实时日志画面里应出现 WS 推送来的新日志:\n%s", tail(screen, 1500))
		}

		// 令牌失效：首帧拉取就是未认证，视图自行退出并把原因带出来。
		stale := client.New(URL)
		stale.SetToken("not-a-real-token")
		_, screen, err = run(stale, statusWatchSpec(stale), func(f string) bool { return false }, "")
		if !errors.Is(err, client.ErrUnauthenticated) {
			t.Errorf("令牌失效时应以未认证错误退出，得到 %v", err)
		}

		// 总览：按 esc 退出。
		_, screen, err = run(c, statusWatchSpec(c), func(f string) bool {
			return strings.Contains(f, "上传队列") && strings.Contains(f, "监控目录")
		}, "\x1b")
		if err != nil {
			t.Fatalf("status -w 异常退出: %v\n%s", err, screen)
		}
	})

	t.Run("直播任务", func(t *testing.T) {
		expect{code: ExitOK, stdout: []string{"sakura"}}.check(t, "live", "ls", "--status", "paused")
		expect{code: ExitOK, stdout: []string{"没有符合条件的直播任务"}}.check(t, "live", "ls", "--status", "live")
		expect{code: ExitFailure, stderr: []string{"--status"}}.check(t, "live", "ls", "--status", "bogus")
		expect{code: ExitOK, stdout: []string{"sakura"}}.check(t, "live", "ls", "-P", "twitch")
		expect{code: ExitOK, stdout: []string{"没有符合条件的直播任务"}}.check(t, "live", "ls", "-P", "dy")

		// 已暂停的任务再暂停：不重复下发，给出说明。按主播名与按完整键定位到同一个任务。
		expect{code: ExitOK, stdout: []string{"已是暂停状态，已跳过"}}.check(t, "live", "pause", "sakura")
		expect{code: ExitOK, stdout: []string{"已是暂停状态，已跳过"}}.check(t, "live", "pause", "Twitch_sakura_live")

		expect{code: ExitFailure, stderr: []string{"没有匹配"}}.check(t, "live", "pause", "nosuch")
		// 「a」同时命中两个主播，非交互环境没法选择：报错并列出候选，一个都不动。
		r := expect{code: ExitFailure, stderr: []string{"匹配到多个", "fallback", "sakura"}}.check(t, "live", "pause", "a")
		if strings.Contains(r.stdout, "已暂停 ") {
			t.Error("有歧义时不应执行任何一个")
		}
		// 服务端的业务校验原样透出。
		expect{code: ExitFailure, stderr: []string{"已暂停", "探测"}}.check(t, "live", "probe", "sakura")
		expect{code: ExitFailure, stderr: []string{"无法切段"}}.check(t, "live", "cut", "sakura")

		// Phase 2a 参数校验、确认与帮助排版。
		expect{code: ExitFailure, stderr: []string{"--quality", "无法识别"}}.check(t, "live", "flags", "sakura", "--quality", "bogus")
		expect{code: ExitFailure, stderr: []string{"录制时段", "格式不对"}}.check(t, "live", "flags", "sakura", "--window", "25:00-26:00")
		expect{code: ExitFailure, stderr: []string{"--segment-time", "不能是负数"}}.check(t, "live", "flags", "sakura", "--segment-time", "-1")
		expect{code: ExitOK, stdout: []string{"已更新", "切片时长", "重开会话"}}.check(t, "live", "flags", "sakura", "--segment-time", "30")
		expect{code: ExitFailure, stderr: []string{"--yes"}}.check(t, "live", "config", "set", "--video-watermark-enable", "true")
		expect{code: ExitFailure, stderr: []string{"不能设为 0"}}.check(t, "live", "config", "set", "--highlight-threshold", "0")
		expect{code: ExitFailure, stderr: []string{"不是交互终端"}}.check(t, "live", "config", "edit")

		// 动态补全：值用唯一的「平台_房间号」，说明栏带主播名。
		pauseCmd, _, _ := NewRoot().Find([]string{"live", "pause"})
		got, _ := completeTargets(pauseCmd, nil, "saku")
		if len(got) != 1 || !strings.HasPrefix(got[0], "Twitch_sakura_live\tsakura ") {
			t.Errorf("补全 saku = %q", got)
		}
		if got, _ := completeTargets(pauseCmd, nil, "zzz"); len(got) != 0 {
			t.Errorf("补全 zzz 应为空，得到 %q", got)
		}
		helpRes := expect{code: ExitOK}.check(t, "live", "config", "set", "--help")
		if strings.Contains(helpRes.stdout, "：\n") {
			t.Errorf("live config set --help 存在空提示的多余冒号:\n%s", helpRes.stdout)
		}

		// 危险操作：非交互环境没有 --yes 就拒绝。
		expect{code: ExitFailure, stderr: []string{"--yes"}}.check(t, "live", "rm", "fallback")
		expect{code: ExitFailure, stderr: []string{"--yes"}}.check(t, "live", "pause-all")
		expect{code: ExitOK, stdout: []string{"fallback"}}.check(t, "live", "ls")

		expect{code: ExitFailure, stderr: []string{"http://"}}.check(t, "live", "add", "live.douyin.com/1")
		expect{code: ExitFailure, stderr: []string{"--name"}}.check(t, "live", "add", "https://a.example/1", "https://a.example/2", "--name", "x")
		expect{code: ExitFailure, stderr: []string{"没有可添加"}}.check(t, "live", "add")
		// 服务端认不出平台的地址会被静默跳过：不能凭「提交了 1 行」就谎报「已添加」。
		r = expect{code: ExitOK, stdout: []string{"没有新增任务"}}.check(t, "live", "add", clienttest.NoOpURL)
		added := expect{code: ExitOK}.check(t, "live", "add", clienttest.NoOpURL, "--json")
		if m := decodeJSON(t, added); m["added"] != float64(0) {
			t.Errorf("占位地址不应计入新增: %v", m)
		}

		expect{code: ExitOK, stdout: []string{"已暂停全部主播的监控"}}.check(t, "live", "pause-all", "-y")

		// 删除任务（放在最后，之后列表里只剩 sakura）。
		expect{code: ExitOK, stdout: []string{"已删除", "fallback"}}.check(t, "live", "rm", "fallback", "-y")
		expect{code: ExitOK, notStdout: []string{"fallback"}}.check(t, "live", "ls")
		// 再删一次：目标已不存在，逐目标报错；--json 里 ok=false，不谎报成功。
		r = expect{code: ExitFailure, notStdout: []string{"已删除"}}.check(t, "live", "rm", "fallback", "-y", "--json")
		if m := decodeJSON(t, r); m["ok"] != false {
			t.Errorf("删除不存在的任务应 ok=false: %v", m)
		}
	})

	t.Run("日志", func(t *testing.T) {
		marker := "ucli-marker-7f3a"
		app.AppLogs.Add("info", "[BUILTIN] 命令层测试 "+marker, "")
		app.AppLogs.Add("error", "[UPLOAD] 命令层测试 "+marker+" failed", "")
		waitLogs(t, URL, marker, 2)

		r := expect{code: ExitOK, stdout: []string{"[BUILTIN] 命令层测试", "[ERR] [UPLOAD] 命令层测试"}}.check(t, "logs", "--grep", marker)
		// 旧 → 新：info 那条在 error 之前。
		if strings.Index(r.stdout, "[BUILTIN]") > strings.Index(r.stdout, "[ERR]") {
			t.Errorf("日志应按时间正序输出:\n%s", r.stdout)
		}
		r = expect{code: ExitOK, stdout: []string{"[ERR]"}, notStdout: []string{"[BUILTIN]"}}.check(t, "logs", "--level", "error", "--grep", marker)
		expect{code: ExitOK}.check(t, "logs", "--level", "warning", "-n", "3") // warning 是 warn 的别名
		expect{code: ExitFailure, stderr: []string{"日志级别"}}.check(t, "logs", "--level", "bogus")
		expect{code: ExitFailure, stderr: []string{"--page"}}.check(t, "logs", "--page", "0")
		expect{code: ExitOK, stdout: []string{"没有匹配的日志"}}.check(t, "logs", "--grep", "no-such-marker-zzz")
		r = expect{code: ExitOK}.check(t, "logs", "--grep", marker, "--json")
		if items, _ := decodeJSON(t, r)["items"].([]any); len(items) != 2 {
			t.Errorf("logs --json 应有 2 条: %s", r.stdout)
		}
	})

	t.Run("实时模式", func(t *testing.T) {
		// 输出被重定向时行内实时视图跑不了：给出能照着做的提示。
		r := expect{code: ExitFailure, stderr: []string{"可交互终端"}}.check(t, "status", "-w")
		if !strings.Contains(r.stderr, "--json") {
			t.Errorf("应提示如何替代实时视图:\n%s", r.stderr)
		}

		// --json 实时模式：逐行输出（NDJSON），ctx 取消即退出。
		const marker = "follow-marker-91"
		app.AppLogs.Add("info", "[BUILTIN] "+marker+" 首帧", "")
		waitLogs(t, URL, marker, 1)
		// 持续产生新日志：不依赖 WS 恰好在某条日志之前连上。
		stop := make(chan struct{})
		defer close(stop)
		go func() {
			for i := 0; ; i++ {
				select {
				case <-stop:
					return
				case <-time.After(150 * time.Millisecond):
					app.AppLogs.Add("info", fmt.Sprintf("[BUILTIN] %s 新到 %d", marker, i), "")
				}
			}
		}()
		ctx, cancel := context.WithTimeout(context.Background(), 2500*time.Millisecond)
		defer cancel()
		r = runCLIUntil(t, ctx, "logs", "-f", "--json", "--grep", marker)
		if lines := decodeJSONLines(t, r); r.code != ExitOK || len(lines) < 2 {
			t.Errorf("logs -f --json 应输出首帧加后续新日志（退出码 %d）:\n%s", r.code, r.stdout)
		}

		ctx2, cancel2 := context.WithTimeout(context.Background(), 1200*time.Millisecond)
		defer cancel2()
		r = runCLIUntil(t, ctx2, "live", "ls", "-w", "--json")
		if lines := decodeJSONLines(t, r); r.code != ExitOK || len(lines) < 1 || !strings.Contains(lines[0], "sakura") {
			t.Errorf("live ls -w --json 首帧应是任务数组（退出码 %d）:\n%s", r.code, r.stdout)
		}
	})

	t.Run("输出格式", func(t *testing.T) {
		// --ascii：图标全部降级，不能残留任何符号（中文正文不受影响）。
		symbols := []string{"●", "○", "◉", "⟳", "⏸", "⊘", "✖", "✔", "▲", "▸", "•", "★", "█", "░", "╭", "╮", "╰", "╯", "─", "│"}
		for _, args := range [][]string{{"--ascii", "live", "ls"}, {"--ascii", "status"}, {"--ascii", "profile", "list"}, {"--ascii", "logs", "-n", "3"}} {
			r := expect{code: ExitOK}.check(t, args...)
			for _, sym := range symbols {
				if strings.Contains(r.stdout, sym) {
					t.Errorf("ucli %s：--ascii 下残留符号 %q", strings.Join(args, " "), sym)
				}
			}
		}
		r := expect{code: ExitOK}.check(t, "--no-color", "live", "ls")
		if strings.Contains(r.stdout, "\x1b") {
			t.Error("--no-color 下仍有转义序列")
		}
		// -o wide：次要列保留并放宽截断。
		expect{code: ExitOK, stdout: []string{"房间号", "sakura_live"}}.check(t, "-o", "wide", "live", "ls")
		expect{code: ExitFailure, stderr: []string{"--output"}}.check(t, "-o", "yaml", "status")
	})

	t.Run("用法错误", func(t *testing.T) {
		// 报错与用法都是中文，并且附上用法说明。
		expect{code: ExitFailure, stderr: []string{`未知的子命令 "no-such-command"`, "用法:"}}.check(t, "no-such-command")
		expect{code: ExitFailure, stderr: []string{`未知的子命令 "no-such-action"`, "用法:", "pause"}}.check(t, "live", "no-such-action")
		expect{code: ExitFailure, stderr: []string{"未知的参数 --bogus", "用法:"}}.check(t, "status", "--bogus")
		expect{code: ExitFailure, stderr: []string{"未知的短参数 -z", "用法:"}}.check(t, "status", "-z")
		expect{code: ExitFailure, stderr: []string{`未知的子命令 "extra-arg"`, "用法:"}}.check(t, "status", "extra-arg")
		expect{code: ExitFailure, stderr: []string{"至少需要 1 个参数", "用法:"}}.check(t, "live", "pause")
		// 子命令拼错时给出拼写相近的建议。
		expect{code: ExitFailure, stderr: []string{"是否想输入:", "pause-all"}}.check(t, "live", "pause-al")
		// 运行期错误不附用法：连接失败只要一句原因和下一步。
		r := expect{code: ExitNetwork}.check(t, "-s", "http://127.0.0.1:1", "status")
		if strings.Contains(r.stderr, "用法:") {
			t.Error("运行期错误不应附上整屏用法")
		}
	})

	t.Run("补全", func(t *testing.T) {
		expect{code: ExitOK, stdout: []string{"bash completion V2 for ucli", "__complete"}}.check(t, "completion", "bash")
		expect{code: ExitOK, stdout: []string{"Register-ArgumentCompleter"}}.check(t, "completion", "powershell")
		expect{code: ExitOK, stdout: []string{"#compdef ucli"}}.check(t, "completion", "zsh")
		expect{code: ExitOK, stdout: []string{"complete -c ucli"}}.check(t, "completion", "fish")
		expect{code: ExitOK, stdout: []string{"可用命令:"}}.check(t, "completion")
		expect{code: ExitFailure, stderr: []string{`未知的子命令 "nosuch"`}}.check(t, "completion", "nosuch")

		// 动态补全走 Cobra 的隐藏命令 __complete：最后一行是指令码，其余每行是「值\t说明」。
		r := expect{code: ExitOK}.check(t, "__complete", "live", "pause", "")
		if !strings.Contains(r.stdout, "Twitch_sakura_live\tsakura ") || !strings.HasSuffix(strings.TrimSpace(r.stdout), ":4") {
			t.Errorf("主播补全结果不符:\n%s", r.stdout)
		}
		r = expect{code: ExitOK}.check(t, "__complete", "live", "pause", "zzz")
		if strings.Contains(r.stdout, "Twitch_") {
			t.Errorf("没有匹配时不应给出补全值:\n%s", r.stdout)
		}
		r = expect{code: ExitOK}.check(t, "__complete", "ctl", "")
		if !strings.Contains(r.stdout, "relogin\tOpenList 远端授权已刷新") {
			t.Errorf("ctl 的指令补全不符:\n%s", r.stdout)
		}
		r = expect{code: ExitOK}.check(t, "__complete", "profile", "use", "")
		if !strings.Contains(r.stdout, "\t"+URL+"（当前）") || strings.Contains(r.stdout, "stale") {
			t.Errorf("Profile 名补全不符:\n%s", r.stdout)
		}
		// 帮助标题是中文；子命令的帮助里另有「全局参数」一段。
		expect{code: ExitOK, stdout: []string{"用法:", "可用命令:", "参数:", "查看任意命令的用法"}}.check(t, "--help")
		expect{code: ExitOK, stdout: []string{"用法:", "参数:", "全局参数:", `用 "ucli live [命令] --help"`}}.check(t, "live", "--help")
	})

	t.Run("顶层短命令与父命令直达", func(t *testing.T) {
		expect{code: ExitOK, stdout: []string{"工作台总览"}}.check(t, "st")
		expect{code: ExitOK, stdout: []string{"直播任务", "sakura"}}.check(t, "ls")
		expect{code: ExitOK, stdout: []string{"直播任务", "sakura"}}.check(t, "live")
		expect{code: ExitOK, stdout: []string{"上传队列"}}.check(t, "up")
		expect{code: ExitOK, stdout: []string{"高光判定"}}.check(t, "hl")
		expect{code: ExitOK, stdout: []string{"抖音"}}.check(t, "ck")
		expect{code: ExitOK, stdout: []string{"引擎对接"}}.check(t, "cfg")
		expect{code: ExitOK, stdout: []string{"外置 Docker 容器"}}.check(t, "ext")
		expect{code: ExitOK, stdout: []string{"姿态训练"}}.check(t, "pose")
		expect{code: ExitOK, stdout: []string{URL}}.check(t, "profile")
		// 非交互环境无参执行 ucli 不报错、干净打印用法；全屏 tui 子命令已彻底移除。
		expect{code: ExitOK, stdout: []string{"用法:"}}.check(t)
		expect{code: ExitFailure, stderr: []string{`未知的子命令 "tui"`}}.check(t, "tui")
	})

	if n := console.EncWritesInPlain.Load(); n != 0 {
		t.Errorf("全程出现 %d 次「服务端明文、客户端仍发密文」的写请求", n)
	}
}

// syncBuffer 可并发读写的缓冲：Bubble Tea 的渲染协程在写，测试协程在轮询读。
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// tail 取文本末尾至多 n 字节，报错信息里只放得下这么多。
func tail(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return "…（省略）…" + s[len(s)-n:]
}
