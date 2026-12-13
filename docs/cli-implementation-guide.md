# Go Auto Uploader 彩色 CLI / TUI 客户端实现方案

> 本文档面向 **Go Auto Uploader（抖音/快手/B站/Twitch/SOOP 自动录制与云盘归档系统）**，提供一套**具体、可直接落地、体验媲美网页控制台**的彩色命令行（CLI）与全屏交互式终端界面（TUI）实现蓝图。
> 所有接口路径、加密协议、状态枚举与配置字段均与当前仓库源码（`api/http/`、`internal/recorder/`、`internal/config/`、`web/index.html`）一一核对，可直接作为开发施工文档使用。

---

## 一、总体架构设计

### 1.1 为什么采用「独立 C/S 客户端 + 双形态（CLI + TUI）」

不建议另起一套独立录制引擎重写 CLI，而应新增一个独立的轻量客户端二进制 **`cmd/ucli`（命令行别名 `ucli`）**，通过现有 `uploader` 暴露的 **REST API + WebSocket `/ws/live`** 控制后台运行的录制与上传守护进程。原因如下：

1. **绝不中断 7×24 录制，杜绝孤儿 FFmpeg**：`uploader` 后台常驻负责 FFmpeg 录制、上传队列、哈希库与高光分析；`ucli` 随时打开、随时退出，不碰本地文件锁，也不会触发强制退出导致的孤儿 FFmpeg 问题（参见 `docs/architecture.md` 停机说明）。
2. **本机与远程通吃**：同一份 `ucli` 既能管本机 `http://127.0.0.1:8080`，也能通过多 Profile 切换直接管理远程 Linux 服务器上的录制机，无需 SSH 登录或开浏览器。
3. **复用现有代码与协议，服务端近乎零改动**：后端已提供 38+ REST 接口与 13 类 WebSocket 实时推送，且 `ucli` 与 `uploader` 同属 `module upload`，可直接 `import "upload/internal/cryptox"`、`import "upload/internal/config"` 等内部包，实现类型与加密逻辑**单一真相来源**。
4. **兼顾「效率脚本」与「可视化监控」两种使用习惯**：
   - **子命令模式（Scriptable CLI）**：类似 `kubectl` / `gh` / `docker`，一条命令即查即改，彩色表格呈现，支持 `--json` 管道输出与 Shell 自动补全。
   - **全屏交互仪表盘模式（Interactive TUI）**：直接输入 `ucli` 或 `ucli tui` 进入类似 `k9s` / `lazygit` / `btop` 的彩色全屏终端控制台，完整复刻网页版 9 大功能页签与 `Ctrl+K` 快捷命令面板。

> **可选扩展（单机一体模式）**：如果希望不单独启服务、打开一个命令行就既录制又看界面，可在后期给 `cmd/uploader` 加 `-tui` 参数——将 `logx.Interceptor` 的标准输出重定向到日志文件（防止日志冲花 TUI 画面），再在主进程内嵌拉起同一个 `internal/cli/tui` 界面连接 `127.0.0.1:<port>`。

### 1.2 系统拓扑图

```mermaid
flowchart LR
    subgraph Client["cmd/ucli（纯 Go 静态单文件 CGO_ENABLED=0）"]
        Cobra["Cobra 子命令引擎<br/>ucli status / live / upload / logs ..."]
        TUI["Bubble Tea 全屏 TUI<br/>9 大页签 + Ctrl+K + Huh 表单"]
        Theme["Lip Gloss 色彩主题引擎<br/>TrueColor / 256色 / 暗亮自适应 / --ascii"]
        SDK["internal/cli/client<br/>RSA+AES 隧道 / Bearer 鉴权 / WS 重连"]
        Prof["Profile 管理<br/>~/.config/ucli/profiles.json (0600)"]
    end

    subgraph Server["cmd/uploader（后台常驻守护进程）"]
        Auth["internal/auth<br/>Bearer 30天会话 + 防爆破"]
        Crypto["internal/cryptox<br/>RSA-2048 OAEP + AES-256-GCM"]
        HTTP["api/http + builtin_api<br/>REST /api/v1/*"]
        WS["internal/ws.Hub<br/>/ws/live 实时推送"]
        Core["录制 / 上传 / 高光 / 姿态门引擎"]
    end

    Cobra --> SDK
    TUI --> SDK
    Cobra --> Theme
    TUI --> Theme
    SDK <--> Prof
    SDK -- "HTTPS/HTTP + X-Session-Id + Bearer" --> Auth
    Auth --> Crypto --> HTTP --> Core
    SDK -- "WSS/WS 加密帧 + 心跳" --> WS --> Core
```

---

## 二、Go 技术栈选型与色彩设计系统

### 2.1 依赖选型（全部纯 Go，保持 `CGO_ENABLED=0` 零依赖基因）

| 能力维度 | 推荐库 | 选型理由 |
| --- | --- | --- |
| 子命令与 Flag | `github.com/spf13/cobra` | Go CLI 事实标准；支持嵌套子命令、别名、自动帮助文档与 `bash/zsh/powershell` 自动补全（含动态补全主播名） |
| 终端色彩与排版 | `github.com/charmbracelet/lipgloss` | 支持 TrueColor / 256色 / ANSI 16色自动降级；原生支持亮/暗终端自适应 (`AdaptiveColor`)、圆角卡片边框、精准中文宽字符对齐 |
| 全屏交互 TUI | `github.com/charmbracelet/bubbletea` | Elm (MVU) 单向数据流架构，**天然契合 WebSocket 异步推送**（每条 WS 消息转成 `tea.Msg` 无锁刷新，60fps 无闪烁） |
| 常用 TUI 组件 | `github.com/charmbracelet/bubbles` | 开箱即用：`table`（列表）、`progress`（渐变进度条）、`spinner`（加载动画）、`viewport`（日志滚动）、`textinput`/`textarea`（搜索/批量添加）、`help`（快捷键栏） |
| 交互式表单弹窗 | `github.com/charmbracelet/huh` | 完美替代网页版 Modal/Drawer：单主播 12 项参数表单、系统设置编辑、多平台 Cookie 录入、高危操作二次确认 |
| WebSocket 客户端 | `github.com/gorilla/websocket` | **仓库 `go.mod` 已有依赖**，零额外引入 |
| 无回显密码输入 | `golang.org/x/term` | 登录输密码/录 Cookie 时隐藏回显，同时用于检测终端尺寸与 TTY 状态 |
| 加解密与配置类型 | `upload/internal/cryptox`、`upload/internal/config` | 直接复用本仓库内部包，协议与字段永不漂移 |

> 为什么不选 `tview` 或仅用 `fatih/color`？
> `fatih/color` 只能做静态着色，无法实现实时仪表盘与交互表格；`tview` 偏传统 curses 风格且样式定制僵硬、中文宽字符偶有错位；**Charmbracelet 全家桶（Bubble Tea + Lip Gloss + Bubbles + Huh）**视觉现代、Windows Terminal / PowerShell / SSH / macOS 兼容性极佳，社区生态最成熟。

### 2.2 色彩规范（对齐网页版 SaaS Design Token）

直接沿用 `web/index.html` 的克制专业色板，通过 `lipgloss.AdaptiveColor` 同时兼容深色与浅色终端：

