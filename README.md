
<div align="center">

# 🚀 Go Auto Uploader

**直播自动录制 · 智能切片归档 · 7x24 无人值守一体化系统**

[🌟 项目 GitHub 仓库](https://github.com/Xiaoxusheng/go-auto-uploader) &nbsp; | &nbsp; [⬇️ 下载可执行文件](https://github.com/Xiaoxusheng/go-auto-uploader/releases) &nbsp; | &nbsp; [📝 更新日志](CHANGELOG.md) &nbsp; | &nbsp; [📚 文档](docs/)

</div>

## 📖 项目简介

**Go Auto Uploader** 是一款基于 Golang 与 Vue 3 打造的直播录制与云盘归档一体化系统，为主播粉丝、录播组与个人归档玩家设计：**主播一开播就自动录制，切片一录完就自动上传到你的云盘**，全程无人值守。

- **🎙️ 内置轻量录制引擎**：原生支持 **抖音 / 快手 / B站 / Twitch / SOOP(AfreecaTV)** 五大平台，无需部署任何外部容器，FFmpeg 直拉直播流落盘。
- **☁️ 无缝对接 OpenList / AList**：录制产物自动推送到阿里云盘、115、OneDrive 等数十种被挂载的存储节点，SHA-256 秒传去重，绝不浪费带宽。
- **🎛️ 单主播级精细控制**：每个直播间可独立设置录屏/截屏开关、画质、最长录制时长、录制时段、水印、截图间隔，网页点选即生效。
- **📦 单文件极简部署**：Web 控制台经 `//go:embed` 打进二进制，一个可执行文件 + 一个 FFmpeg 就是全部依赖。

系统同时兼容外置 **[ihmily/DouyinLiveRecorder](https://github.com/ihmily/DouyinLiveRecorder)** Docker 容器作为录制引擎（双引擎架构），并提供 Premium 浅色 SaaS 风格的响应式 Web 控制台（默认浅色主题，支持暗色模式），手机、平板、桌面均可操控。

## ⬇️ 下载即用（无需编译）

到 [**Releases**](https://github.com/Xiaoxusheng/go-auto-uploader/releases) 下载对应平台的压缩包（每个包都附 `.sha256` 校验文件），**与 `ffmpeg` 放在同一目录**即可运行：

| 平台 | 文件 | 使用方式 |
| --- | --- | --- |
| Windows x64 | `uploader-windows-amd64.tar.gz` | 解压得到 `uploader.exe`，双击运行，浏览器开 `http://127.0.0.1:8080` |
| Linux x64 / arm64 | `uploader-linux-amd64.tar.gz` / `-arm64` | 解压后 `chmod +x uploader && ./uploader` |
| macOS Intel / Apple Silicon | `uploader-darwin-amd64.tar.gz` / `-arm64` | 解压后 `chmod +x uploader && ./uploader` |

* 发行包由 GitHub Actions 在打 `v*` tag 时自动构建（Vet & Test → 全平台矩阵 → 自动发布），产物为**纯 Go 静态构建**（`CGO_ENABLED=0`）：单文件、无动态库依赖，姿态语义门自动关闭，其余功能完全一致。
* 需要启用姿态语义门（ONNX 推理）与姿态训练推理，直接基于 `main` 分支用 `CGO_ENABLED=1` 自行构建即可（见下方编译说明）。
* 首次启动会在当前目录生成 `config.json`、`builtin_urls.txt`、`data/`；**默认账号 `admin`，密码 `admin`，请立即在「设置」里改掉**。
* `ffmpeg` 必须放在可执行文件同级目录（Windows 为 `ffmpeg.exe`）或加入 `PATH`，否则录制与高光分析不可用。
* 发版流程：使用标准化发版脚本 `.\scripts\release.ps1 -Bump minor`（Windows）或 `./scripts/release.sh --bump minor`（Linux/macOS），详见 [docs/release.md](docs/release.md)；推送 `v*` Tag 后 CI 自动编译并发布 GitHub Release，无需本地手工打包。

## 🌿 分支与构建说明（先看这个）

> 原 `pose-gate` 分支已于 `v2.6.0` 合并至 **`main`**，远端仓库现仅维护 `main` 单主干分支，不再区分分支版本。
> 姿态语义门推理是否启用仅由编译参数 `CGO_ENABLED` 控制：

| 构建方式 | 获取方式 | 包含能力 | 姿态语义门（ONNX 推理） |
| --- | --- | --- | --- |
| **纯 Go 静态构建**（`CGO_ENABLED=0`） | GitHub Releases 发行包 / `build.sh` / `build.bat` | 录制 / 轻量弹幕 / 高光（运动+音频+弹幕）/ 上传 / 完整 Web 控制台 | ❌（纯 Go 桩自动关闭，单文件无动态库依赖） |
| **CGO 完整构建**（`CGO_ENABLED=1`） | 从 `main` 自行编译 | 以上全部能力 + YOLOv8-pose 姿态语义门 + `hleval` 姿态推理/训练工具链 | ✅（需 `onnxruntime` + `yolov8n-pose.onnx`） |

## ✨ 核心特性

### 🎙️ 内置轻量录制引擎

* **五平台开箱即用**：抖音（短链自动换算 web_rid）、快手、B站（`b23.tv` 短链解析、SESSDATA 解锁原画）、Twitch（`HTTPS_PROXY` 代理、断流 8 秒快速重连）、SOOP。
* **单主播精细控制**：任务详情抽屉内直接调整以下参数，全部随名单文件持久化、重启不丢：

  | 能力 | 说明 |
  | --- | --- |
  | 录屏 / 截屏开关 | 只录视频、只定时截图、或双开 |
  | 画质覆盖 | 原画蓝光 / 高清 / 标清，档位不存在时自动就近降档 |
  | 最长录制时长 | 单场录满自动安全收尾，本场不续录，下播后自动恢复 |
  | 切片时长 | 主播专属切片间隔，录满自动切下个文件且录制不中断，缺省跟随全局 |
  | 录制时段 | 仅在指定时间窗内录制（支持跨午夜），窗口外只探测不拉流 |
  | 高光切片 | 强制开 / 强制关本主播的自动高光提取，缺省跟随全局 |
  | 只传高光 | 原片不上传，远端只收高光片段，分析结束后本地原片自动清理 |
  | 水印三态 | 跟随全局 / 强制开 / 强制关，作用于截图与视频烧录 |
  | 截图间隔 | 主播专属定期截图间隔，热生效不断流 |

* **Cookie 失效检测与告警**：B 站、Twitch 每 30 分钟走官方接口权威探活，全平台基于解析结果的连续报错被动检测；Cookie 失效即刻经微信 / Telegram 推送告警，控制台 Cookie 面板同步标红，杜绝"默默漏录好几天"。
* **录制统计**：累计录制体积、近 14 天录制趋势、主播占用 Top 10、近 7 天上传流量，一屏总览。
* **抗抖动设计**：开播/断流防抖缓冲池避免状态横跳，断流指数退避防止 CDN 抖动打满 CPU；配置热重载自动重开会话且不误报下播。
* **花屏检测与自动重录（v2.5.8）**：录制走 `-c:v copy` 直通落盘，ffmpeg 不解码视频，上游编码异常或丢包造成的色度丢失会被原样写进文件且不报错。检测协程周期性从当前分片尾部抽帧，统计「整帧纯色像素占比」（正常直播 ≈0，绿幕直播间 ≈0.79，整屏花屏 1.0，阈值默认 0.9）；命中后可只记日志，或优雅收尾并重新拉流，坏分片改名 `.ts.flaw` 保留备查。单场重录有上限，防止上游持续异常时死循环。
* **名单热重载**：手工编辑 `builtin_urls.txt`，3 秒内毫秒级感知并同步到所有在线终端；解析到的主播名自动固化回写。

### 🌟 高光切片系统

* **多因子智能判定**：录制切片落盘后离线分析，默认按「画面运动量 + 音频能量」（0.8/0.2）加权评分，并可选融合弹幕爆发密度（`highlight_danmaku_weight`），综合分滑动平均平滑后按 z 分自适应判定活跃片段，自动裁出高光时刻，参数（灵敏度阈值、最短/单个最长时长、每片产出上限等）均可调。
* **「只传高光」模式**：开启后该主播原片不上传，远端只收高光片段，截图照常上传；全局开关 + 单主播两级覆盖，热生效不中断录制。
* **删源安全闸与磁盘自保（v2.5.9）**：原片删除前必须经高光模块判定（被认领 / 有定论 / 上传凭证已确认），源片保留期可配。2026-10 修复了一个会把录制盘写满的死锁——认领时间被每轮扫描反复刷新导致 TTL 永不到期、失败次数没有硬上限导致坏片永远不算「定论」、损坏文件被反复重试。现在：认领改为**一次性租约**（不可刷新）、失败有**累计 12 次硬上限**、缺 moov / 数据损坏的切片**一次判死**；磁盘低于 `max(min_free_gb, 5GB)` 时高光**主动让路**（不再认领，上传完即删源），空间恢复后自动恢复。
* **存储溢出护栏**：主落盘目录剩余空间低于 `min_free_gb` 时，新录制自动切到 `save_path_fallbacks` 白名单里剩余空间最大且达标的目录（绝不扫盘乱找），主目录恢复后自动切回；备选目录也见底时只告警、继续写主目录。
* **离线评估工具 (`cmd/hleval`)**：对已录切片批量跑判定并输出 Precision/Recall/F1，用于参数校准与算法迭代。

### 🧠 姿态语义门与全自动训练（CGO 可选）

* **姿态语义门（修复"动作大但不是跳舞"误判）**：动作评分选出的候选段逐段抽帧（5fps）跑 YOLOv8-pose 人体姿态，按「检出率 + 关键点可见度 + 面部占比」三重语义判定，近景聊天 / 连麦 PK / 无人特效段直接砍除。269 片金标（14286 窗）定标：**精确率 69.7% / 召回率 91.6% / F1 0.792**，舞区主播高光非舞内容占比从 ~65% 压到 ~8%。
* **全自动训练管线（无人工标注）**：新切片落盘 → 自动抽帧 + 姿态推理 → 自动预标入池（dance / closeup / none）→ 全池阈值网格重定标；自动标签与人工金标二分类一致率 79.3%。训练改为**手动/定时触发**（`hleval review-ingest` + `autogold-sweep`），幂等可续跑、断点不丢，结果写 `autogold_result.json` 供控制台展示。
* **「姿态训练」控制台页**：训练池 / 特征 / 金标计数、自动标签一致率、重定标最优 F1、门参数生产实值、重定标 TOP10 阈值表、片池分页表（每片帧缩略图点击放大）、近期训练活动日志，驻留页 30s 自动刷新。
* **构建开关**：`CGO_ENABLED=1`（需 gcc + onnxruntime 1.30 + yolov8n-pose.onnx）构建 = 含姿态门；`CGO_ENABLED=0` 纯 Go 构建自动剔除姿态门（运行时零 cgo 依赖），其余功能完全一致。

#### 训练使用速查

```bash
# 新切片手动入池（幂等可续跑；常驻自动化每小时自动执行）
hleval review-ingest -downloads <录制目录> -frames <帧目录> -config <clips_config.json> \
  -pose-out <pose_features_go.json> -dll onnxruntime.dll -model yolov8n-pose.onnx

# 对帧目录批量姿态推理（1fps 语义特征）
hleval pose-scan -frames <帧根目录> -out pose_features.json

# 5fps 四肢关键点轨迹（时序动力学实验用）
hleval traj-scan -frames <5fps帧根目录> -out traj.json

# 冻结集 / 任意 CSV 指标验收（段级 IoU@0.5 的 P/R/F1）
hleval metrics -csv features.csv -th 1.2 -ml 8 -gap 12 -minac1 0.15
```

生产门参数（config.json `builtin.highlight_pose_gate`）：`det_min 0.3 / vis_min 0.6 / face_max 0.12 / keep_ratio 0.3 / fps 5`；调整前先用重定标结果验证，改完重启进程生效。每次拒段都会写 `[POSE-GATE]` 诊断日志（det 率 / keep 率 / vis / face 数值），现场归因不用复现。

### 🎥 外置 DouyinLiveRecorder（可选双引擎）

* **容器级可视化守护**：Web 控制台实时探测 Docker 容器状态，一键启停、重启、拉取物理终端日志。
* **名单与凭证热穿透**：无损 INI 精准覆写，网页端直接批量增删录制名单、注入多平台 Cookie，告别 SSH 手改配置。

### ☁️ OpenList / AList 自动归档

* **API 直连多云存储**：对接 OpenList 远端 API，将录像稳定推送至阿里云盘、115、OneDrive 等挂载节点。
* **SHA-256 秒传去重** 按服务地址、账号、目标路径和内容指纹匹配本地记录，核对远端文件大小和 SHA-256 后才跳过上传。只有旧版指纹或缺少远端摘要时会尝试正常上传。遇到同名冲突会保留本地文件，供核对后重试。
* **智能中断唤醒**：内置引擎捕获开播即刻触发上传扫描器介入，录制-归档链路无缝衔接。
* **动态鉴权与心跳保护**：自动完成 OpenList Token 获取与定期刷新，保障 7x24 跨云传输稳定。

### ⚙️ 高性能核心引擎

* **流式动态限速**：白班/夜间双模式智能限速，基于 `io.Reader` 字节流拦截，工作时间不抢主干带宽。
* **无宕机热更新**：Web 端修改并发数、扫描间隔等参数后自动重载即刻生效，无需重启进程。
* **TS → MP4 无损转码**：切片录制完成后自动封装 MP4，便于回看与二传。

### 🔐 商业级数据安全

* **动态 RSA+AES 混合加密**：RSA-2048 密钥协商 + AES-256-GCM 载荷加密的完美前向保密（PFS）通道，Axios 拦截器无感加解密，业务代码零侵入；控制台可在明文调试与密文模式间一键切换。
* **全站强制鉴权**：所有 API 与 WebSocket 通道必须持有效令牌，256 位高熵随机令牌 + 30 天 TTL 且落盘持久化（进程重启会话不丢），修改账号或密码立即作废全部历史会话；口令常数时间比对，连续失败 10 次锁定 5 分钟防爆破。
* **SSRF 防火墙**：图片代理在建连前校验全部解析 IP，环回/内网/链路本地/组播网段一律拒绝，并以校验后 IP 直连杜绝 DNS 重绑定。
* **弱口令告警**：检测到默认 admin/admin 时启动即打印高危告警，可在 `config.json` 自定义控制台凭据。

### 💻 现代化 Web 控制台

* **Premium SaaS Dashboard 界面**：浅灰底 + 白卡轻阴影 + 蓝色主色（#1677FF）的 Analytics 风格；Overview 页含 KPI 统计卡（迷你趋势柱）、存储占用环图、上传趋势图与任务动态条；分组侧栏 + 面包屑 + 全局搜索（Ctrl/⌘+K 命令面板）；支持暗色模式与移动端抽屉导航，卡片/表格双视图自由切换。
* **零 UI 框架依赖**：前端组件（开关、下拉、分页、弹窗、抽屉等）全部手写实现，无第三方组件库，`//go:embed` 打进二进制即开即用。
* **WebSocket 实时追踪**：毫秒级同步上传速度、进度、录制状态、系统探针数据；500ms 聚合广播防抖杜绝高并发推送卡顿。
* **ECharts 实时图表**：上传趋势折线（近 7 日流量 / 文件数）与目录存储占用环图，随 WebSocket 数据实时刷新。
* **实时日志投射**：后端标准输出拦截清洗后实时投射前端，多条件检索、**服务端分页**（`page`/`limit`，单页上限 500 条）、`.log` 一键导出。
* **硬件资源探针**：磁盘剩余空间与 FFmpeg 进程物理内存（RSS）实时下发，录制不再"盲盒"。

### 🖥️ 彩色命令行 & 交互式提示符客户端（`ucli`）

不想打开浏览器，或习惯在 SSH / Windows Terminal 下直接运维？项目内置独立的纯 Go 彩色 CLI 客户端 `ucli`（`cmd/ucli`），通过 REST API 与 `/ws/live` 远程控制后台 `uploader`，**不接管终端全屏、输出可自由滚动复制、随时打开退出不影响 7×24 录制**：

* **两种丝滑用法**：
  * **极简短命令直达**：`ucli st`（总览）、`ucli ls`（直播列表）、`ucli up`（上传队列）、`ucli hl`（高光）、`ucli log -f`（实时日志）、`ucli ck`（凭证）、`ucli cfg`（配置）、`ucli pause/resume/flags`（单主播操控，**不写主播名自动在当前行内弹出模糊搜索列表**）；全部支持 `--json`、管道、非 TTY 自动去色、`--ascii` 降级与 Shell 动态补全。
  * **交互式命令提示符（直接运行 `ucli`）**：不进 AltScreen，在原生终端流里提供 `ucli (profile) ❯ ` 提示符，支持 **Tab 智能补全、↑/↓ 持久化历史、中文行内编辑**，连续输入短命令即可操作，所有输出直接留在终端缓冲区随便划选复制。
* **完整对齐 Web 控制台**：覆盖登录/多服务器 Profile、系统启停/重扫、内置直播间增删改与单主播 12 项参数、内置录制设置（RMW 防覆盖）、高光实时队列与缩略图、姿态训练 8s 热力时间轴与最佳门应用、上传队列/历史、实时日志与加密导出、多平台 Cookie 健康与设置、外置容器与名单、系统配置（RMW + OpenList 路径预检）。
* **安全与兼容**：透明协商 RSA-2048 + AES-256-GCM 加密通道（服务端重启自动重握手）；多服务器令牌以 `0600` 权限落盘；`cfg` / `ck` 默认脱敏（含 `--json`），仅 `--reveal` 显示原文。

```bash
# 登录并保存 Profile（默认按主机名生成，可用 --name 自定义多台机器名）
ucli login -s http://127.0.0.1:8888 -u admin

# 日常极简短命令速查
ucli st                        # 运行总览 + 队列 + 监控目录 + 7 日趋势
ucli ls -w                     # 直播间列表（-w 实时行内刷新）
ucli flags                     # 行内模糊选主播 → 直接编辑 12 项参数
ucli pause                     # 行内模糊选主播 → 一键暂停
ucli log -f --level error      # 实时跟踪日志
ucli up -w                     # 实时上传进度条
ucli hl                        # 高光三阶段管线状态
ucli pose                      # 姿态训练池概况与 TOP10 阈值
ucli cfg set workers 4         # RMW 修改系统配置（完整保留其余字段）

# 无参数启动交互式命令提示符（不占全屏，Tab 补全，↑/↓ 翻历史，exit 退出）
ucli
```

完整功能使用手册见 [docs/ucli-usage.md](docs/ucli-usage.md)，架构与设计文档见 [docs/cli-implementation-guide.md](docs/cli-implementation-guide.md)。

### 📧 自动化通知与机器人

* **多通道推送**：微信（Server 酱）、Telegram Bot、SMTP 邮件周期报告，开播/下播/Cookie 告警/录制事件全量可推送。
* **Telegram Bot 远程操控**：开播即收通知，支持机器人交互查询与控制。

---

## 📸 界面预览

*以下为系统在实际运行中的界面截图：*

<table border="1" cellpadding="1" cellspacing="1" style="width: 100%">
    <tbody>
        <tr>
            <td><img src="img/1.png" alt="登录" width="100%" /></td>
            <td><img src="img/2.png" alt="主页面" width="100%" /></td>
        </tr>
        <tr>
            <td><img src="img/3.png" alt="日志页面" width="100%" /></td>
           <td><img src="img/4.png" alt="配置页面" width="100%" /></td>
        </tr>
     <tr>
            <td><img src="img/5.png" alt="上传成功页面" width="100%" /></td>
           <td><img src="img/6.png" alt="历史记录页面" width="100%" /></td>
        </tr>
     <tr>
            <td><img src="img/7.png" alt="主播设置页面" width="100%" /></td>
           <td><img src="img/8.png" alt="cookie设置页面" width="100%" /></td>
        </tr>
    </tbody>
</table>

---

## ⌨️ 单主播名单行速查

内置引擎的录制名单（`builtin_urls.txt`，Web 端「批量添加」与单条添加均可写入）每行一个直播间，行尾可追加逗号分隔的控制后缀：

```
https://live.douyin.com/12345,主播:某某,画质:uhd,录制时长:240,时段:20:00-24:00
https://live.bilibili.com/8888,主播:B站主播,截图间隔:30,水印:0,高光:1
#https://live.kuaishou.com/666,主播:已暂停的主播,录屏:0,截屏:1
```

| 后缀 | 取值 | 说明 |
| --- | --- | --- |
| `#`（行首） | — | 暂停该主播的监控 |
| `主播:` | 任意名称 | 自定义主播名（留空自动抓取并固化） |
| `录屏:` | `1` / `0` | 是否录制视频文件 |
| `截屏:` | `1` / `0` | 是否定期保存截图 |
| `截图间隔:` | 秒数 | 主播专属截图间隔，缺省跟随全局（默认 20s） |
| `水印:` | `1` / `0` | 强制开 / 强制关水印，缺省跟随全局 |
| `画质:` | `uhd` / `hd` / `sd` | 主播专属画质，缺省跟随全局默认画质 |
| `录制时长:` | 分钟 | 单场最长录制时长，录满即安全收尾且本场不续录 |
| `切片:` | 分钟 | 主播专属切片时长，录满自动切下个文件（录制不中断），缺省跟随全局 |
| `时段:` | `HH:MM-HH:MM` | 录制时间窗（支持跨午夜，按服务器本地时间），窗口外只探测不录制 |
| `高光:` | `1` / `0` | 强制开 / 关本主播自动高光提取，缺省跟随全局 |
| `只传高光:` | `1` / `0` | 原片不上传只收高光片段，分析结束后本地原片自动清理 |
| `过滤词:` | `词1\|词2` | 单主播专属标题黑名单关键词（竖线 `\|` 分隔，命中跳过录制） |
| `弹幕:` | `1` / `0` | 强制开 / 关本主播轻量弹幕录制（`.xml` + 自动 `.ass` 字幕），缺省跟随全局 |

所有后缀均可在 Web 控制台「任务详情」抽屉中点选修改，自动回写名单文件。

---

## 🚀 快速开始

### 1. 环境准备

1. **Go 语言环境** [Go 1.25+](https://go.dev/dl/)。
2. **FFmpeg（⚠️ 必须）**：内置录制引擎与截帧高度依赖系统 FFmpeg 进程。
   * **Windows**：下载预编译版并将 `ffmpeg.exe` 置于环境变量 `Path`，或直接放在编译产物同级目录。
   * **Linux**：`sudo apt install ffmpeg`（Debian/Ubuntu）或 `sudo yum install ffmpeg`（CentOS）。
   * **macOS**：`brew install ffmpeg`。

### 2. 编译

```bash
git clone https://github.com/Xiaoxusheng/go-auto-uploader.git
cd go-auto-uploader
go mod tidy

# Windows
go build -o uploader.exe ./cmd/uploader
go build -o ucli.exe ./cmd/ucli

# Linux / macOS
go build -o uploader ./cmd/uploader
go build -o ucli ./cmd/ucli
```

> 仓库自带 `build.bat`（Windows 交叉编译双平台）与 `build.sh` 脚本。
>
> **姿态语义门（CGO 可选）**：直接基于 `main` 启用 CGO 构建即可——
>
> ```bash
> CGO_ENABLED=1 CC=<gcc> go build -o uploader ./cmd/uploader
> ```
>
> 同时需 onnxruntime 1.30+ 动态库 + `yolov8n-pose.onnx` 模型置于工作目录
> （路径可在 `config.json` 的 `builtin.highlight_pose_gate` 配置）。
> 纯 Go 构建（`CGO_ENABLED=0`）自动剔除姿态门，详细配置与验证方法见
> [docs/pose-gate-usage.md](docs/pose-gate-usage.md)。

### 3. 启动服务

```bash
./uploader -dirs "D:\录像文件夹, E:\LiveRecord" -workers 3 -day-rate 20 -night-rate 80 -web-port 8888
```

#### 启动参数说明

| 参数标志 | 默认值 | 说明 |
| --- | --- | --- |
| `-dirs` | *(可选)* | 监听扫描的本地目录（多个用英文逗号 `,` 分隔，留空则读取 `config.json` 中的 `dirs`） |
| `-server` | `http://127.0.0.1:5244` | 远端 OpenList/AList 服务器 API 地址 |
| `-remote-base` | `/home` | OpenList 远端存储挂载根目录（如 `/home`、`/百度网盘`、`/`） |
| `-workers` | `3` | 并发上传线程数 |
| `-rate` | `0` | 全天候强制限速（MB/s，0 = 启用日夜分段限速） |
| `-day-rate` | `20` | 日间时段 (08:00–23:00) 限速（MB/s） |
| `-night-rate` | `80` | 夜间时段 (23:00–08:00) 限速（MB/s） |
| `-scan-interval` | `30` | 目录扫描循环间隔（分钟） |
| `-report-minutes` | `360` | 邮件统计报告间隔（分钟） |
| `-web-port` | `8080` | Web 控制台监听端口 |
| `-live-config` | `/home/live/.../URL_config.ini` | 外置引擎录制名单路径（双引擎模式） |
| `-recorder-container` | `douyinliverecorder-app-1` | 外置引擎 Docker 容器名 |
| `-recorder-config` | *(空)* | 外置引擎主配置文件（config.ini）路径 |
| `-version` | `false` | 打印版本号与构建时间后退出 |

### 4. 访问控制台

默认在本机打开 `http://127.0.0.1:<web-port>`。生产环境可在启动前同时设置以下环境变量，让控制台在原端口使用 HTTPS 和 WSS。

| 变量 | 内容 |
| --- | --- |
| `UPLOADER_TLS_CERT` | 服务进程可读的 PEM 证书链文件路径 |
| `UPLOADER_TLS_KEY` | 匹配的 PEM 私钥文件路径，仅授权服务账号读取 |

启用后使用证书对应的域名访问 `https://<域名>:<web-port>/`，并同步更新客户端和健康检查的地址。只设置一个变量或证书无法加载时服务会拒绝启动。新 TLS 握手会重新读取证书，续期后无需重启录制进程。没有设置这两个变量时保留原有 HTTP 部署方式。

* 🔐 **默认账号**：`admin`　**默认密码**：`admin`
* ⚠️ 生产环境务必在 `config.json` 的 `dashboardUser` / `dashboardPass` 中配置强口令（默认弱口令启动时会有高危告警）。

---

## 🐳 Docker / Docker Compose 部署（推荐）

仓库提供纯 Go 轻量多阶段 [Dockerfile](Dockerfile) 与开箱即用的 [docker-compose.yml](docker-compose.yml)（`CGO_ENABLED=0`，原生兼容 `linux/amd64` 与 `linux/arm64`），已内置 `uploader`、`ucli`、`ffmpeg`/`ffprobe`、`procps`、文泉驿中文字体、`tini`、健康检查与 `30s` 优雅停机保护：

```bash
git clone https://github.com/Xiaoxusheng/go-auto-uploader.git
cd go-auto-uploader

# 构建并后台启动
docker compose up -d --build
# 国内服务器若拉取 Go 模块较慢，可先指定代理构建再启动：
# docker compose build --build-arg GOPROXY=https://goproxy.cn,direct && docker compose up -d

# 查看实时日志与容器健康状态
docker compose logs -f
docker compose ps
```

启动后访问 `http://<服务器IP>:8080`（可通过 `HOST_PORT=8888 docker compose up -d` 自定义宿主机端口），首次登录默认账号/密码为 `admin` / `admin`，请及时修改。

#### 关键目录挂载

| 容器路径 | 默认宿主机目录 | 说明 |
| --- | --- | --- |
| `/app/work` | `./docker-data/work` | 整目录存放 `config.json`、`builtin_urls.txt`、`data/`、`covers/` 与 `ucli` 登录态（**勿单文件挂载 `config.json` 或 `builtin_urls.txt`**，二者走同目录原子写） |
| `/app/work/downloads` | `./docker-data/downloads` | 录像落盘与上传扫描目录（建议生产改为宿主机大容量数据盘，如 `/mnt/data/live:/app/work/downloads`） |

#### 容器内使用 `ucli`

```bash
docker exec -it go-auto-uploader ucli login -s http://127.0.0.1:8080 -u admin
docker exec -it go-auto-uploader ucli st
docker exec -it go-auto-uploader ucli          # 进入交互式命令提示符
```

> 宿主机 OpenList/代理互通（`host.docker.internal` / `host` 网络）、从旧裸机迁移与权限说明、自定义水印字体及升级流程，详见 [docs/deployment.md](docs/deployment.md)。

---

## 🔧 生产部署（Linux systemd）

```bash
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags "-w -s" -o uploader ./cmd/uploader
```

完整 systemd 单元示例、升级流程与回滚说明见 [docs/deployment.md](docs/deployment.md)；HTTP API 摘要见 [docs/api.md](docs/api.md)；配置项详解见 [docs/configuration.md](docs/configuration.md)。

---

## 📡 WebSocket 实时数据协议

系统通过单路全双工 WebSocket（`/ws/live?token=`）向前端推送 JSON 消息，结构为 `{ "type": "类型", "payload": 载荷 }`。

| 消息类型 | 说明 |
| --- | --- |
| `statsTrend` | 近 7 日上传流量聚合 + 主播硬盘消耗 TOP 5 |
| `trafficMetrics` | 瞬时上传速率（Bytes/s，2~3 秒一推） |
| `queueStatus` | 等待/上传中/成功/失败任务数分布 |
| `uploadProgress` | 高频上传进度（文件名、已传字节、速度、状态） |
| `taskDone` | 单任务完成/失败通知 |
| `systemStatus` | 全局开关、扫描倒计时、磁盘/FFmpeg 内存探针、目录统计 |
| `scanStarted` / `scanFinished` | 扫描起止事件（含触发源与新文件数） |
| `builtinTasks` | 内置引擎全部录制任务快照（状态/画质/时长/单主播覆盖值） |
| `recorderStatus` / `activeStreamers` / `streamersData` | 外置引擎容器状态、录制红点主播、名单同步 |
| `newLog` / `systemAlert` | 实时终端日志条目 / 全局告警强推 |

示例 —— 内置引擎任务快照：

```json
{
  "type": "builtinTasks",
  "payload": [
    {
      "platform": "Douyin",
      "room_id": "12345",
      "anchor_name": "某某",
      "status": "录制中",
      "quality": "uhd",
      "record": true,
      "screenshot": true,
      "shot_interval": 30,
      "watermark": 0,
      "quality_override": "",
      "max_duration": 240,
      "window": "20:00-24:00",
      "duration": "01:23:45",
      "file_size": "12.3 GB"
    }
  ]
}
```

---

## 🛠️ 技术架构

* **Backend (服务端)**：Go（原生 `net/http`、协程调度、`atomic`/`sync.Map` 无锁聚合），Gorilla WebSocket，`gopsutil` 硬件探针。
* **Frontend (前端 UI)**：Vue.js 3（Composition API），手写组件库（零第三方 UI 框架依赖），ECharts，Axios 加密拦截器。
* **Highlight (高光分析)**：FFmpeg 抽帧提特征 → 运动/音频/可选弹幕多因子评分 → z 分自适应判定 → （CGO 构建可选）YOLOv8-pose 姿态语义门后置过滤；另有 VideoMAE 语义特征探测工具（`hleval videomae-probe`）用于特征迭代，纯 Go + 可选 cgo，离线后处理不占录制链路。
* **Data (数据持久化)**：本地 `.db` / `.json` 文件存储指纹库与成功记录（原子写盘、启动恢复），无外部数据库依赖。

---

## 🤝 参与贡献

欢迎所有 Issue 和 Pull Request！无论是新平台接入、前端主题，还是 Bug 修复，请随时提交。

## 📜 许可证 & 版权声明

该项目采用 Apache License 开源许可证。

**© 2026 Lei. All Rights Reserved.**

感谢你的关注与支持，欢迎在 GitHub 上为本项目点亮 🌟 Star！

## ⚠️ 免责声明

本工具仅供个人学习、技术研究与自动化测试使用。请勿将录制的视频用于商业用途或侵犯他人知识产权。使用本工具所产生的一切法律及相关后果由使用者自行承担。
