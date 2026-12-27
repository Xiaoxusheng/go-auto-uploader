# `ucli` 完整功能使用手册

> **`ucli`** 是 Go Auto Uploader 的独立彩色命令行 + 交互式提示符客户端（源码入口 `cmd/ucli`）。
> 它通过现有 REST API 与 `/ws/live` 远程控制后台运行的 `uploader` 守护进程，**不接管终端全屏、输出留在终端流里可自由滚屏复制，随时打开退出不影响 7×24 录制与上传**。
>
> 本文档面向日常使用，完整覆盖交互式提示符、全部极简短命令、缺参行内模糊选择、参数、配置项与脚本实战。

---

## 目录

- [1. 快速上手（30 秒跑起来）](#1-快速上手30-秒跑起来)
- [2. 全局参数、环境变量与退出码](#2-全局参数环境变量与退出码)
- [3. 交互式命令提示符（REPL，不占全屏）](#3-交互式命令提示符repl不占全屏)
- [4. 极简短命令与缺参行内交互速查](#4-极简短命令与缺参行内交互速查)
- [5. 全部子命令详细参考](#5-全部子命令详细参考)
  - [5.1 登录鉴权与多服务器 Profile](#51-登录鉴权与多服务器-profile)
  - [5.2 工作台总览与系统控制](#52-工作台总览与系统控制)
  - [5.3 内置直播录制（live / ls / pause / flags）](#53-内置直播录制live--ls--pause--flags)
  - [5.4 上传队列与历史记录](#54-上传队列与历史记录)
  - [5.5 高光切片（highlight / hl）](#55-高光切片highlight--hl)
  - [5.6 运行日志与导出（logs / log）](#56-运行日志与导出logs--log)
  - [5.7 多平台 Cookie 凭证（cookie / ck）](#57-多平台-cookie-凭证cookie--ck)
  - [5.8 外置 Docker 引擎（ext）](#58-外置-docker-引擎ext)
  - [5.9 姿态训练与重定标（pose）](#59-姿态训练与重定标pose)
  - [5.10 系统全局配置（config / cfg）](#510-系统全局配置config--cfg)
  - [5.11 Shell 自动补全与杂项](#511-shell-自动补全与杂项)
- [6. 高频实战菜谱](#6-高频实战菜谱)
- [7. 终端兼容性与常见问题排查](#7-终端兼容性与常见问题排查)

---

## 1. 快速上手（30 秒跑起来）

### 获取 / 编译二进制

- **直接使用**：从 GitHub Releases 下载对应平台的 `ucli-<os>-<arch>.tar.gz` 解压即可（纯 Go 静态单文件，零依赖）。
- **自行编译**：
  ```bash
  # Linux / macOS
  CGO_ENABLED=0 go build -trimpath -ldflags "-w -s" -o ucli ./cmd/ucli

  # Windows PowerShell
  go build -trimpath -ldflags "-w -s" -o ucli.exe ./cmd/ucli
  ```

### 第一步：登录（只需执行一次）

```bash
# 交互式无回显输入密码（推荐，密码不会进入命令历史）
ucli login -s http://127.0.0.1:8888 -u admin

# 如果不带 -s，首次运行会交互询问服务端地址与账号
ucli login
```

登录成功后，令牌会自动保存到本机 Profile 文件（权限 `0600`，不保存明文密码）：
- Linux：`~/.config/ucli/profiles.json`
- macOS：`~/Library/Application Support/ucli/profiles.json`
- Windows：`%AppData%\ucli\profiles.json`

### 第二步：开始使用

```bash
ucli                    # 不带参数：进入原生彩色交互提示符（ucli ❯），不占全屏，Tab 补全
ucli st                 # 一屏查看运行状态、队列、监控目录、近 7 日上传趋势
ucli ls -w              # 直播间实时监控列表（行内原地刷新，不进全屏，按 q 退出）
ucli pause              # 不写主播名：当前行内弹出模糊搜索列表选主播直接暂停
ucli log -f             # 实时跟踪日志（类似 tail -f）
```

---

## 2. 全局参数、环境变量与退出码

### 全局参数（所有子命令通用）

| 参数 | 短参 | 默认值 | 说明 |
| --- | --- | --- | --- |
| `--profile <name>` | `-p` | 当前默认 Profile | 临时指向另一台已登记的服务器，如 `ucli -p prod live ls` |
| `--server <url>` | `-s` | Profile 地址 | 临时指定服务端地址（如 `http://127.0.0.1:8888`） |
| `--output <fmt>` | `-o` | `table` | 输出格式：`table`（精简列）/ `wide`（扩展列）/ `json`（机器可读） |
| `--json` | — | `false` | 以 JSON 输出（等价于 `-o json`）；实时视图（`-w`/`-f`）下自动输出 NDJSON 流 |
| `--no-color` | — | `false` | 关闭彩色与所有 ANSI 转义符（管道重定向时也会自动去色） |
| `--ascii` | — | `false` | 图标与边框降级为纯 ASCII，同时剥离单元格内 Emoji（终端缺字体或表格错位时使用） |
| `--yes` | `-y` | `false` | 跳过危险操作的二次确认（脚本自动化必备） |
| `--timeout <dur>` | — | `30s` | 单次 HTTP 请求超时（如 `10s`、`2m`） |
| `--help` | `-h` | — | 查看当前命令或子命令的详细中文用法 |

### 环境变量

| 变量 | 可选值 | 说明 |
| --- | --- | --- |
| `UCLI_CONFIG_DIR` | 目录路径 | 覆盖 `profiles.json` 存放目录（多套配置隔离或测试用） |
| `UCLI_THEME` | `dark` / `light` | 强制指定深色或浅色配色方案（未设时参考 `COLORFGBG`，默认深色） |
| `NO_COLOR` | 任意非空值 | 遵循 no-color.org 规范关闭彩色输出 |
| `COLUMNS` | 整数 | Git Bash / mintty 等伪终端下手动指定终端列宽 |

### 进程退出码（方便 Shell / 监控脚本捕获）

| 退出码 | 含义 | 典型场景 |
| --- | --- | --- |
| `0` | 成功 | 正常完成，或用户在交互确认中主动取消 |
| `1` | 业务 / 参数错误 | 参数拼错、取值越界、服务端业务拒绝、回读发现设置未生效 |
| `2` | 网络 / 连接失败 | 服务端未启动、端口不通、请求超时 |
| `3` | 未认证 / 令牌过期 | 尚未登录、密码修改导致令牌失效（提示执行 `ucli login`） |

### 通信安全说明

- 服务端启用「通信加密」时，`ucli` 会自动完成 **RSA-2048 OAEP + AES-256-GCM** 密钥协商与加解密；服务端重启或中途切换明文/加密开关时自动重握手并重试，全程无感。
- WebSocket 鉴权走 `Authorization: Bearer` 与 `X-Session-Id` 请求头，令牌不会出现在 URL 查询串里。

---

## 3. 交互式命令提示符（REPL，不占全屏）

不带子命令直接运行 `ucli` 时，会停留在原生终端输出流里启动交互式提示符（类似 `redis-cli` / `claude`）：

```text
◆ ucli v2.6.0-cli  ·  127.0.0.1-8888 (http://127.0.0.1:8888)
  ● 运行中 · 录制 0/38 · 上传 4/等5138/败3 · 余 9.39 GB
  常用命令: st(总览) · ls(直播) · up(上传) · hl(高光) · log(日志) · ck(凭证) · cfg(配置) · help(全部) · Tab补全 · exit退出

ucli (127.0.0.1-8888) ❯
```

- **绝不接管全屏**：所有命令结果直接顺序印在原生终端滚动缓冲区里，可以随时鼠标划选复制任意路径/房间号/日志，往上滚动就能翻看之前的结果。
- **中文行内编辑**：完整支持 UTF-8 中文编辑、`←`/`→`、`Home`/`End`、`Ctrl+A`（行首）、`Ctrl+E`（行尾）、`Ctrl+W`（删前词）、`Ctrl+U`（清行首）、`Ctrl+K`（清行尾）、`Ctrl+L`（清屏）。
- **Tab 智能补全**：按 `Tab` 自动补全全部短命令、子命令、参数 `--flag`，以及动态补全在线主播名、服务器 Profile 名、配置键和平台名；多个候选时在提示符下方列出中文说明。
- **持久化历史**：`↑` / `↓`（或 `Ctrl+P` / `Ctrl+N`）翻阅历史命令，自动保存在配置目录 `history` 文件（最多 500 条，权限 `0600`）。
- **优雅的 `Ctrl+C`**：在输入行按 `Ctrl+C` 清空当前行不退出；运行 `log -f` / `ls -w` / `up -w` 时按 `Ctrl+C` 只中断该监控命令并安全回到 `ucli ❯ ` 提示符。
- **内置会话指令**：`help` / `?`（双列短命令速查）、`clear` / `cls`（清屏）、`use [name]`（切换服务器）、`exit` / `quit` / `q` / 空行 `Ctrl+D`（退出）。

---

## 4. 极简短命令与缺参行内交互速查

所有短命令在 **Shell 直接执行**（`ucli <cmd>`）与 **交互提示符内**（`<cmd>`）完全一致：

| 短命令 | 等价完整命令 | 缺参时的行内交互体验 |
| --- | --- | --- |
| `ucli st [-w]` | `ucli status [-w]` | 直接输出工作台总览 |
| `ucli ls [-w] [-P 平台]` | `ucli live ls` / `ucli live` | 按「录制中 → 异常 → 过渡 → 待播 → 已暂停」智能置顶排序；`-w` 实时模式支持吸顶表头 + `↑/↓` / `PgUp`/`PgDn` / `g`/`G` 滚动翻看全部主播 |
| `ucli add [url...]` | `ucli live add` | 不传地址与 `-f` 时：行内询问直播间地址与别名 |
| `ucli pause [主播...]` | `ucli live pause` | 不写主播名：当前行内弹出模糊搜索列表选主播 |
| `ucli resume [主播...]` | `ucli live resume` | 同上，行内模糊搜索选主播恢复 |
| `ucli probe [主播...]` | `ucli live probe` | 同上，行内模糊搜索选主播立即探测 |
| `ucli cut [主播...]` | `ucli live cut` | 同上，行内模糊搜索选主播无缝切段 |
| `ucli rm [主播...]` | `ucli live rm` | 同上，行内模糊搜索选主播删除（二次确认） |
| `ucli flags [主播]` | `ucli live flags` | 不写主播名先模糊选主播，再直接进 12 项参数行内表单 |
| `ucli stats` | `ucli live stats` | 直接输出累计录制占用、主播 Top10 与近 14 天趋势 |
| `ucli up [-w]` | `ucli upload [ls]` | 不带子命令直接看上传队列与进度条（`up retry-fail` 等照旧） |
| `ucli hist` | `ucli history` | 直接检索最新 30 条上传历史 |
| `ucli hl [-w]` | `ucli highlight [live]` | 不带子命令直接看高光三阶段管线与积压 |
| `ucli log [-f]` | `ucli logs [-f]` | 查看或实时跟踪彩色运行日志 |
| `ucli ck` | `ucli cookie [ls]` | 不带子命令直接脱敏查看五平台 Cookie 与健康状态；`ck set` 不写平台行内选择 |
| `ucli ext` | `ucli ext status` | 不带子命令直接看容器状态；`ext streamers toggle/rm` 缺参行内选主播 |
| `ucli pose` | `ucli pose summary` | 不带子命令直接看姿态训练池与最优重定标参数 |
| `ucli cfg` | `ucli config [get]` | 不带子命令直接脱敏查看系统配置（`cfg set` / `cfg edit` / `cfg check-remote`） |
| `ucli ctl [指令]` | `ucli ctl <action>` | 不写指令：行内选择 `start / pause / stop / rescan / relogin` |
| `ucli use [name]` | `ucli profile use` | 不写名称：行内选择要切换的服务器 Profile |

> 脚本 / 管道等非交互环境下若缺少必填参数，仍按严格模式直接报中文用法错误（退出码 `1`），不会卡住自动化任务。

---

## 5. 全部子命令详细参考

> **小提示**：所有查询类命令都支持加 `--json` 输出标准 JSON；所有实时跟踪命令（`-w` / `-f`）加 `--json` 后自动转为 **NDJSON**（每行一条 JSON），无需交互终端，可直接对接 `jq` 或脚本。

### 4.1 登录鉴权与多服务器 Profile

#### `ucli login`
登录服务端并将令牌保存至对应 Profile（不保存密码）。

```bash
ucli login -s http://127.0.0.1:8888 -u admin                  # 交互无回显输密码
ucli login -s https://rec.example.com -u admin --name prod    # 指定 Profile 名
ucli login -s http://127.0.0.1:8888 -u admin --from-file pw.txt
echo "$PASS" | ucli login -s http://127.0.0.1:8888 -u admin   # 管道传入密码
```

| 参数 | 说明 |
| --- | --- |
| `-s, --server` | 服务端地址（全局参数；首次且不传时交互询问，默认 `http://127.0.0.1:8080`） |
| `-u, --user` | 登录账号（默认 `admin`） |
| `--name` | 保存为指定 Profile 名称（留空自动按主机名生成） |
| `--from-file` | 从文件第一行读取密码（自动剥离 UTF-8 BOM 与换行） |

> 注意：如果已有当前默认 Profile，登录新服务器后不会悄悄切走当前 Profile，需显式运行 `ucli profile use <name>` 切换，防止误操作到另一台机器。

#### `ucli logout` / `ucli whoami`
```bash
ucli whoami              # 实测连通性、延迟、加密开关与令牌有效期
ucli logout              # 吊销服务端令牌并清除本机凭据
ucli -p prod logout      # 退出指定 Profile
```

#### `ucli profile`（子命令：`list`/`ls`、`add`、`use`、`rm`）
```bash
ucli profile ls                                # 列出所有服务器 Profile 与登录态
ucli profile add prod https://rec.example.com  # 登记新服务器（只存地址）
ucli profile use prod                          # 切换默认 Profile
ucli profile rm old-server                     # 删除本地 Profile（不影响服务端）
```

---

### 4.2 工作台总览与系统控制

#### `ucli status` / `ucli dirs`
```bash
ucli status              # 运行态、并发/限速、磁盘与 FFmpeg 内存、OpenList 授权、队列、目录、近 7 日趋势 + Top5
ucli status -w           # 实时行内刷新（WS 驱动，按 q 或 Ctrl+C 退出）
ucli dirs                # 监控目录扫描与上传完成度明细
```

#### `ucli ctl <action>`
系统控制指令（**仅控制目录扫描与上传，不影响内置引擎直播录制**）：

| 指令 | 作用 |
| --- | --- |
| `ucli ctl start` | 启动/恢复目录扫描与上传，并立即触发一次扫描 |
| `ucli ctl pause` | 暂停目录扫描与上传 |
| `ucli ctl stop` | 停止目录扫描与上传（与 `pause` 为同一开关，通知文案不同） |
| `ucli ctl rescan` | 立即触发深度重新扫描监控目录 |
| `ucli ctl relogin` | 重新登录 OpenList，刷新远端授权 |

---

### 4.3 内置直播录制（`live`）

所有接受 `<target>` 的子命令都支持 **3 种写法**：
1. 主播名关键字（模糊匹配）：`ucli live pause 旺仔`（命中多个时交互终端弹出列表选择）
2. 房间号：`ucli live pause 728394812`
3. `平台_房间号`（唯一精确，脚本推荐）：`ucli live pause Douyin_728394812`

#### 查看任务：`ucli live ls`（别名 `list`）
```bash
ucli live ls                                   # 全部直播任务 + 概况统计
ucli live ls -w                                # 实时行内刷新
ucli live ls --status live                     # 只看录制中（可选：live/idle/transient/paused/skipped/error，支持中文）
ucli live ls -P douyin                         # 按平台筛选（douyin/bilibili/kuaishou/twitch/soop，支持 dy/b站/ks/tw）
ucli live ls -o wide                           # 扩展列（显示标题、最近错误等完整信息）
```

#### 添加直播间：`ucli live add`
服务端自动识别平台并解析抖音/B 站短链，添加后立即开始监控；命令会用前后任务数差核实实际新增数量。
```bash
ucli live add https://live.douyin.com/728394812 --name 旺仔
ucli live add -f urls.txt                      # 批量导入（每行一个地址，可带「,主播:名称」后缀，// 开头为注释）
ucli live add https://example.com/room -P soop # 平台兜底（-P 指定平台）
```

#### 单主播 & 全局控制
```bash
ucli live pause <target>...       # 暂停监控（已暂停自动跳过）
ucli live resume <target>...      # 恢复监控
ucli live probe <target>...       # 立即探测是否开播
ucli live cut <target>...         # 录制中手动无缝切段
ucli live rm <target>...          # 删除任务（默认二次确认，不删已录文件；别名 remove）
ucli live pause-all               # 暂停全部主播监控（默认二次确认，-y 跳过）
ucli live resume-all              # 恢复全部主播监控
```

#### 单主播 12 项参数：`ucli live flags <target>`
- 不带任何 `--参数` 时：在交互终端弹出 12 项交互表单；非交互或加 `--show` 时打印当前值表。
- 提交后自动回读服务端校验实际生效值；修改带「重开会话」标记的项且该主播正在录制时，会先二次确认。

```bash
ucli live flags 旺仔 --show
ucli live flags 旺仔                                       # 交互终端内打开 12 项编辑表单
ucli live flags 旺仔 --quality uhd --segment-time 60
ucli live flags 旺仔 --window 20:00-02:00 --highlight on --highlight-only on
ucli live flags 旺仔 --record=false --screenshot           # 布尔项关掉需写 =false
ucli live flags 旺仔 --title-block "回放,带货,挂机"         # 自动归一为 回放|带货|挂机
```

**全部 12 项单主播参数：**

| 参数 | 含义 | 可选值 / 格式 | 生效方式 |
| --- | --- | --- | --- |
| `--record` | 录制视频 | `true` / `false`（关闭写 `--record=false`） | 变化重开会话 |
| `--screenshot` | 定期截图 | `true` / `false` | 变化重开会话 |
| `--shot-interval` | 截图间隔（秒） | 整数，`0` = 跟随全局 | 热生效 |
| `--watermark` | 截图水印 | `follow` / `on` / `off` | 变化重开会话 |
| `--quality` | 画质覆盖 | `follow` / `uhd` / `hd` / `sd`（支持中文） | 变化重开会话 |
| `--max-duration` | 单场最长录制（分钟） | 整数，`0` = 不限制 | 热生效 |
| `--segment-time` | 切片时长（分钟） | 整数，`0` = 跟随全局 | 变化重开会话 |
| `--window` | 录制时段 | `HH:MM-HH:MM`（支持跨午夜），空串 = 全天 | 热生效 |
| `--highlight` | 高光切片 | `follow` / `on` / `off` | 热生效 |
| `--highlight-only` | 只传高光 | `follow` / `on` / `off` | 热生效 |
| `--title-block` | 标题黑名单过滤词 | 逗号或竖线分隔，空串 = 不过滤 | 热生效 |
| `--danmaku` | 弹幕录制 | `follow` / `on` / `off` | 变化重开会话 |

#### 内置引擎全局设置：`ucli live config`（RMW 防覆盖 + 回读核对）
```bash
ucli live config get                                       # 分类查看全部内置引擎设置
ucli live config set --quality uhd --segment-time 60       # 只修改传入的项，未传项原样保留
ucli live config set --flaw-detect-enable true --flaw-detect-action restart
ucli live config edit                                      # 交互表单编辑
```

**内置引擎 6 大章节全部可配参数（`live config set`）：**

| 章节 | 参数（`--<flag>`） | 说明与约束 |
| --- | --- | --- |
| **基本** | `--quality` / `--segment-time` / `--screenshot-interval` / `--save-path` | `quality`: `uhd`/`hd`/`sd`；`check_interval` 为只读不可通过 API 修改 |
| **水印** | `--watermark-enable` / `--video-watermark-enable` / `--watermark-text` / `--watermark-format` / `--watermark-position` / `--watermark-font-size` / `--watermark-font-color` | 修改 `--video-watermark-enable` 会无缝重开**所有**正在进行的录制（无条件二次确认，`-y` 跳过）；`position`: `top-left`/`top-right`/`bottom-left`/`bottom-right` |
| **花屏检测** | `--flaw-detect-enable` / `--flaw-detect-action` / `--flaw-detect-interval` / `--flaw-detect-ratio` / `--flaw-max-restarts` | `action`: `log`/`restart`；`interval >= 10` 秒；`ratio` ∈ `(0, 1]` |
| **高光切片** | `--highlight-enable` / `--highlight-motion-weight` / `--highlight-audio-weight` / `--highlight-threshold` / `--highlight-min-duration` / `--highlight-max-duration` / `--highlight-per-clip` / `--highlight-merge-gap` / `--highlight-smooth-window` / `--highlight-exit-ratio` / `--highlight-min-ac1` / `--highlight-danmaku-weight` / `--highlight-only-upload` / `--highlight-analyze-workers` / `--highlight-claim-ttl-min` | 运动与音频权重不可同时为 `0`；`analyze-workers`: `1~4`；`exit-ratio`/`min-ac1`: `0` 或 `(0, 1)` |
| **存储** | `--save-path-fallbacks` / `--min-free-gb` / `--overseas-proxy` | `save-path-fallbacks` 逗号分隔，空串关闭；`overseas-proxy` 需 `http`/`https`/`socks5`/`socks5h` 前缀 |
| **弹幕与过滤** | `--danmaku-enable` / `--danmaku-upload` / `--title-block-keywords` | `title-block-keywords` 逗号分隔 |

#### 录制统计：`ucli live stats`
```bash
ucli live stats          # 累计录制体积、文件数、主播占用 Top10 柱图、近 14 天每日录制柱图
```

---

### 4.4 上传队列与历史记录

#### 上传队列：`ucli upload`
```bash
ucli upload ls                 # 五维队列计数 + 最近 30 分钟内任务进度
ucli upload ls -w              # WS 实时进度条与瞬时速率（等价 ucli upload watch）
ucli upload watch              # 同上
ucli upload queue              # 只看五维计数与成功率
ucli upload retry-fail         # 触发重新扫描，暂停或关闭自动上传时拒绝重试，上传成功后清理对应失败记录
ucli upload clear-fail         # 清空失败队列（默认二次确认）
ucli upload clear-success      # 清空成功计数展示（不影响远端文件与历史，默认二次确认）
```

#### 上传历史：`ucli history`
```bash
ucli history                                   # 最新 30 条上传历史
ucli history --status failed -n 50             # 按状态子串过滤（success / failed）
ucli history --name 抖音 --page 2 -n 30        # 按文件名子串搜索并翻页（单页上限 500）
```

---

### 4.5 高光切片（`highlight` / 别名 `hl`）

```bash
ucli highlight live                            # 开关、姿态门状态、各 Worker 三阶段进度、积压与最近判定
ucli highlight live -w                         # 每 4 秒轮询实时刷新（等价 ucli hl watch）
ucli hl thumb <clip>                           # 下载高光源片缩略图到 <clip>.jpg
ucli hl thumb <clip> --out ./shot.jpg --open   # 指定保存路径并调用系统默认看图器打开
```

三阶段管线图例：`[ probe ✔ ▸ gate ⟳ ▸ cut ○ ]`（`✔` 完成 / `⟳` 进行中 / `○` 待执行）。

---

### 4.6 运行日志与导出（`logs`）

```bash
ucli logs                                      # 最新 50 条运行日志（按时间正序打印）
ucli logs --level error --grep OpenList -n 100 # 按级别（info/warn/error）与正文关键词检索
ucli logs --page 2 -n 50                       # 翻阅更早日志（服务端按最新在前分页）
ucli logs -f                                   # 实时跟踪新日志（WS 驱动，按 q / Ctrl+C 退出）
ucli logs -f --level warn --grep BUILTIN       # 过滤实时日志（-f 不能与 --page 同用）
ucli logs export --out ./app.log -n 2000 --level error
```

> `ucli logs export` 在服务端启用通信加密时会自动解密裸 Base64 密文并还原明文日志落盘；`-n 0`（默认）表示导出全部可用日志。

---

### 4.7 多平台 Cookie 凭证（`cookie` / 别名 `cookies`）

> **安全约定**：默认对所有 Cookie 值做脱敏（**包含 `--json` 输出**），只有显式加 `--reveal` 才输出明文；设置 Cookie 不接受命令行明文位置参数，防止凭据落入 Shell 历史。

```bash
ucli cookie ls                                 # 查看内置五平台 Cookie（脱敏）与健康状态
ucli cookie ls --reveal                        # 查看明文 Cookie
ucli cookie health                             # 查看各平台 Cookie 健康巡检状态与原因

# 更新内置单个平台 Cookie（自动 GET 合并，不会覆盖其余 4 个平台）
ucli cookie set douyin                         # 交互无回显录入 / 或通过管道 echo "$CK" | ucli cookie set douyin
ucli cookie set bilibili --from-file ck.txt    # 从文件读取（自动去 BOM 与首尾换行）
ucli cookie set twitch --clear                 # 清空该平台 Cookie（默认二次确认）

# 外置 DouyinLiveRecorder config.ini 凭证（同样 RMW 自动保留未改项）
ucli cookie ext-get                            # 查看外置 douyin/kuaishou/sooplive（脱敏）与 liveSavePath
ucli cookie ext-get --reveal
ucli cookie ext-set --douyin-file dy.ck --save-path /data/live
ucli cookie ext-set --prompt douyin            # 无回显交互录入或管道传入
ucli cookie ext-set --clear-kuaishou           # 清空外置快手 Cookie
```

支持平台别名：`douyin`/`dy`/`抖音`、`bilibili`/`bili`/`b站`、`kuaishou`/`ks`/`快手`、`twitch`/`tw`、`soop`/`sooplive`。

---

### 4.8 外置 Docker 引擎（`ext` / 别名 `external`）

```bash
ucli ext status                                # 容器运行状态与当前活跃写入主播
ucli ext start                                 # 启动外置 DouyinLiveRecorder 容器
ucli ext stop                                  # 停止容器（默认二次确认）
ucli ext restart                               # 重启容器
ucli ext logs                                  # 拉取容器尾部日志

# 外置监控名单（URL_config.ini，全部采用 RMW 合并写回）
ucli ext streamers ls                          # 查看外置名单（带序号、状态与活跃标记）
ucli ext streamers add https://live.douyin.com/12345 --name 某某
ucli ext streamers add https://live.douyin.com/12345 --disabled   # 以 # 禁用状态添加
ucli ext streamers toggle 1                    # 按序号 / 主播名 / 地址切换启用/禁用
ucli ext streamers rm 某某                      # 从外置名单删除（默认二次确认）
```

---

### 4.9 姿态训练与重定标（`pose`）

```bash
ucli pose summary                              # 训练池计数、自动标签一致率、生产门参数、重定标最优 F1 与 TOP10 表
ucli pose live                                 # 实时入池管线状态与待处理队列
ucli pose live -w                              # 实时轮询刷新（等价 ucli pose watch）
ucli pose clips -q 旺仔 --offset 0 -n 20        # 分页检索片池（新入池在前，limit 1~100）
ucli pose clip <clip名>                        # 查看单片 8s 窗彩色热力时间轴与逐窗指标
ucli pose apply-best                           # 打印当前 → 最优 Diff，二次确认后写入生产姿态门三阈值
ucli pose auto-apply on                        # 开启连续 3 轮更优自动应用（默认二次确认）
ucli pose auto-apply off                       # 关闭自动应用
ucli pose thumb <clip名> --idx 0 --out f.jpg --open
```

**8s 窗热力时间轴图例（`ucli pose clip` 与 TUI 姿态浮层）：**
- Unicode：`█`（绿）舞蹈 `dance` · `▓`（橙）近景 `closeup` · `░`（灰）无人/无关 `none` · `▒`（紫）其他
- `--ascii`：`#` 舞蹈 · `=` 近景 · `.` 无人 · `+` 其他

---

### 4.10 系统全局配置（`config`）

> **防覆盖与安全保障**：`config set` 与 `config edit` 在原始 JSON map 上做 **Read-Modify-Write**，只改动你指定的字段，完整保留 `dirs`、`remotePass`、`bilibili`、`builtin.highlight_pose_gate` 与全部内置录制参数；提交后自动回读服务端核对是否生效。`config get` 默认对全部 13 个敏感路径脱敏（**含 `--json`**），需 `--reveal` 才显示原文。

```bash
ucli config get                                # 分类脱敏查看系统全局配置
ucli config get --reveal                       # 显示密钥与 Cookie 明文
ucli config get workers                        # 查看单个配置项（支持点路径如 builtin.highlight_source_retention_days）

# 修改配置（支持位置参数单改，或 --参数 一次改多项）
ucli config set workers 5
ucli config set remoteBasePath /百度网盘
ucli config set --workers 5 --day-rate 30 --night-rate 80 --enable-upload true
ucli config edit                               # 交互表单编辑

# OpenList 远端连通性与挂载根目录预检（不通过时退出码 1）
ucli config check-remote                       # 用当前服务端配置预检
ucli config check-remote --remote-base /百度网盘
ucli config check-remote --remote-server http://127.0.0.1:5244 --remote-user admin --remote-pass-file pass.txt --remote-base /115网盘
```

**系统全局配置 6 大章节全部字段（`config set` 支持键名或 `--<flag>`）：**

| 章节 | 键名 / `--参数` | 说明 |
| --- | --- | --- |
| **引擎对接** | `remoteServer` (`--remote-server`) · `remoteUser` (`--remote-user`) · `remotePass` (`--remote-pass`) · `remoteBasePath` (`--remote-base-path`) · `liveConfigPath` (`--live-config-path`) · `recorderContainer` (`--recorder-container`) · `recorderConfigPath` (`--recorder-config-path`) · `dataDir` (`--data-dir`) | OpenList 与外置引擎对接路径 |
| **传输策略** | `enableUpload` (`--enable-upload`) · `convertMP4` (`--convert-mp4`) · `workers` (`--workers`, ≥1) · `rate` (`--rate`, 0=日夜分段) · `dayRate` (`--day-rate`) · `nightRate` (`--night-rate`) · `enableEncryption` (`--enable-encryption`) | 并发、限速与通信加密总开关 |
| **监控目录** | `dirs` (`--dirs`, 逗号分隔) · `scanInterval` (`--scan-interval`, 分钟 ≥1) | 扫描目录列表与间隔 |
| **任务策略** | `running` (`--running`) · `autoRetry` (`--auto-retry`) · `maxRetry` (`--max-retry`) · `enableLogs` (`--enable-logs`) · `logLevel` (`--log-level`: `info`/`warn`/`error`) · `builtin.highlight_source_retention_days` (`--source-retention-days`, 天) | 运行开关、重试、日志级别与源片保留期 |
| **通知推送** | `wechatToken` (`--wechat-token`) · `telegramToken` (`--telegram-token`) · `telegramChatID` (`--telegram-chat-id`) · `emailInterval` (`--email-interval`) · `mailFrom` (`--mail-from`) · `mailAuthCode` (`--mail-auth-code`) · `mailTo` (`--mail-to`) · `mailSmtpHost` (`--mail-smtp-host`) · `mailSmtpPort` (`--mail-smtp-port`) | 微信 / Telegram / SMTP 邮件配置 |
| **保留项（只读）** | `dashboardUser` · `dashboardPass` · `bilibili.sessdata` · `bilibili.bili_jct` · `bilibili.dedeuserid` | 仅展示（脱敏），不可经 API 修改，需改服务端 `config.json` |

---

### 5.11 Shell 自动补全与杂项

```bash
ucli version                    # 打印版本号与构建时间
ucli help flags                 # 查看任意子命令详细中文帮助

# 开启命令行自动补全（支持动态补全 Profile 名、主播名、配置键、平台名）
# Bash（写入 ~/.bashrc）
source <(ucli completion bash)

# Zsh（写入 ~/.zshrc）
source <(ucli completion zsh)

# PowerShell（写入 $PROFILE）
ucli completion powershell | Out-String | Invoke-Expression

# Fish
ucli completion fish | source
```

---

## 5. 高频实战菜谱

### 场景 A：管理多台服务器（家里 + 云端）
```bash
ucli login -s http://127.0.0.1:8888 -u admin --name home
ucli login -s https://cloud.example.com:8888 -u admin --name cloud

ucli profile ls                     # 查看两台服务器登录状态
ucli -p cloud status                # 临时查看云端状态（不切默认）
ucli profile use cloud              # 切默认到云端
# 在 TUI 里按 Ctrl+K 搜 "home" 也能随时热切服务器
```

### 场景 B：给新主播一站式配置高光 + 弹幕 + 录制时段
```bash
ucli live add https://live.douyin.com/728394812 --name 旺仔
ucli live flags 旺仔 --quality uhd --segment-time 60 --window 19:00-02:00 \
  --highlight on --highlight-only on --danmaku on --title-block "回放,带货"
ucli live flags 旺仔 --show         # 确认全部参数已生效
```

### 场景 C：脚本自动化巡检（利用 `--json` 与退出码）
```bash
# 检查所有处于异常状态的直播间
ucli live ls --status error --json | jq -r '.[] | "\(.platform)_\(.room_id) \(.anchor_name): \(.status) \(.last_error)"'

# 检查是否有 Cookie 失效（配合定时告警）
ucli cookie health --json | jq 'to_entries[] | select(.value.state != "ok")'

# 实时捕获 ERROR 日志并落盘（NDJSON）
ucli logs -f --level error --json >> error_events.ndjson

# 换 OpenList 挂载目录前先预检再写入（预检失败返回退出码 1，&& 不会继续执行）
ucli config check-remote --remote-base /115网盘 && ucli config set remoteBasePath /115网盘
```

### 场景 D：无痕更新过期 Cookie（不进 Bash/PowerShell 历史）
```bash
# 方式 1：交互无回显粘贴
ucli cookie set douyin

# 方式 2：写进仅本人可读的文件后导入再删除
chmod 600 /tmp/dy.ck
ucli cookie set douyin --from-file /tmp/dy.ck
rm -f /tmp/dy.ck
ucli cookie health
```

### 场景 E：AI 接口桥接与终端 Agent 操控（`ucli mcp` / `ucli ai`）
```bash
# 1. 以标准 MCP stdio 模式启动本地桥接（供 Claude Desktop / Cursor / Codex / Antigravity 等挂载）
ucli mcp
ucli mcp --api-key uai_你的密钥        # 或通过环境变量 UPLOADER_AI_KEY 指定

# 2. 终端 Agent / 脚本直接调用全系统 50+ 个标准化 AI Action
ucli ai list --json                   # 列出全部可用 Action 与权限
ucli ai schema recorder_batch_anchors # 查看单个 Action 的完整参数 Schema
ucli ai run system_health_check --json
ucli ai run recorder_batch_anchors -d '{"platform":"Bilibili","action":"pause"}' --dry-run
ucli ai run recorder_delete_anchor -d '{"target":"测试主播"}' --yes

# 3. 签发/吊销 AI API Key、查审计与一键撤销
ucli ai keys create --name antigravity --scope operate
ucli ai keys list
ucli ai keys revoke <key-id>
ucli ai audit --limit 20
ucli ai undo
```

---

## 6. 终端兼容性与常见问题排查

| 现象 / 场景 | 原因与解决方法 |
| --- | --- |
| 在 **Git Bash / MSYS2（mintty）** 中运行 `ucli` 或 `-w` 报错需要真实终端 | mintty 给 Windows 原生程序提供的是命名管道而非 Console，无法进入全屏/行内交互模式。**解决**：改用 **Windows Terminal / PowerShell**，或通过 `winpty ucli` 运行；普通非交互子命令（`status`/`live ls`/`config` 等）在 mintty 下可正常使用。 |
| 表格边框错位、图标变成方框或乱码 | 当前终端字体缺少盒图/Unicode 符号，或对 Emoji 宽度计算不一致。**解决**：加上全局参数 `--ascii`（降级为纯 ASCII 符号并自动剥离 Emoji）。 |
| 浅色背景下文字偏淡看不清 | 未检测到浅色背景默认使用深色色板。**解决**：设置环境变量 `UCLI_THEME=light`（PowerShell：`$env:UCLI_THEME="light"`），或在 TUI 内按 `Ctrl+K` 选择「切换深色 / 浅色配色主题」。 |
| 报错 `未登录或令牌已失效`（退出码 `3`） | 服务端修改过账号/密码、令牌满 30 天过期，或从未登录。**解决**：重新执行 `ucli login`（失败时 `ucli` 不会自动删本地令牌，排除网络抖动后重登即可）。 |
| 修改了服务端加密开关或重启了 `uploader` | 无需重新登录或手动处理：`ucli` 在写请求前会自动探活加密状态并在会话失效时自动重握手重试一次。 |
| 在自动化脚本里被确认提示卡住 | 危险操作（`rm`、`pause-all`、`clear-fail`、`ext stop`、`pose apply-best`、`--video-watermark-enable` 等）默认在非交互模式下直接拒绝以防误操作。**解决**：确认安全后加上全局 `-y` / `--yes`。 |