| 语义令牌 | 深色终端 Hex | 浅色终端 Hex | 终端使用场景 |
| --- | --- | --- | --- |
| `Primary`（品牌蓝） | `#4096FF` | `#1677FF` | 当前选中页签、高亮表头、链接、主按钮、活动边框 |
| `Success`（状态绿） | `#22C55E` | `#16A34A` | 运行中、上传成功、Cookie 健康 `ok`、WS 已连接、高光产出 |
| `Warning`（警示橙） | `#F59E0B` | `#D97706` | 重连/缓冲/花屏重录、Cookie `suspect`、磁盘偏低、限速警告 |
| `Danger`（危险红） | `#EF4444` | `#DC2626` | 录制中 `● REC` 脉冲点、异常报错、Cookie `invalid`、熔断告警 |
| `Accent`（图表紫） | `#A78BFA` | `#7C3AED` | 姿态语义门标记、Sparkline 柱图、上传趋势、高光阶段 |
| `Text`（主文本） | `#F4F4F5` | `#18181B` | 主播名、文件名、KPI 大数字 |
| `Muted`（次文本） | `#A1A1AA` | `#71717A` | 时间戳、房间号、副标题、未选中快捷键 |
| `Border`（轻边框） | `#3F3F46` | `#E4E4E7` | 卡片边框、分割线 |

### 2.3 内置录制 16 种真实状态 → 彩色徽章映射表

对应源码 `internal/recorder/builtin_status.go`、`builtin_monitor.go`、`builtin_ffmpeg.go` 全部真实状态值：

| 后端 `status` 原值 | 终端展示样式 | 颜色语义 | 说明 |
| --- | --- | --- | --- |
| `录制中` | `● REC 录制中` | 亮红底/亮红粗体 | 已接管推流写盘，同步高亮码率与时长 |
| `截屏中` | `◉ SHOT 截屏中` | 绿色粗体 | 纯截屏模式在线 |
| `监控中` / `初始化中` / `未开播等待中` | `○ 监控中` / `○ 待播` | 蓝色 / 次文本 | 正常轮询监听 |
| `断流缓冲中` / `配置重载中` / `花屏重录中` / `假死重连中` / `切换存储中` | `⟳ 花屏重录中` 等 | 橙色 | 内部无缝重连/切盘过渡态 |
| `已暂停` | `⏸ 已暂停` | 灰色 | 人工暂停（`builtin_urls.txt` 带 `#`） |
| `非录制时段` / `已录满时长上限` / `标题已过滤` | `⊘ 时段外` / `⊘ 已过滤` | 紫色/灰色 | 命中策略跳过，非故障 |
| `检测异常等待中` / `目录创建失败` / `磁盘空间不足` | `✖ 磁盘不足` 等 | 红色粗体 | 需人工关注，同时展示 `last_error` |

### 2.4 Cookie 健康与日志色彩规范

- **Cookie 健康（`/api/v1/builtin_recorder/cookies/health`）**：
  - `ok` → 绿 `✔ 正常`
  - `suspect` → 橙 `▲ 疑似失效（连续报错）`
  - `invalid` → 红 `✖ 已失效`
  - `unknown` → 灰 `? 未检测`
- **日志流（`logx.Entry`）**：
  - `error` → 整行红标签 `[ERR]` + 亮红消息
  - `warn` → 橙标签 `[WRN]`
  - `info` → 灰时间戳 + 模块标签彩色高亮：`[BUILTIN]` 青、`[UPLOAD]` 蓝、`[HIGHLIGHT]` 紫、`[POSE-GATE]` 洋红、`[COOKIE]` 黄、`[SYSTEM]` 绿、`[SCAN]` 淡蓝。

### 2.5 终端兼容与降级策略（Windows / 管道 / 无 Emoji 字体）

1. **Windows 控制台 VT100 兼容**：程序启动时在 Windows 平台调用 `golang.org/x/sys/windows`（仓库 `go.mod` 已有 `golang.org/x/sys`）开启 `ENABLE_VIRTUAL_TERMINAL_PROCESSING`，确保老版 PowerShell 5.1 / CMD 也能正确渲染 ANSI 颜色而非打印乱码 `\x1b[31m`。
2. **管道与脚本自动去色**：检测到 `stdout` 非 TTY（如 `ucli live ls | grep 抖音`），或设置了 `NO_COLOR=1`、传入 `--no-color` / `--json` 时，自动关闭所有 ANSI 转义码并输出纯文本/纯 JSON。
3. **Emoji 宽字符防错位（强烈推荐）**：Windows 旧终端或部分等宽字体渲染 Emoji（🎥、⚡）宽度不一致容易撑歪表格，因此所有图标统一收口到 `internal/cli/theme/icons.go`，默认优先使用稳定单宽 Unicode 符号（`● ○ ◉ ⟳ ⏸ ✔ ✖ ▲ ▸ ─ │`），并提供 `--ascii` 标志降级为纯 ASCII（`* o ~ ! + -`）。

---

## 三、目录规划与模块分层

新增文件全部收敛在 `cmd/ucli/` 与 `internal/cli/`，不改动现有录制/上传核心逻辑：

```text
cmd/
  ├── uploader/                  # 现有主程序（守护进程 + Web 控制台）
  ├── hleval/                    # 现有高光评估工具
  ├── bpublish/                  # 现有 B站手动投稿 CLI
  └── ucli/                      # 【新增】彩色 CLI / TUI 客户端入口
      └── main.go                # 注入 Version/BuildTime，启动 cmd.Execute()

internal/
  └── cli/                       # 【新增】CLI/TUI 客户端业务包
      ├── profile/
      │   └── store.go           # 多服务器 Profile 管理 + Token 持久化 (~/.config/ucli/profiles.json, 0600)
      ├── client/
      │   ├── client.go          # HTTP 客户端、统一 apiResponse 解包、错误处理
      │   ├── crypto.go          # RSA-2048 OAEP + AES-256-GCM 握手、X-Session-Id 自动续签
      │   ├── ws.go              # /ws/live 订阅、加密帧收发、ping/pong 心跳、指数退避重连
      │   ├── api_system.go      # status / control / dirs / config / check-remote-path
      │   ├── api_recorder.go    # builtin_recorder/* / highlight/live / 外部 Docker / streamers
      │   ├── api_upload.go      # tasks/live / queue / history / logs / logs/download
      │   ├── api_cookie.go      # builtin_recorder/cookies(+health) / cookies
      │   └── api_pose.go        # pose_training/*
      ├── theme/
      │   ├── palette.go         # Lip Gloss 色板（对齐 web/index.html）与暗亮自适应
      │   ├── icons.go           # Unicode / --ascii 图标表
      │   ├── components.go      # 卡片、彩色表格、状态徽章、Sparkline 柱图、进度条、姿态热力条
      │   └── term_windows.go    # Windows VT100 启用（带 //go:build windows）
      ├── cmd/                   # Cobra 子命令层（支持人类彩色视图 + --json）
      │   ├── root.go            # 全局 Flags (--profile/-s/--json/--no-color/--ascii)，无参默认进 TUI
      │   ├── login.go           # login / logout / whoami
      │   ├── profile.go         # profile list / add / use / rm
      │   ├── status.go          # status（彩色总览）+ ctl start|pause|stop|rescan|relogin
      │   ├── live.go            # live ls|watch|add|pause|resume|pause-all|resume-all|probe|cut|rm|flags|config|stats
      │   ├── upload.go          # upload ls|watch|queue|retry-fail|clear-fail|clear-success
      │   ├── history.go         # history
      │   ├── highlight.go       # highlight live|watch
      │   ├── external.go        # ext status|start|stop|restart|logs|streamers
      │   ├── cookie.go          # cookie ls|set|health|ext-get|ext-set
      │   ├── pose.go            # pose summary|live|clips|clip|apply-best|auto-apply
      │   ├── logs.go            # logs [-f] [--level] [--grep] / logs export
      │   ├── config.go          # config get|set|edit|check-remote
      │   └── tui.go             # tui（显式启动全屏交互仪表盘）
      └── tui/                   # Bubble Tea 全屏交互式控制台
          ├── app.go             # 根 Model：顶栏 + 9页签路由 + 全局事件分发 + Toast 队列
          ├── keys.go            # 全局与局部快捷键定义（兼容 Vim j/k 与方向键）
          ├── cmdk.go            # Ctrl+K 全局模糊命令面板（复刻网页版 openCmdk）
          ├── forms.go           # Huh 交互表单（单主播 12 项参数 / 添加直播间 / Cookie / 系统设置）
          └── views/
              ├── overview.go    # [1] 总览仪表盘（KPI + 7日柱图 + 存储条 + 直播条）
              ├── live.go        # [2] 内置直播任务表格 + 右侧详情栏 + 批量操作
              ├── upload.go      # [3] 实时上传队列 + 彩色进度条 + 速度趋势
              ├── highlight.go   # [4] 高光判定实时队列 + 三阶段管线视图
              ├── logs.go        # [5] 彩色实时日志流 + 级别过滤 + 关键词高亮
              ├── history.go     # [6] 上传历史分页检索
              ├── cookies.go     # [7] 多平台 Cookie + 健康标色巡检
              ├── external.go    # [8] 外部 Docker 引擎控制 + 外置名单
              ├── pose.go        # [9] 姿态训练监控 + 8s窗热力时间轴 + 一键应用最优
              └── settings.go    # [0] 系统设置分节浏览与编辑 + 远端路径预检
```

---

## 四、核心技术难点与实现细节

### 难点 1：RSA-2048 OAEP + AES-256-GCM 动态混合加密隧道

本项目的服务端支持可选通信加密（`config.json` 中 `enableEncryption: true`）。一旦开启，**除 `/api/v1/sec/pubkey` 和 `/api/v1/sec/exchange` 之外，所有 REST 请求体/响应体与 WebSocket 帧都强制走加密信封**。CLI 必须完整实现与 `web/index.html:9134-9220` 完全一致的握手流程。

#### 握手与请求时序

```mermaid
sequenceDiagram
    participant CLI as ucli Client
    participant SRV as uploader Server

    CLI->>SRV: GET /api/v1/sec/pubkey
    SRV-->>CLI: {code:200, data:{pubkey:"<PKIX Base64>", enabled:true}}

    alt enabled == false
        Note over CLI: 明文模式：直接收发普通 JSON
    else enabled == true
        Note over CLI: 1. crypto/rand 生成 32 字节 aesKey<br/>2. x509.ParsePKIXPublicKey 解析公钥<br/>3. rsa.EncryptOAEP(sha256, pub, aesKey)
        CLI->>SRV: POST /api/v1/sec/exchange {"enc_key":"<Base64>"}
        SRV-->>CLI: {code:200, data:{session_id:"sess-..."}}
        Note over CLI: 缓存 (sessionID, aesKey)
    end

    CLI->>SRV: POST /api/v1/auth/login<br/>Header: X-Session-Id: sess-...<br/>Body: {"encrypted":"<AES-GCM Base64>"}
    SRV-->>CLI: {"encrypted":"<AES-GCM({code:200,data:{token,expiry}})>"}
    Note over CLI: 保存 Bearer Token 到 profiles.json (0600)<br/>绝不保存明文密码
```

#### 核心代码骨架（`internal/cli/client/crypto.go`）

直接复用本仓库的 `upload/internal/cryptox`：

```go
package client

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"

	"upload/internal/cryptox"
)

// Handshake 自动探测服务端是否开启加密；若开启则完成 RSA-OAEP 换钥并缓存 sessionID + aesKey。
func (c *Client) Handshake(ctx context.Context) error {
	c.secMu.Lock()
	defer c.secMu.Unlock()

	var pubResp struct {
		Code int `json:"code"`
		Data struct {
			PubKey  string `json:"pubkey"`
			Enabled bool   `json:"enabled"`
		} `json:"data"`
	}
	if err := c.doPlainJSON(ctx, http.MethodGet, "/api/v1/sec/pubkey", nil, &pubResp); err != nil {
		return fmt.Errorf("获取服务端公钥失败: %w", err)
	}
	c.encEnabled = pubResp.Data.Enabled
	if !c.encEnabled {
		c.sessionID = ""
		c.aesKey = nil
		return nil
	}

	der, err := base64.StdEncoding.DecodeString(pubResp.Data.PubKey)
	if err != nil {
		return fmt.Errorf("解码公钥 Base64 失败: %w", err)
	}
	pubAny, err := x509.ParsePKIXPublicKey(der)
	if err != nil {
		return fmt.Errorf("解析 PKIX 公钥失败: %w", err)
	}
	rsaPub, ok := pubAny.(*rsa.PublicKey)
	if !ok {
		return fmt.Errorf("服务端公钥非 RSA 类型")
	}

	aesKey := make([]byte, 32)
	if _, err := rand.Read(aesKey); err != nil {
		return fmt.Errorf("生成 AES-256 密钥失败: %w", err)
	}
	wrapped, err := rsa.EncryptOAEP(sha256.New(), rand.Reader, rsaPub, aesKey, nil)
	if err != nil {
		return fmt.Errorf("RSA-OAEP 加密失败: %w", err)
	}

	var exResp struct {
		Code int `json:"code"`
		Data struct {
			SessionID string `json:"session_id"`
		} `json:"data"`
	}
	body := map[string]string{"enc_key": base64.StdEncoding.EncodeToString(wrapped)}
	if err := c.doPlainJSON(ctx, http.MethodPost, "/api/v1/sec/exchange", body, &exResp); err != nil {
		return fmt.Errorf("交换会话密钥失败: %w", err)
	}
	c.sessionID = exResp.Data.SessionID
	c.aesKey = aesKey
	return nil
}
```

#### 必须处理的 4 个认证与加密细节

1. **会话失效透明重协商**：服务端 `sessionKeys` 存内存且 TTL 为 24 小时（`api/http/handlers.go:84`），服务端重启或过 24 小时后返回 `HTTP 401` + `"Session Invalid"`。`Client.Do()` 检测到 `"Session Invalid"` 时，应自动重新调用 `Handshake()` 并重试一次原请求，做到用户无感知。
2. **区分「加密会话失效」与「登录 Token 失效」**：
   - `"Session Invalid"` → 重做 RSA 换钥即可；
   - `"未认证：请先登录"` → Bearer Token 已失效或服务端改了密码（`internal/auth/session.go` 的凭据指纹校验已踢出旧会话），提示用户执行 `ucli login`。
3. **日志导出接口的特殊密文格式**：`GET /api/v1/logs/download` 在开启加密时直接返回裸 Base64 密文字符串（见 `api/http/handlers.go:704-705`），**不是** `{"encrypted":"..."}` JSON 信封！客户端下载日志时需直接拿响应体字节调 `cryptox.Decrypt(string(body), c.aesKey)`。
4. **防密码泄露**：`ucli login` 交互式读密码使用 `term.ReadPassword(int(os.Stdin.Fd()))`；若触发服务端 10 次失败 5 分钟锁定（HTTP `429`），直接用红色高亮展示服务端返回的解锁时间。本地凭据文件 `~/.config/ucli/profiles.json` 严格以 `0600` 权限原子写入，仅存 `server_url`、`token`、`expiry`。

---

### 难点 2：WebSocket `/ws/live` 加密信道与 Bubble Tea 事件驱动

服务端每 2 秒推送一次全局状态，并在录制/上传/日志变化时实时广播（`api/http/server.go:417-459`、`internal/ws/hub.go`）。

#### 连接与心跳约定

- **URL**：`ws(s)://<host>/ws/live?token=<bearer>&session_id=<sessionID>`（明文模式下可省略 `session_id`）。
- **收包解包**：若 `encEnabled == true`，每帧先解析 `cryptox.Envelope{"encrypted":"..."}`，用 `cryptox.Decrypt` 解出明文后再反序列化为 `ws.Message{Type, Payload}`。
- **心跳保活**：每 20 秒发送 `{"type":"ping","payload":<unixMs>}`（加密模式同样先经 `cryptox.Encrypt` 包进信封），收到 `pong` 记录 RTT 延迟显示在 TUI 顶栏（如 `● WS 12ms`）。
- **断线重连**：读协程报错后按 `1s → 2s → 4s → 8s → 15s → 30s` 指数退避自动重连；重连前先做一次 `Handshake()` 防止服务端重启导致旧 `session_id` 拒连。

#### 全部 14 种 WebSocket 事件对照表（精确核对源码）

| `msg.type` | 触发来源 | 关键 Payload 字段 | CLI / TUI 消费方式 |
| --- | --- | --- | --- |
| `systemStatus` | 每 2s 广播 | `running`, `tokenValid`, `workers`, `dirs[]`, `dynamicInterval`, `nextScanTime`, `rate`, `dayRate`, `nightRate`, `uptime`, `diskFree`, `ffmpegMem` | 刷新顶栏与总览 KPI、目录占用进度条 |
| `queueStatus` | 每 2s 广播 | `waiting`, `uploading`, `success`, `failed`, `retrying` | 刷新上传队列五维统计与成功率 |
| `trafficMetrics` | 每 2s 广播 | `speed` (bytes/s), `time` (ms) | 推入 30 点环形缓冲，绘制实时上传速度 Sparkline |
| `statsTrend` | 每 2s 广播（10s 刷新缓存） | `trend[{date,size,count}]`, `rank[{name,size}]` | 总览页 7 日上传柱状图 + 主播 Top 5 排行 |
| `builtinTasks` | 每 2s + 变更 500ms 防抖 | `[]recorder.BuiltinTaskStatus` | 直播任务主表、在线计数、单主播详情抽屉 |
| `uploadProgress` | 上传读写实时推送 | `id`, `filename`, `path`, `size`, `uploaded`, `speed`, `status`, `startTime` | 上传队列页实时进度条与 ETA 预估 |
| `taskDone` | 单文件上传结束 | `id`, `status` (`success`/`fail`), `size`, `error` | 弹出 Toast 提示；若停留在历史页自动刷新列表 |
| `newLog` | 日志产生即推 | `time`, `level`, `message`, `error` | 日志页实时滚动追加、`ucli logs -f` 实时输出 |
| `recorderStatus` | 每 2s（10s 缓存） | 字符串（如 `running`/`exited`/`未配置`） | 外部 Docker 引擎页状态徽章 |
| `activeStreamers` | 每 2s（10s 缓存） | `[]string` | 外部引擎活跃录制主播高亮 |
| `streamersData` | 每 2s + 修改即推 | `[]Streamer{url,name,active}` | 外部 `URL_config.ini` 名单刷新 |
| `scanStarted` | 扫描开始 | `time`, `dirs`, `interval`, `workers`, `trigger` | 顶栏显示 Spinner `扫描中...` |
| `scanFinished` | 扫描结束 | `time`, `added` | 停止 Spinner，发现新文件时弹绿色提示 |
| `systemAlert` | 熔断/目录异常/存储溢出 | `level`, `title`, `message`, `time` | 顶部醒目告警横幅 + 可选终端响铃 `\a` |

#### Bubble Tea 桥接模式

```go
// 把 WS 读循环的 channel 包装成 Bubble Tea 命令，天然免锁融入 Elm Update 循环
type WSEventMsg struct {
    Type    string
    Payload json.RawMessage
}
type WSStateMsg struct {
    Connected bool
    RTT       time.Duration
    Err       error
}

func waitWSEvent(ch <-chan WSEventMsg) tea.Cmd {
    return func() tea.Msg {
        ev, ok := <-ch
        if !ok {
            return WSStateMsg{Connected: false}
        }
        return ev
    }
}
```

---

### 难点 3：配置局部修改防误删陷阱（必读！）

源码审计发现两处**极易踩坑的配置覆盖逻辑**，CLI 必须从客户端侧做好防护：

1. **`PUT /api/v1/config` 是整包替换**（`api/http/handlers.go:298-338`）
   - 服务端只自动回填 `DashboardUser`、`DashboardPass`、`Builtin.HighlightPoseGate` 和 `Bilibili` 四个字段；**其余字段（如 `dirs`、`remotePass`、`wechatToken`、`telegramToken`、`mailAuthCode`）若提交空值会被直接覆盖清空！**
   - **正确实现**：任何局部设置命令（如 `ucli config set workers 5`）都必须严格执行 **Read-Modify-Write（先 `GET /api/v1/config` → 仅修改目标字段 → 再 `PUT /api/v1/config`）**。
2. **`POST /api/v1/builtin_recorder/config` 的零值与热重启语义**（`internal/recorder/builtin_api.go:36-148`）
   - 同样应先 `GET /api/v1/builtin_recorder/config` 合并修改后再 `POST`。
   - 特别注意 `highlight_exit_ratio` 与 `highlight_min_ac1` 传 `0` 代表「显式关闭」，而 `highlight_threshold` 传 `0` 代表「未提交保持原值」；`save_path_fallbacks` 传 `nil` 保持原值、传空数组 `[]` 清空备选目录。
   - 修改 `video_watermark_enable` 会触发服务端调用 `RestartActiveRecordings()` 主动重开正在录制的会话——CLI 应在提交前给用户黄色提示「切换视频烧录水印将无缝重开当前录制会话，是否继续？」。

---

### 难点 4：后端 2 个「REST 缺口」与零改动兜底方案

对 `api/http/router.go` 和 `internal/recorder/builtin_init.go` 逐行核对后，发现 **95% 的能力已有现成 REST 接口**，仅有两处数据在当前版本只走 WS 推送：

| 缺口数据 | 当前获取方式 | 推荐优化（服务端加 4~6 行代码） | 兼容旧版服务端兜底方案 |
| --- | --- | --- | --- |
| 内置直播任务列表 (`builtinTasks`) | 仅 WS 每 2s 推送 | 在 `builtin_init.go` 新增 `GET /api/v1/builtin_recorder/tasks`，返回 `GetBuiltinRecorderTasks()` | 客户端先请求该接口；若返回 `404`，自动短连 `/ws/live` 收到首帧 `builtinTasks` 即关闭连接（耗时 ≤2s） |
| 7 日上传趋势与排行 (`statsTrend`) | 仅 WS 每 2s 推送 | 在 `api/http/router.go` 新增 `GET /api/v1/stats/trend`，返回 `buildStatsTrendData()` | 同上，遇 `404` 自动回落到 WS 首帧拉取 |

> 通过「优先 REST + 404 自动回退 WS 首帧」，**即使完全不改服务端代码，CLI 也能 100% 跑通所有功能**；补上这两个轻量 GET 接口后，子命令 `ucli live ls` 和 `ucli status` 的响应时间能从 ~1.5s 直接降到 **< 30ms**。

---

### 难点 5：网页版图片/可视化组件在终端的优雅呈现

网页版中有 3 处强依赖图片或 Canvas 图表的区域，在终端中不要生硬丢弃，采用**高信息密度文本可视化**替代：

1. **直播间头像/封面图** → 平台彩色徽章（抖音粉/白、B站蓝、快手橙、Twitch 紫、SOOP 青）+ 状态灯 `● REC`；扩展可选 `--open` 用系统浏览器打开直播间原链接。
2. **高光判定实时队列传送带** → 结构化三段管线进度条：
   ```text
   正在分析 [2/2 Workers]:
   ▸ 小鹿跳舞_2026-12-12_21-00.ts   [ probe ✔ ▸ gate ⟳ 48s ▸ cut ○ ]
   待分析队列 (积压 5 片，优先认领 2 片):
   ★ [认领] 桃子_2026-12-12_20-30.ts (等待 12m)
   •        米粒_2026-12-12_20-45.ts (等待 8m)
   ```
3. **姿态训练帧图与 8 秒窗时间线** → **彩色字符时间轴热力条**（直接基于 `/api/v1/pose_training/clip` 返回的 `windows[]` 与 `spans[]`）：
   - `dance` → 绿块 `█`、`closeup` → 橙块 `▓`、`none` → 灰块 `░`、`other` → 蓝块 `▒`
   - 一眼看出整条切片的舞蹈段分布，下方附带每 8 秒窗的 `det / vis / face / ext` 数值表；如确实想看原帧图，支持 `ucli pose thumb <clip> --idx 12 --open` 下载 JPEG 并调用系统看图器（进阶支持 Kitty / Sixel 协议终端内直出）。

---

## 五、网页版 → CLI 全量功能对照与完整命令手册

覆盖 `web/index.html` 全部 **9 大页签 + 命令面板 + 鉴权**：

### 5.1 认证与多实例 Profile

| 功能 | 后端接口 | CLI 子命令与用法示例 |
| --- | --- | --- |
| 登录（交互无回显密码） | `POST /api/v1/auth/login` | `ucli login -s http://127.0.0.1:8080 -u admin` |
| 退出登录（吊销令牌） | `POST /api/v1/auth/logout` | `ucli logout` |
| 多服务器切换 | 本地 `~/.config/ucli/profiles.json` | `ucli profile add prod https://rec.example.com`<br/>`ucli profile use prod`<br/>`ucli -p local status` |

### 5.2 工作台总览与系统控制（对应网页「总览」）

| 功能 | 后端接口 | CLI 子命令与用法示例 |
| --- | --- | --- |
| 总览仪表盘（KPI/目录/限速/趋势） | `GET /api/v1/status` + `GET /api/v1/tasks/queue` + `statsTrend` | `ucli status` / `ucli status --watch` / `ucli status --json` |
| 目录扫描状态明细 | `GET /api/v1/dirs/status` | `ucli dirs` |
| 启动/暂停/停止上传扫描 | `POST /api/v1/control/start\|pause\|stop` | `ucli ctl start` / `ucli ctl pause` / `ucli ctl stop` |
| 立即触发深度重新扫描 | `POST /api/v1/control/rescan` | `ucli ctl rescan` |
| 刷新 OpenList 远端授权 | `POST /api/v1/control/relogin` | `ucli ctl relogin` |

### 5.3 内置直播任务（对应网页「直播任务」——核心高频模块）

> **模糊匹配体验优化**：所有接收 `<target>` 的子命令同时支持 **主播名模糊匹配**（如 `旺仔`）、**房间号**（`123456`）或 **`Platform_RoomID`**（`Douyin_123456`）。命中唯一目标直接执行；命中多个时弹出 Huh 选择列表让用户点选。

| 功能 | 后端接口 | CLI 子命令与用法示例 |
| --- | --- | --- |
| 查看全部直播任务 | `builtinTasks` (REST/WS) | `ucli live ls`（支持 `--status live\|paused\|error`、`-P douyin`、`-o wide`、`-w` 实时刷新） |
| 添加单条/多条直播间 | `POST /api/v1/builtin_recorder/add` | `ucli live add "https://v.douyin.com/xxxx/" --name 旺仔`<br/>`ucli live add -f urls.txt`（批量导入，自动识别抖音/B站短链） |
| 暂停 / 恢复单个主播 | `POST /api/v1/builtin_recorder/control` | `ucli live pause 旺仔` / `ucli live resume 旺仔` |
| 全部暂停 / 全部恢复 | `POST /api/v1/builtin_recorder/control_all` | `ucli live pause-all`（带二次确认，`-y` 跳过）<br/>`ucli live resume-all` |
| 立即探测开播 | `action: "probe_now"` | `ucli live probe 旺仔` |
| 录制中手动无缝切段 | `action: "cut_now"` | `ucli live cut 旺仔` |
| 删除直播任务 | `action: "delete"` | `ucli live rm 旺仔`（默认确认，`-y` 跳过） |
| 查看/修改单主播 12 项参数 | `action: "set_flags"` | **交互表单模式**：`ucli live flags 旺仔`（弹出 Huh 表单）<br/>**命令行直改模式**：见下表 |
| 查看/修改内置引擎全局设置 | `GET/POST /api/v1/builtin_recorder/config` | `ucli live config get`<br/>`ucli live config set --quality uhd --segment-time 60 --flaw-enable true --flaw-action restart`<br/>`ucli live config edit`（交互表单） |
| 录制体积与近 14 天统计 | `GET /api/v1/builtin_recorder/stats` | `ucli live stats`（彩色 ASCII 柱图 + 主播占用 Top 10） |

#### 单主播 `ucli live flags <target>` 全部 12 项参数对照（对应 `internal/recorder/builtin_api.go:341-412`）

| CLI Flag | JSON 字段 | 可选值与语义转换 | 热生效说明 |
| --- | --- | --- | --- |
| `--record` | `record` | `true\|false` | 变化时重开会话 |
| `--screenshot` | `screenshot` | `true\|false` | 变化时重开会话 |
| `--shot-interval` | `shot_interval` | 秒数，`0` = 跟随全局 | 热生效不断流 |
| `--watermark` | `watermark` | `follow`(0) / `on`(1) / `off`(2) | 变化时无退避重开 |
| `--quality` | `quality` | `""`(跟随全局) / `uhd` / `hd` / `sd` | 变化时无退避重开 |
| `--max-duration` | `max_duration` | 分钟，`0` = 不限制 | 热生效不断流 |
| `--segment-time` | `segment_time` | 分钟，`0` = 跟随全局 | 变化时无退避重开 |
| `--window` | `window` | `"HH:MM-HH:MM"`（支持跨午夜），`""` 清空 | 热生效不断流 |
| `--highlight` | `highlight` | `follow`(0) / `on`(1) / `off`(2) | 离线后处理热生效 |
| `--highlight-only` | `highlight_only` | `follow`(0) / `on`(1,只传高光) / `off`(2,全传) | 上传策略热生效 |
| `--title-block` | `title_block` | 逗号/竖线分隔关键词，`""` 清空 | 热生效不断流 |
| `--danmaku` | `danmaku` | `follow`(0) / `on`(1) / `off`(2) | 变化时无退避重开 |

示例：
```bash
# 一条命令为指定主播开启超清、60分钟切片、仅夜间录制、开启高光+弹幕、过滤带货场次
ucli live flags 旺仔 --quality uhd --segment-time 60 --window 20:00-02:00 \
  --highlight on --highlight-only on --danmaku on --title-block "带货,回放,挂机"
```

### 5.4 高光判定队列（对应网页内置引擎内嵌「高光判定实时队列」）

| 功能 | 后端接口 | CLI 子命令与用法示例 |
| --- | --- | --- |
| 高光分析实时队列与今日统计 | `GET /api/v1/highlight/live` | `ucli highlight live` / `ucli highlight live -w` |
| 查看/下载高光源片缩略图 | `GET /api/v1/highlight/thumb?clip=` | `ucli highlight thumb <clip> -o thumb.jpg --open` |

### 5.5 上传队列与上传历史（对应网页「上传队列」「上传历史」）

| 功能 | 后端接口 | CLI 子命令与用法示例 |
| --- | --- | --- |
| 实时上传任务与队列计数 | `GET /api/v1/tasks/live` + `/tasks/queue` | `ucli upload ls` / `ucli upload ls -w`（彩色实时进度条） |
| 重试失败任务队列 | `POST /api/v1/control/retry-fail-queue` | `ucli upload retry-fail` |
| 清空失败 / 成功队列 | `POST /api/v1/control/clear-fail\|success-queue` | `ucli upload clear-fail` / `ucli upload clear-success` |
| 上传历史检索分页 | `GET /api/v1/tasks/history?page=&limit=&status=&filename=` | `ucli history --status failed --name 抖音 --page 1 --limit 30` |

### 5.6 外部 Docker 引擎与主播名单（对应网页「外部引擎」）

| 功能 | 后端接口 | CLI 子命令与用法示例 |
| --- | --- | --- |
| 容器状态与活跃主播 | `GET /api/v1/recorder/status` + `/streamers/active` | `ucli ext status` |
| 容器启停与重启 | `POST /api/v1/recorder/control?action=start\|stop\|restart` | `ucli ext start` / `ucli ext stop` / `ucli ext restart`（注意传 Query 参数！） |
| 查看外置容器日志 | `GET /api/v1/recorder/logs` | `ucli ext logs` |
| 外置名单增删改查 | `GET/PUT/POST /api/v1/streamers` | `ucli ext streamers ls`<br/>`ucli ext streamers add <url> --name <名>`<br/>`ucli ext streamers toggle <关键词>`<br/>`ucli ext streamers rm <关键词>` |

### 5.7 引擎凭证与健康巡检（对应网页「引擎凭证」）

| 功能 | 后端接口 | CLI 子命令与用法示例 |
| --- | --- | --- |
| 查看 Cookie 健康状态 | `GET /api/v1/builtin_recorder/cookies/health` | `ucli cookie health`（红/黄/绿标色展示失效原因与检测时间） |
| 查看内置五平台 Cookie（默认脱敏） | `GET /api/v1/builtin_recorder/cookies` | `ucli cookie ls`（默认前后脱敏 `ttwid=1%7C...9a2b`，加 `--reveal` 显示原文） |
| 更新指定平台 Cookie | `POST /api/v1/builtin_recorder/cookies` | `ucli cookie set douyin`（交互式粘贴防命令行历史泄露，或 `--from-file ck.txt`；内部先 GET 合并其余平台再 POST） |
| 外置 `config.ini` Cookie 与路径 | `GET/PUT /api/v1/cookies` | `ucli cookie ext-get` / `ucli cookie ext-set --douyin-file ... --save-path ...` |

### 5.8 姿态训练监控（对应网页「姿态训练」）

| 功能 | 后端接口 | CLI 子命令与用法示例 |
| --- | --- | --- |
| 训练进度总览与 TOP10 重定标表 | `GET /api/v1/pose_training/summary` | `ucli pose summary` |
| 实时入池过程与队列 | `GET /api/v1/pose_training/live` | `ucli pose live` / `ucli pose live -w` |
| 片池分页检索 | `GET /api/v1/pose_training/clips?offset=&limit=&q=` | `ucli pose clips -q 旺仔 --limit 20` |
| 单片 8s 窗特征时间线 | `GET /api/v1/pose_training/clip?clip=` | `ucli pose clip <clip名>`（渲染彩色热力时间轴 + 指标表） |
| 一键应用重定标最优三阈值 | `POST /api/v1/pose_training/apply_best` | `ucli pose apply-best`（先展示当前值 vs 最优值 Diff，确认后提交） |
| 自动应用开关 | `POST /api/v1/pose_training/auto_apply` | `ucli pose auto-apply on\|off` |

### 5.9 运行日志与系统设置（对应网页「运行日志」「上传与引擎设置」）

| 功能 | 后端接口 | CLI 子命令与用法示例 |
| --- | --- | --- |
| 历史日志分页过滤 | `GET /api/v1/logs?page=&limit=&level=&keyword=` | `ucli logs --level error --grep OpenList -n 100` |
| 实时日志流（类 `tail -f`） | WS `newLog` + 初始拉取尾部 50 条 | `ucli logs -f --level warn --grep BUILTIN` |
| 导出日志到本地文件 | `GET /api/v1/logs/download`（兼容裸密文解密） | `ucli logs export -o ./app.log --limit 2000 --level error` |
| 查看系统配置（脱敏敏感项） | `GET /api/v1/config` | `ucli config get` / `ucli config get --json` |
| 修改单项/交互编辑系统配置 | `GET` → 合并 → `PUT /api/v1/config` | `ucli config set workers 5`<br/>`ucli config set remoteBasePath /百度网盘`<br/>`ucli config edit`（分节交互表单） |
| OpenList 远端根目录连通性预检 | `POST /api/v1/config/check-remote-path` | `ucli config check-remote --remote-base /百度网盘`（彩色输出登录状态、目录存在性、安全前缀） |

---

## 六、全屏交互式 TUI 界面原型与快捷键设计

运行 `ucli`（无子命令）或 `ucli tui` 即进入全屏彩色控制台。界面采用**三段固定壳层**（顶栏状态条 + 主工作区 + 底栏快捷键/告警条），支持任意终端窗口缩放（`tea.WindowSizeMsg` 响应式布局，宽屏自动双栏、窄屏自动单栏）。

### 6.1 界面原型 1：直播任务主屏（`[2] 直播任务`）

```text
╭─ Go Auto Uploader CLI ── ● WS 14ms ── ▶ 运行中 ── 限速 20MB/s ── 磁盘剩 128.4GB ── [prod] ─╮
│ [1]总览  [2]直播任务*  [3]上传队列  [4]高光(3)  [5]日志  [6]历史  [7]凭证!  [8]外置  [9]姿态  [0]设置 │
├─ 筛选: / 全部(18) | 录制中(3) | 监控中(12) | 暂停(2) | 异常(1) ─────────────────────────────┤
│ 平台    主播名称        状态            码率      时长       体积     开关标记      标题/错误 │
│ ──────────────────────────────────────────────────────────────────────────────────────────── │
│▸[抖音]  爱喝旺仔        ● REC 录制中    4.8 Mbps  01h24m12s  2.61 GB  录 截 高 弹   今晚热舞专场 │
│ [抖音]  小桃子          ● REC 录制中    3.9 Mbps  00h42m05s  1.18 GB  录 截 水      聊天唱歌互动 │
│ [B站]   星野            ● REC 录制中    6.1 Mbps  02h05m41s  5.42 GB  录 截 只高    【原画】舞见 │
│ [快手]  阿九            ○ 未开播等待中  -         -          420 MB   录 截         -         │
│ [抖音]  米粒            ⟳ 花屏重录中    -         -          890 MB   录 截         花屏#1    │
│ [Twitch]sakura_live     ✖ 检测异常等待  -         -          0 B      录 截         proxy err │
│ [抖音]  旧房间          ⏸ 已暂停        -         -          12.4 GB  录 截         -         │
├─ 选中详情: 爱喝旺仔 (Douyin / 728394812) ───────────────────────────────────────────────────┤
│ 画质: uhd(覆盖) │ 切片: 60m │ 时段: 20:00-02:00 │ 水印: 跟随 │ 高光: 强制开(只传高光) │ 弹幕: 1,428条 │
╰─ [a]添加 [Space]暂停/恢复 [e]参数抽屉 [c]切段 [p]探测 [d]删除 [/]搜索 [Ctrl+K]命令 [q]退出 ─╯
```

> 注意顶部标签栏中的 **`[4]高光(3)`**（动态积压角标）与 **`[7]凭证!`**（当任一平台 Cookie 健康异常时自动标红提示，一眼防漏录！）。

### 6.2 界面原型 2：总览仪表盘（`[1] 总览`）

```text
╭─ 运行概览 ──────────────╮ ╭─ 录制状态 ──────────────╮ ╭─ 上传队列 ──────────────╮ ╭─ 存储与负载 ────────────╮
│ 状态: ● 运行中 (14d 3h) │ │ 活跃录制: 3 / 18 主播   │ │ 上传中: 2  等待: 4      │ │ 磁盘余量: 128.4 GB      │
│ 速率: 18.4 / 20 MB/s    │ │ 高光积压: 3 片 (门:开)  │ │ 今日完成: 47 (97.9%)    │ │ FFmpeg内存: 312 MB      │
│ 下次扫描: 04m 18s 后    │ │ Cookie: 4正常 1失效!    │ │ 失败: 1    重试: 0      │ │ OpenList: ● 已授权      │
╰─────────────────────────╯ ╰─────────────────────────╯ ╰─────────────────────────╯ ╰─────────────────────────╯

╭─ 近 7 日上传趋势 (GB) ───────────────────────╮ ╭─ 监控目录与远端归档 ───────────────────────────────────╮
│ 42G │             ██                         │ │ /downloads         [██████████████░░░░░░] 72%  142.3 GB │
│ 28G │       ██    ██    ██                   │ │ /mnt/disk2/rec     [████░░░░░░░░░░░░░░░░] 21%   38.1 GB │
│ 14G │ ██    ██ ██ ██ ██ ██ ██                │ │                                                        │
│     └─────────────────────────               │ │ Top 主播上传排行:                                      │
│      12-06 07 08 09 10 11 12                 │ │ 1. 爱喝旺仔  ████████████ 48.2 GB                      │
│                                              │ │ 2. 星野      █████████    35.6 GB                      │
│ 实时网速: ▁▂▃▅▆▇▆▅▆▇█▇▆ (18.4 MB/s)          │ │ 3. 小桃子    ██████       21.4 GB                      │
╰──────────────────────────────────────────────╯ ╰────────────────────────────────────────────────────────╯
```

### 6.3 界面原型 3：`Ctrl+K` 全局命令面板（复刻网页版 `openCmdk`）

```text
                    ╭─ 快捷命令面板 (Ctrl+K) ──────────────────────────╮
                    │ > 旺仔█                                          │
                    ├──────────────────────────────────────────────────┤
                    │ 直播任务                                         │
                    │ ▸ ◉ 爱喝旺仔               抖音 · ● REC 录制中   │
                    │ 快捷操作                                         │
                    │   ⟳ 立即重新扫描目录       上传引擎              │
                    │   ⏸ 暂停系统扫描上传       全局控制              │
                    │   ⤓ 导出最近 1000 条日志   系统日志              │
                    │   ⇄ 切换服务端 Profile     连接管理              │
                    ╰─ [↑/↓] 选择  [Enter] 执行  [Esc] 关闭 ───────────╯
```

### 6.4 全局与分页面快捷键表

| 作用域 | 快捷键 | 动作 |
| --- | --- | --- |
| **全局** | `1`~`9`, `0` / `Tab` / `Shift+Tab` | 切换 10 大功能视图 |
| **全局** | `Ctrl+K` | 打开全局模糊命令面板（跳页/找主播/执行快捷操作） |
| **全局** | `r` | 手动刷新当前页数据 |
| **全局** | `?` | 切换完整快捷键帮助浮层 |
| **全局** | `q` / `Ctrl+C` | 安全退出 TUI（后台录制与上传不受影响） |
| **通用列表** | `j`/`k` 或 `↑`/`↓`、`g`/`G` | 上下移动、跳首/尾行 |
| **通用列表** | `/` | 开启当前页实时关键词过滤（`Esc` 清空） |
| **直播任务** | `a` / `A` | 弹出「添加单条 / 批量粘贴多行直播间」表单 |
| **直播任务** | `Space` | 切换选中主播「暂停 / 恢复」 |
| **直播任务** | `e` / `Enter` | 打开选中主播 **12 项参数 Huh 交互配置表单** |
| **直播任务** | `c` / `p` | 手动无缝切段 (`cut_now`) / 立即探测 (`probe_now`) |
| **直播任务** | `d` | 删除选中主播（弹确认框） |
| **直播任务** | `s` | 弹出录制统计浮层（近 14 天趋势 + 主播 Top 10） |
| **直播任务** | `f` | 循环切换状态过滤器（全部 → 录制中 → 监控中 → 暂停 → 异常） |
| **上传队列** | `R` / `x` / `X` | 重试失败队列 / 清空失败队列 / 清空成功队列 |
| **运行日志** | `f` / `1`/`2`/`3`/`0` | 切换跟随滚动 / 按级别过滤 (`INFO`/`WARN`/`ERROR`/全部) |
| **运行日志** | `w` | 一键导出当前过滤日志到本地文件 |
| **姿态训练** | `Enter` / `B` / `T` | 打开单片 8s 窗彩色热力时间线 / 应用最优参数 / 切换自动应用 |
| **系统设置** | `e` / `t` | 编辑配置节 / 实时运行 OpenList 远端路径预检 |

---

## 七、「好用」的工程打磨细节（体验清单）

1. **首次运行零门槛引导**：检测到 `~/.config/ucli/profiles.json` 不存在时，自动启动 Huh 引导向导：输入服务端地址（默认 `http://127.0.0.1:8080`，若当前目录存在 `config.json` 可直接提示本机地址）→ 输账号密码 → 测通并保存令牌 → 直接进入彩色仪表盘。
2. **智能防错与防抖**：
   - 危险操作（`rm`、`pause-all`、`clear-fail`、`apply-best`）默认要求交互确认，CI/脚本环境提供 `-y/--yes` 显式跳过。
   - 修改涉及视频重编码的开关（`video_watermark_enable`）或会重开录制会话的单主播开关（`record`/`screenshot`/`quality`/`segment_time`/`watermark`/`danmaku`），提前提示影响范围。
3. **脚本友好与自动化**：
   - 所有只读命令支持 `-o table`（默认彩色表格）、`-o wide`（扩展列）、`-o json`（标准 JSON，方便接 `jq`）。
   - 规范退出码：`0` 成功、`1` 业务/参数错误、`2` 网络/连接失败、`3` 未认证/Token 过期（方便外部定时脚本捕获报警）。
4. **动态 Shell 自动补全**：
   - 通过 Cobra `ValidArgsFunction` 给 `ucli live pause/resume/cut/probe/flags/rm <TAB>` 注入动态补全：按 `Tab` 键直接补全当前在线主播名与房间号！
   - 提供 `ucli completion powershell|bash|zsh` 一键生成补全脚本。
5. **多服务器同屏/快切**：
   - `ucli -p tokyo live ls` 直接查询东京录制机，无需反复登录；TUI 内通过 `Ctrl+K` → 切换 Profile 瞬间重连另一台服务器。
6. **高分辨率终端宽表自适应**：
   - 根据 `term.GetSize()` 动态裁剪次要列（如终端宽度 `< 100` 列时自动隐藏「标题/码率/开关详情」，优先保证「平台 + 主播名 + 状态 + 时长 + 体积」完整不折行）。

---

## 八、分阶段落地开发计划与验收标准

建议按 **4 个可独立交付的里程碑** 推进，每阶段改完即编译测试，不攒大包：

### Phase 1：通信底座 + 核心高频子命令 MVP（约 1~2 天）
- **交付物**：
  - `internal/cli/profile/`（多 Profile 管理 + `0600` 令牌存储）
  - `internal/cli/client/`（HTTP + RSA-2048/AES-256-GCM 握手与自动重协商 + `/ws/live` 订阅与重连）
  - `internal/cli/theme/`（Lip Gloss 色板 + Windows VT100 + `--no-color`/`--ascii`）
  - 可选服务端微调（`GET /api/v1/builtin_recorder/tasks` 与 `GET /api/v1/stats/trend`，同时客户端内置 404 回退 WS 兼容）
  - 核心命令：`login`、`logout`、`profile`、`status`、`ctl`、`live ls|add|pause|resume|rm|cut|probe`、`logs [-f]`
- **验收标准**：
  - `enableEncryption: false` 与 `enableEncryption: true` 两种服务端模式下所有命令全部通过；
  - 服务端重启后 CLI 自动重协商 `X-Session-Id`，不报 `Session Invalid`；
  - Windows PowerShell 5.1 / Windows Terminal / Linux SSH 终端色彩与表格对齐无错乱。

### Phase 2：网页版 100% 子命令功能对齐（约 2~3 天）
- **交付物**：
  - `live flags`（12 项参数 CLI Flags + Huh 交互表单）、`live config`、`live stats`
  - `upload`（含 `-w` 实时彩色进度条）、`history`、`highlight`
  - `cookie`（含 `health` 标色与脱敏读取）、`ext`（Docker 控制 + 外置名单）
  - `pose`（含 8s 窗彩色热力时间轴 + `apply-best` Diff 确认）
  - `config`（严格 Read-Modify-Write 防覆写 + `check-remote` 预检）
  - `logs export`（兼容加密裸密文解密落盘）
  - `--json` 机器可读输出 + Shell 动态补全
- **验收标准**：
  - 网页版 9 个页签的每一项读/写能力均能通过 `ucli` 独立完成；
  - 执行 `ucli config set workers 4` 后核对 `config.json`，`dirs`、`remotePass`、`bilibili`、`highlight_pose_gate` 等字段均完整保留无丢失。

### Phase 3：全屏交互式 TUI 控制台（约 3~4 天）
- **交付物**：
  - `internal/cli/tui/` 主框架（顶栏 + 10 页签 + WS 实时驱动 + Toast 告警条）
  - 全部 9 大业务视图 + 设置视图 + `Ctrl+K` 模糊命令面板
  - Huh 表单弹窗集成（添加直播间、单主播 12 项参数编辑、Cookie 更新、配置编辑、危险操作确认）
  - 窄终端（80×24）到超宽终端（200×60）自适应布局
- **验收标准**：
  - TUI 挂机运行 1 小时以上，WS 断网重连自动恢复、内存稳定无 goroutine 泄漏；
  - 录制中主播状态、上传进度条、日志流在 2 秒内实时刷新，无闪屏与错行。

### Phase 4：自动化测试、构建脚本与文档集成（约 1~2 天）
- **测试策略**：
  - **端到端集成测试（零 Mock 漂移）**：在 `internal/cli/client/client_test.go` 中用 `httptest.NewServer` 直接挂载本仓库真实的 `httpapi.New(...)` + `recorder.Init(...)`，跑通「明文模式 + 加密模式」下的登录、换钥、Session 过期自动重连、WS 加密广播、日志加密下载、配置防覆盖全链路测试。
  - **渲染快照测试**：对核心表格、16 种状态徽章、8s 窗热力条、`--no-color` / `--ascii` 编写单测，确保中文宽字符不溢出。
- **构建与发布集成**：
  - 更新 `build.bat` / `build.sh` 与 GitHub Actions Release 矩阵，同步产出 `ucli`（`CGO_ENABLED=0 go build -ldflags "-s -w ..." -o ucli ./cmd/ucli`），单文件体积约 8~12 MB，开箱即用。

---

## 九、开发前快速检查清单（Checklist）

- [ ] 新增外部依赖仅限纯 Go 库（`cobra`、`bubbletea`、`bubbles`、`lipgloss`、`huh`、`x/term`），确保 `CGO_ENABLED=0` 交叉编译 Windows/Linux/macOS 全绿。
- [ ] `internal/cli/client` 直接复用 `upload/internal/cryptox` 与 `upload/internal/config`，不手写第二套加解密或配置结构。
- [ ] 所有写配置接口（`/api/v1/config`、`/api/v1/builtin_recorder/config`、`/api/v1/builtin_recorder/cookies`、`/api/v1/cookies`）统一走 **先 GET 再局部合并再写回**。
- [ ] `POST /api/v1/recorder/control` 使用 Query `?action=...`，`POST /api/v1/builtin_recorder/control` 使用加密 JSON Body，切勿混用。
- [ ] `GET /api/v1/logs/download` 加密响应按裸 Base64 字符串直接解密，勿套用 `cryptox.Envelope` JSON 解析。
- [ ] 本地 Token 文件权限强制 `0600`，且不落盘明文密码；敏感配置与 Cookie 默认脱敏输出。
- [ ] 改完代码后执行 `go test ./...` 全量测试通过（含新加的 CLI 客户端与加密链路单测）。
