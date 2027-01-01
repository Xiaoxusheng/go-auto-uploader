# 📝 Go Auto Uploader 迭代更新日志 (Changelog)

### [v2.8.0] - 2027-01-01 (External AI MCP/OpenAPI, Radix UI Console, Security Hardening & Selective Pose Review)

#### 🤖 面向外部 AI 的全动作接口层（`internal/aitools` / `internal/mcp` / `ucli mcp` & `ucli ai`）
* **双协议开放全量能力**：新增原生 MCP Streamable HTTP 服务（`POST /mcp`，支持 `tools/list`、`tools/call`、`resources/read`）与 OpenAPI 3.1 REST 接口（`/api/v1/ai/*`），覆盖系统、上传、内置录制、外置引擎、高光/姿态门、文件清理、审计与撤销等 10 大域 50 个常驻动作（及可选 B 站投稿动作）。
* **独立密钥与安全护栏**：支持 SHA-256 哈希落盘的 `uai_*` 独立 API Key、三级 Scope（`read` / `operate` / `admin`）、令牌桶限流、可配置两阶段高危口头确认（`confirm_token`）、敏感凭据严格脱敏、审计流水（`data/ai_audit.jsonl`）与写前快照撤销（`ai_undo_last_write`）。
* **命令行直连**：`ucli mcp` 提供标准 stdio 桥接供桌面 AI 客户端接入，`ucli ai` 支持通过命令行直接列举与调用 AI 动作。

#### 🛡️ 后端、录制与 MCP 安全可靠性加固（含 R01–R17、18 项复审修复与控制台 HTTPS）
* **凭据边界与防误操作**：严格绑定 OpenList 账号/密码与目标服务地址（含协议/大小写/默认端口归一化，阻止换服务复用旧密码与跨站重定向带凭据）；严格校验 JSON/Query 控制字段（拒绝非布尔 `dry_run`、重复键与大小写歧义）；未知主播状态直接拒绝；确认码强制绑定稳定目标清单/文件身份与队列版本；Cookie 漏传或 `null` 不再误清空原值；MCP 强制 JSON-RPC 2.0 与合法请求 ID（禁止通知或无 ID 请求进入写动作）；全量确认类工具在 MCP 与 OpenAPI Schema 中统一声明 `confirm_token`。
* **撤销一致性、落盘原子性与并发安全**：配置撤销升级为字段级 `before` + 写后摘要冲突检测，不覆盖后续无关修改，并同步刷新录制器运行时配置/Cookie 与 OpenList 客户端；快照改为两阶段提交，恢复失败保留重试快照；审计 ID 与快照 ID 统一并准确标记 `undoable`，支持按自然日物理清理过期记录与跨时间戳归档倒序查询；单房间名单与策略操作先落盘校验再发布内存态，重复添加不再静默解除暂停；统一 `uploadQueueMu` 保护上传队列与计数；区分 `pause`（仅停新任务、保留在途上传，控制台与 AI 对齐）与 `stop`（取消在途上传）；统一扫描触发原因重置连续失败计数；`ucli mcp` 对空 502、HTML 错误页与 ID 不匹配返回关联 JSON-RPC 错误。
* **核心稳定性与抖音推荐页链接修复**：补全 OpenList 响应与同名冲突校验、TS→MP4 不可覆盖发布、弹幕 `.part` 隔离原子落盘、控制台 HTTPS TLS 与 `0600` 配置权限；修复抖音推荐页链接清理参数时丢失 `live_web_rid` 房间号导致添加失败的问题，统一网页、AI 添加与名单读取的房间号识别并拦截无效或冲突链接。

#### 🦴 高光姿态门选择性骨骼复判与本地训练保护管线（`internal/pose` / `cmd/hleval` / `api/http` / `scripts`）
* **选择性骨骼复判与节奏核验**：复用姿态张量、上下文分类器与特征缓存，在既有复核预算内按肩/胯/膝动作核验孤立投票（证据不足时保持原判定），支持节奏检查、全片扫描、相邻片段接续与低 CPU 占用模式（按需通过 `UPLOADER_POSE_SECONDARY=1` 与 `UPLOADER_POSE_JOINTS=1` 开启）。
* **本地训练选拔与受保护帧清理**：`hleval` 支持断点续传入池、拦截残缺帧并通过共享清理锁与训练管线协同；新增本地视频导入、人工样本复核、模型候选对比评估、Go 推理一致性校验与权重回滚支持，以及支持预览、保护已标注素材和源视频校验的自动帧清理接口；支持环回绑定训练服务与启动保持上传队列暂停。

#### ✨ Web 控制台 Radix UI 统一升级与品牌视觉精修（`web/console` / `web/index.html`）
* **永久品牌标识与精密管线舞台**：设计并落地「帧流印记」矢量 Logo（`web/logo.svg` 与唯一离线 SVG Favicon 同步校验），以轻量化精密管线舞台 `PipelineStage` 与登录品牌区替代旧版 Three.js 卡通云朵。
* **组件体系、AI 页与姿态训练进度**：在原控制台克制布局与明暗主题之上，引入 React 19 + Radix UI（`Select` / `Switch` / `DropdownMenu` / `Dialog` / `AlertDialog` / `Tabs` / `Tooltip`）+ `Sonner` + `cmdk` + 本地 `MiSans VF`，重做主播详情三标签侧滑抽屉、录制统计/批量添加/容器日志弹窗，无缝融入「AI 接口与密钥」管理页，并新增本地视频导入、人工复核控制、模型评估结果、帧清理设置及高光扫描/骨骼过滤计数展示。
* **10 项微交互与登录体验修复**：补齐 Radix 全站对称退场动效、实时传输柱悬停聚光、管线进度连线点亮与刷新/复制微反馈、顶栏快捷键 Tooltip、直播卡片开关整行可点、大图灯箱顶栏与 ESC 关闭、抽屉未保存关闭拦截与 `Ctrl+S` 快捷保存、低饱和哑光石板空封面、AI 客户端接入片段纠偏；修复登录 401 触发整页刷新隐藏报错的问题并补充首尾空格提醒与卡片轻抖反馈。

### [v2.7.0] - 2026-12-13 (ucli Colored CLI & Docker Deployment)

#### 🖥️ 新增彩色命令行 & 交互式提示符客户端（`cmd/ucli`）
* **通信与安全底座（`internal/cli/profile` / `internal/cli/client` / `internal/cli/theme`）**：支持多服务器 Profile 管理与 `0600` 令牌存储；透明对接服务端明文与 RSA-2048 OAEP + AES-256-GCM 加密通道（含加密开关实时感知、会话失效自动重握手及并发单飞换钥）；支持 `/ws/live` Header 鉴权、心跳测速与指数退避重连；配色清爽克制，无杂乱边框（直接支持终端鼠标划选复制），顺滑双线进度条 `━/─` 彻底规避 SSH 空心方块，自动适配明暗终端、非 TTY 去色、`--no-color` 与 `--ascii` 降级。
* **极简短命令 + 缺参行内模糊选择（`internal/cli/cmd` / `internal/cli/forms`）**：完整对齐 Web 控制台全部功能（`st`/`ls`/`add`/`pause`/`resume`/`probe`/`cut`/`rm`/`flags`/`stats`/`up`/`hist`/`hl`/`log`/`ck`/`ext`/`pose`/`cfg`/`ctl`/`use`/`profile`/`completion`）；高频父命令不带子命令直接输出核心视图，单主播/平台/Profile/系统控制等命令不写目标时在当前终端行内自动弹出带关键词过滤的模糊选择列表；所有写配置路径均采用 Read-Modify-Write 与回读核对，`cfg` / `ck` 默认全脱敏（含 `--json`）。
* **原生交互式命令提示符（REPL，不占全屏）**：无参运行 `ucli` 在原生终端流里进入 `ucli (profile) ❯ ` 提示符，支持 UTF-8 中文行内编辑、`Tab` 智能补全（短命令/子命令/Flag/在线主播/Profile/配置键）、`↑/↓` 持久化历史、`Ctrl+C` 仅中断当前监控流回到提示符，输出可自由滚屏复制。
* **服务端只读接口与构建集成**：新增 2 个只读 GET 路由（`GET /api/v1/builtin_recorder/tasks`、`GET /api/v1/stats/trend`）供 CLI 一次性快照拉取（旧版服务端 404 时客户端自动回退 WS 首帧）；`build.sh`、`build.bat` 与 GitHub Actions CI 矩阵同步构建并发布 `ucli` 静态单文件产物。

#### 🐳 新增纯 Go 多阶段 Docker / Docker Compose 部署支持
* **开箱即用容器化配置**：新增多阶段 [`Dockerfile`](Dockerfile)（`CGO_ENABLED=0`，兼容 `linux/amd64` 与 `linux/arm64`）、[`docker-compose.yml`](docker-compose.yml)、[`docker/entrypoint.sh`](docker/entrypoint.sh) 与白名单式 [`.dockerignore`](.dockerignore)，运行层内置 `uploader`、`ucli`、`ffmpeg`/`ffprobe`、`procps`、文泉驿中文字体、`tini` 与 `/api/v1/sec/pubkey` 健康检查。
* **生产安全与持久化细节**：`stop_grace_period: 30s` 对齐录制 `15s` 优雅停机窗口防坏片；支持 `PUID`/`PGID` 非 root 降权运行（不对海量录像目录递归 `chown`）；整目录挂载 `/app/work` 保障 `config.json` / `builtin_urls.txt` 原子写与热重载，持久化 `ucli` 登录态，并默认配置 `host.docker.internal` 映射以互通宿主机 OpenList 与代理；补充完整 Docker 部署与裸机迁移指南至 [`docs/deployment.md`](docs/deployment.md)。

#### 📝 文档整理
* 修正 `README.md` 已合并 `pose-gate` 分支说明并修复失效文档链接。

### [v2.6.0] - 2026-12-07 (OpenList Custom Root, Danmaku XML/ASS & Recorder Hardening)

#### ☁️ 自定义 OpenList 远端上传根目录（Fixes #3）
* **解除 `/home` 固定前缀**：新增 `config.json` 字段 `remoteBasePath` 与启动参数 `-remote-base`（默认 `/home`，100% 兼容存量配置），支持任意 OpenList 存储挂载路径（如 `/百度网盘`、`/115网盘`、`/OneDrive`、`/` 等），自动归一化反斜杠与尾斜杠并规避重复拼接 `_safe_uploads`。
* **全链路热生效**：`uploader.Pipeline` 支持动态读取 `SafeBaseDirFunc`，录像、截图、高光与弹幕均走同一路径生成入口，在 Web 后台修改后立即生效无需重启。
* **路径预检与明确报错**：新增 OpenList `/api/fs/get` 路径探测与 `/api/v1/config/check-remote-path` 接口；Web「设置 → 上传与引擎 → 引擎对接」新增「远端上传根目录」输入框、实时上传前缀预览与一键「检测路径」按钮；上传遇 `storage not found` 时日志与告警自动给出可执行的排查指引。

#### 💬 轻量弹幕旁路录制、自动 ASS 滚动字幕与高光三因子融合
* **纯 Go 零新依赖弹幕引擎（`internal/danmaku`）**：支持抖音（`/webcast/im/fetch/`，复用内置 `a_bogus` + Protobuf + gzip，免外挂签名服务）、B 站（WS zlib 多包解包）与 Twitch（匿名 IRC WS，复用海外代理），旁路完全解耦，异常自动退避绝不影响主录制。
* **同名 `.xml` + 自动 `.ass` 滚动弹幕字幕**：按分片对齐落盘标准 B 站格式 `.xml`，分片切换或停录时纯 Go 毫秒级自动生成同名 `.ass` 滚动弹幕字幕（自动探测横/竖屏分辨率归一化画布、防重叠分轨算法、顶部安全区不遮挡主体、UTF-8 BOM 兼容 Windows PotPlayer / VLC / mpv / Infuse / Kodi）。
* **上传策略与高光融合**：新增全局开关 `danmaku_enable` / `danmaku_upload`、单主播三态控制（跟随全局 / 强制开启 / 强制关闭）与实收弹幕计数；`highlight_danmaku_weight`（默认 `0`，保持既有双因子基线不变）支持将弹幕爆发密度作为高光切片第三因子融合打分。

#### 🎯 直播标题关键词过滤与录制引擎 7×24 加固
* **直播标题抓取与关键词黑名单**：补全 B 站开播标题抓取，支持全局 `title_block_keywords` 与单主播专属过滤词（如 `回放,带货,挂机,睡觉`），命中时状态置为「标题已过滤」跳过不录，标题变化后自动恢复。
* **7×24 稳定性与可观测性**：修复 `.flaw` 坏分片隔离与清理、花屏重录误报下播、目录体积 30s 缓存、`builtin_urls.txt` 原子写与 `flawTick` 防重入；新增假死流/零增长看门狗、录制中磁盘溢出切盘与 1GB 红线、海外平台代理 `overseas_proxy`、Cookie 更新即时复检、`probe_now` / `cut_now` 快捷指令及实时码率 / 标题 / 自愈统计展示，并修复控制台 WS `builtinTasks` 原地合并遗漏字段的问题。

#### 🚀 标准化发版流程
* 新增跨平台 SemVer 发版脚本 [`scripts/release.ps1`](scripts/release.ps1) / [`scripts/release.sh`](scripts/release.sh) 与发版规范 [`docs/release.md`](docs/release.md)，自动执行版本校验、隐私扫描、全量单测、跨平台构建、附注 Tag 与推送。

### [v2.5.11] - 2026-11-09 (Highlight Throughput Fixes & Publish Feature Removal)

#### 🔧 高光分析产能修复（2026-11-08 线上实测后动手，已部署生产服务器）
* **同一份录像不再分析两遍**：TS→MP4 封装会把切片换个名字，而分析状态按完整路径记账，于是 `.ts` 一遍、`.mp4` 一遍（线上状态文件 5,861 条里 839 组成双）。状态键改为「去扩展名的切片标识」，历史数据载入时自动折叠（实测 5,867 → 5,027 条），今日统计也不再重复计数。
* **扫描不再碰转换残壳**：已有同名 `.mp4` 的 `.ts` 直接跳过 —— 它马上会被上传流程删掉，去解一遍只是白跑解码或换来一次失败。
* **删原 TS 前先问高光**：`Pipeline` 的 TS→MP4 分支原来无条件 `os.Remove(原TS)`，绕过删源钩子，会把正在分析的切片抽走（线上单日 35 次 `No such file` 的来源之一）。现统一走 `removeIfAllowed`。
* **姿态门不再吃光裁切预算**：probe / 姿态门 / 裁切此前共用一条 60 分钟超时，慢门能把第一段裁切饿死（实测 `抽取第 1 段失败: context deadline exceeded`，一次白烧一个 worker 小时）。现在三段各有 25/20/15 分钟预算，门超时按「未判段放行」交回。
* **飞行中去重按内容而非路径**：换封装后同一份录像的两条路径曾同时在两个 worker 手里、写同一个 `_highlight.mp4` 产物（一边上传一边被覆写）。去重键统一到切片标识。
* **「只传高光」跟随单主播三态**：`shouldSkipUpload` 原来只看全局开关，而线上是「全局关 + 单主播 `高光:1`」，导致标了只传高光的主播原片照传、高光产物一个都没上传。现在按实际生效面判定；高光没接手时自动退回正常上传，不会把原片悬在半空占盘。⚠️ 副作用：只传高光主播的原片从此**真的不再上云**，本地留存受认领 TTL 与兜底清理约束。
* **文案与文档**：磁盘告急日志改报真实阈值（原写死「低于 5GB」，实际是 `max(min_free_gb, 5)`）；`highlight_source_retention_days` 文档默认值 3 → 7（与代码一致）。
* **最近判定缩略图恢复（2026-12-07 审查修复）**：状态键去掉扩展名后，「最近判定」给出的片名不带后缀，`HighlightThumb` 按名找源片必然 404。查找抽成 `highlightFindSource`：片名无扩展名时补试 `.ts` / `.mp4`；缩略图缓存改为先于源片存在性检查（认领片分析完即删，此前分析期间抽过的图再也取不到，与函数注释的承诺相反）。
* **高光队列卡状态按实际生效面判定（2026-12-07 审查修复）**：`/highlight/live` 的 `enabled` 只看全局开关，线上「全局关 + 单主播 `高光:1`」下卡片显示「高光未开启」且不统计积压。改为「全局开，或缓存里有生效的目标目录」；只读缓存不触发重建，全关时不会每份快照都去 walk 主播目录。
* **源片抽帧加 60 秒超时（2026-12-07 审查修复）**：`highlightExtractFrame` 跑在 `HighlightThumb` 的全局锁里，ffmpeg 一旦卡死，后续缩略图请求会全部挂起。
* **审查修复的验证**：`go build` / `go vet` / `go test ./...` 全绿，Linux `CGO_ENABLED=0` 交叉编译通过；新增 3 个回归用例（`TestHighlightFindSource` / `TestHighlightSnapshotEnabledFollowsEffectiveTargets` / `TestValidateArchiveParams`）与 1 个真实 ffmpeg 门控用例 `TestHighlightThumbE2E`（需设 `HIGHLIGHT_E2E_FFMPEG`，默认跳过；覆盖按名找源片、缓存先于源片存在性、60 秒抽帧超时）。
* **验证**：`go vet ./...` / `go test ./...` 全绿（新增 7 个回归用例）；服务器 CGO 构建通过并换装，线上实测状态文件折叠生效、残壳不再进入分析队列、正在分析的 `.ts` 在转换时没被抽走。

#### 🗑 移除站内 B 站自动投稿功能
* **删掉什么**：投稿队列与 worker（`internal/app/publish.go` 约 1000 行）、4 个 `/api/v1/bilibili/*` 接口、控制台「B站投稿」整页（侧栏入口、统计卡、配置表单、队列表格、候选/封面弹窗、`.bili-*` 样式与 10 秒轮询，`web/index.html` 净减 846 行）、只为投稿渲染标题服务的状态字段（`start_sec` / `end_sec` / `score`）与 `highlightOutputs()`，以及 README / AGENTS / 架构文档里的投稿描述。
* **用户能感知到什么**：侧栏少一项、设置页少一节；高光产物照常进上传队列，其它功能不变。自动投稿其实早在 2026-09-27 就停了，这次是把停用的外壳拆干净。
* **保留什么（重要）**：`internal/bilibili` 客户端包与 `config.json` 的 `bilibili` 段保留给手动 CLI `cmd/bpublish`（上传单条视频并投稿）；`handleConfig` 保存时回填该段，避免控制台点一次保存就把 CLI 凭据洗掉（已加回归用例锁住）。`builtin.cookies.bilibili` 是 B 站**录制**用的 Cookie，与投稿无关，未受影响。
* **`cmd/bpublish` 两处修正（2026-12-07 审查修复）**：`-dry-run` 原先仍会上传封面，现在止步于登录态与参数校验；标签为空、转载缺来源、版权取值非法改为在上传前本地拦截（此前要等整个视频传完才被 B 站拒绝）。
* **验证**：`go build ./...`（含 `cmd/bpublish`）、`go vet`、`go test ./...` 全绿；无头浏览器逐页巡检 9 个页面，`pageerror` 0、`console.error` 0，侧栏已无「B站投稿」且各页渲染正常。

### [v2.5.10] - 2026-10-26 (Global Upload Rate Limit)

#### 🚦 上传限速改为全服务共享配额
* **现象**：家宽上行被上传持续打满（实测 26–32 Mbps），录制拉流、控制台和 SSH 一起变卡。服务启动参数明明是 `-rate=10`（10 MB/s），看起来在限速，实际毫无上限。
* **根因**：限速写在 `ProgressReader.Read` 里，按**每个上传连接各自 sleep**。`-workers` 为 N 时总上限 = N × rate，10 个 worker 就是 100 MB/s；而且 10 MB/s（80 Mbps）本身就远高于线路带宽，"限制"等于没设。
* **修复**：`internal/ratelimit` 新增共享令牌桶 `Limiter` / `WaitShared`，所有上传连接从同一个桶取配额，`-rate` 语义变为**整个进程的总上限**。等待采用预支式（锁内扣减、各自 sleep），不会同时醒来抢配额；速率切换先按旧值结算再收敛 burst，降速不会一次性放行。
* **线上调整**：`-rate` 10 → 3（3 MB/s ≈ 24 Mbps，约等于 30 Mbps 上行的 80%），`-workers` 保持 5。
* **实测**：两个大文件并发时各自 1.35–1.5 MB/s、合计 2.85 MB/s，与配额吻合；改动前后总上行由 26–32 Mbps 降到 24 Mbps 档。
* **注意**：上传链路是 `uploader → openlist → 云端`（openlist 在 172.17.0.2）。限速作用在供给端，openlist 缓冲后出网仍会有短时突发；要严格卡物理层需另在 openlist 容器出口加 tc。
* **验证**：新增 4 个单测（不限速直通 / 单连接限速 / 并发共享配额 / 降速抑制突发），`go test ./internal/ratelimit/... ./internal/app/... ./internal/remote/...` 全绿，`CGO_ENABLED=0 go build ./...` 通过；服务器 CGO 构建换装后 `:8888` 返回 200。

### [v2.5.9] - 2026-10-21 (Disk Deadlock Fix & Stability)

#### 💾 高光源片"只进不出"死锁（线上事故）
* **现象**：65G 录制盘三天写满（日均 8–9G），本地堆了 26G 已上传的源片；磁盘写满后 XFS 连 inode 都分配不出来，ffmpeg `Failed to open segment ... No space left on device`，录制全线失败。上传链路本身没有故障（`[UPLOAD][DONE]` 正常），坏在**源片永远不删**。
* **根因一：认领时间被每轮扫描刷新**。`highlightClaim` 每次调用都 `Store(time.Now())`，而上传扫描每 2 分钟就会扫到同一文件 —— 2 小时的 `highlightClaimTTL` 被无限续期，`highlightReapStaleClaims` 一次都没触发过。改为 `LoadOrStore`，首次认领时刻不可变。
* **根因二：失败次数没有硬上限**。线上坏片 `attempts=306 / rounds=0`，而"真定论"只认 `rounds >= 3`，于是永远不算定论、源片永远不释放。新增 `highlightEntry.Total`（跨轮不清零）与累计 12 次硬上限，`highlightConcluded` / `highlightCanRetry` 同步判定。
* **根因三：损坏文件被反复重试**。缺 `moov` 的 mp4 重试多少次都一样，单片白跑 300+ 次 ffmpeg。新增 `highlightPermanentFailure` 识别 `moov atom not found` / `Invalid data found` / `could not find codec parameters`，**一次判死**（直接推到轮数上限）。
* **根因四：磁盘告急时高光不让路**。新增 `highlightDiskTight()`（阈值 = `max(min_free_gb, 5GB)`）：告急时 `highlightClaim` 直接放行删源，回收 TTL 从 2 小时压到 10 分钟。取舍明确 —— **盘满时高光主动让路保录制，空间恢复后自动恢复**。
* **回归测试**：新增 5 个用例（认领时间不被刷新 / 告急让路 / 短 TTL 回收 / 累计失败定论 / 坏片一次判死），`go test ./...` 全绿。
* **现场处置**：清理 Go 模块缓存、旧部署备份与断流残片，可用空间 20K → 11G；`save_path_fallbacks` 指向 `/opt/rec_fallback`、`min_free_gb=10`，新录制在空间紧张时自动切盘。

#### 🛠 稳定性修复
* **WebSocket 客户端通道竞态**：Hub 广播、慢客户端踢除、Unregister 三处可能同时操作 `send`，裸 `close` + 裸 `send` 会触发 `close of closed channel` / `send on closed channel`，而 `Hub.Run` 没有 recover，等于进程级 panic。改为 `sendMu + closed + closeOnce`，投递与关闭判定同锁内完成，关闭幂等。
* **持久化协程上下文竞态**：`AppCtx` 原先在 `manageWorkers` 协程里赋值，`dirStatusPersistLoop` / `successLogPersistLoop` 在另一协程读取；调度顺序不定时拿到 nil，stop 通道永不关闭 —— 协程泄漏且停机丢失最后一批成功记录。改为 `Run` 在启动任何依赖它的协程前同步创建。
* **队列 pending 重复扣减**：`Queue.Drop` 在 `Dequeue` 已扣过的情况下又扣一次，暂停期间 `pending` 会被扣成负数并灌进控制台「等待任务」计数。

#### 🔬 分析工具
* **VideoMAE 特征探测（`hleval videomae-probe` / `videomae-prep`）**：为高光判定提供语义级特征通路，直接对切片抽帧跑编码器导出向量；纯 Go 构建由 `videomae_probe_nocgo.go` 提供桩，保证静态编译不受影响。

#### 📚 文档
* README 重写「下载即用」与最新功能（花屏检测、存储护栏、死锁修复、日志分页），修正 `pose-gate` 分支说明与训练触发方式（已改为手动/定时）。
* `docs/configuration.md` 补充 `builtin` 段完整字段表（落盘/存储护栏、花屏检测、高光与姿态门）。

---

### [v2.5.8] - 2026-10-09 (Chroma Flaw Detection & Auto Re-record)
#### 🩺 画面异常检测 (Chroma Flaw Detection)
* **花屏（色度丢失）检测与自动重录 (`internal/recorder/builtin_flaw.go`)**：录制走 `-c:v copy` 直通落盘，ffmpeg 全程**不解码视频**——上游推流端编码异常或网络丢包导致参考帧缺失时，坏数据被原样写进 `.ts`，**ffmpeg 不报任何错**，播放时表现为整块绿/紫/粉色度丢失（俗称花屏），整段录像报废。新增检测协程：周期性从当前分片**尾部读 12MB** 交 ffmpeg 抽帧（`fps=1,scale=64:36,rawvideo`），取最靠近文件尾部的 3 帧统计「异常纯色像素占比」——正常画面几乎不可能整帧纯色，而色度丢失恰好就是整帧纯色。实测标定：正常直播 0.000 / 绿幕直播间（20% 人物）0.792 / 整屏绿屏 1.000，阈值 0.9 可将三者完全分开。
* **命中后的动作**：`log` 仅记录日志（不改动文件）；`restart` 立即向 ffmpeg 发送优雅收尾并**重新拉流**（复用配置重载通道，不走 30 秒断流退避、不误报下播），命中分片改名 `xxx.ts.flaw` **保留**（不删除，便于排查成因；后缀非 `.ts`，不会被上传/高光/统计流程收走）。单场自动重录上限默认 3 次——上游推流端编码坏了时重连无效，必须设上限防死循环。
* **配置项**（`builtin` 段，默认关闭）：`flaw_detect_enable` 总开关、`flaw_detect_action`（log/restart）、`flaw_detect_interval`（默认 30 秒，下限 10）、`flaw_detect_ratio`（默认 0.9）、`flaw_max_restarts`（默认 3）。开关/动作/阈值/上限**均热生效**，无需重开会话。
* **控制台适配**：引擎设置「基础设置」新增「画面异常检测」区块，含总开关与展开后的命中动作、检测间隔、异常占比阈值、单场最多重录，并提示 `.ts.flaw` 保留语义。

#### 📱 移动端适配 (Mobile)
* **运行日志页窄屏可读性修复**：390px 下日志条目是三列 flex（时间戳 | 级别 | 消息），时间戳与级别均为 `flex-shrink: 0`（合计占 ~197px），消息列只剩 ~110px，每行仅容 8~10 个字符、完全无法阅读。≤600px 改为堆叠布局：时间戳+级别一行、消息另起一行占满宽度，条目间加虚线分隔；同时把 `word-break: break-all` 换成 `overflow-wrap: anywhere`，避免正常中文词组被硬断。
* **添加监控输入框 placeholder 截断修复**：390px 下平台选择器（`min-width:104px`）与链接输入框并排，输入框只剩 ~244px，占位文案被截成「…按 Enter 快速添」。≤600px 让 `.qc-row` 纵向堆叠、子元素全宽。
* **顺带修复两处 CSS 文件损坏**：`.drop-enter-active` 选择器丢失导致下拉过渡动画整条规则失效；动效段落注释的 `/*` 丢失使注释文本裸露在样式表中（可能吞掉后续规则）。
* **高光判定卡标题断行修复**：`.card-title` 是 flex，图标 + 标题文字 + `.mini` 描述三个 item 并排需 ~406px，390px 下只有 ~326px，标题被压断成「高光判定·实时」/「队列」。窄屏改为标题独占一行、描述另起一行并对齐到标题文字。
* **页头工具栏未占满修复**：4 个按钮并排需 ~364px，`flex-wrap` 折成 3+1，第二行只剩「批量添加」+ 右侧大片空白。窄屏改两列网格，按钮平分宽度。
* **工具栏奇数按钮落单修复**：两列网格下奇数个按钮会落单（总览页 5 个 → 排 3 行，末行只占一格、右侧留空）。用 `:last-child:nth-child(odd) { grid-column: span 2 }` 让落单按钮跨满两列。
* **「最近判定」日期被截断修复**：`.hlq-done-strip .dmeta` 的 `max-width: 88px` 装不下「未检出 · 09-30 22:28」（约需 100px），时间被省略号截掉。窄屏改为 `max-width: 96px` + `white-space: normal` 允许折行，实测 6 条元信息 0 条截断。
* **任务列表主播名换行修复**：主播列宽 24%（≈115px）装不下「80px 预览图 + gap 11px + 名字」，长名字（如「闲闲饭。（孤独的羊）」）被折成两行。移动端列宽提到 42% + `.fname` 单行省略（模板已有 `:title`，悬停可看全名）。
* 勘察方式：`_diag/mobile_probe.mjs`（**半真实环境**：复用真实的 326 行主播名单与上传历史数据、主播全部 `#` 暂停不会录制 + Edge CDP，多视口 × 多页面截图 + 水平溢出探测），覆盖 10 个页面 + 设置弹窗；390/768 两视口水平溢出均为 0，侧栏抽屉与菜单点击自动收起均正常。任务列表的真实数据状态（324 个任务、6 条最近判定）也已纳入核对。

#### 🔧 其他 (Misc)
* **`apiRecorderConfig` 白名单更新补映射**：该接口是逐字段白名单式赋值（非整体替换），新增配置项必须同步加映射，否则前端保存的字段会被**静默丢弃**（页面显示正常但后端不生效）。
* **新增单测与集成测试**：`analyzeFlawFrame` 纯色判定、`latestBuiltinSegment` 筛选、`readTail` 边界、坏分片改名、标记与计数生命周期；以及直接驱动 `RecordStream` 拉本地限速绿屏流的**录制链路集成测试**，验证「检测命中 → 打断会话 → 坏分片标记」全链路（实测 15.5s 内完成）。
* **修复两个 Windows 专属陷阱**：①抽帧探测中「先写满 stdin 再读 stdout」会因输出管道缓冲满而双方互等，**Windows 上表现为 `exit status 1` 且 stderr 为空**，极难排查，改为写读并发；②`os.ReadDir` 返回的 `DirEntry.Info()` 对**正在写入**的文件报 `size=0`（Linux 用 lstat 实时、不受影响），会导致正在录制的分片被大小过滤跳过、检测静默失效，改用 `os.Stat`。

---
### [v2.5.7] - 2026-09-23 (Disk Hygiene & Source Retention)
#### 🧹 磁盘治理 (Disk Hygiene)
* **源片兜底清理接线上 (`highlight_source_retention_days`)**：这个配置项此前只有定义和默认值（7 天），**没有任何调用点**，等于从未生效。现由 `highlightSweepExpiredSources()` 每小时扫一遍录像根目录，删除 mtime 超过保留期的源片；显式配 `0` 或负值可关闭。它专门兜住正常路径碰不到的三类文件：**上传反复失败重试耗尽的**、**高光分析队列永远排不上队的**（`findStableClips` 按 mtime 倒序，新片永远插队，老片会饿死）、**主播已从名单移除留下的孤儿目录**。取舍与 `highlightClaimTTL` 一致：宁可漏掉一个没传出去的源片，也不让磁盘被吃满。
* **删源判定放开名单限制**：`highlightShouldDeleteSource(claimed, concluded, uploaded, onlyTarget)` —— 被 pipeline 认领的必删；「只传高光」主播的原片靠「有无定论」判定（它们不进上传流程，哈希库里永远没有记录，苛求上传凭证会导致永远删不掉）；其余原片必须有上传凭证（哈希库命中）才删。失败未达重试上限的一律保留。
* **删除安全闸**：`highlightSourceUploaded` 用秒传哈希库（`hashstore.FileHash` + `HashDB.Exists`）确认「是否已上传成功」。哈希是上传成功那一刻写进库的，命中即代表网盘已有副本，本地才敢删 —— 避免高光分析跑在上传流程前面时把还没传出去的原片删掉（历史上正是因此导致 0 产出）。
* **排序语义反转：`findStableClips` 由 mtime 倒序改为正序（最老的先分析）**。倒序时每轮都从最新的一片扫起，而单轮预算只有 3 个、单片分析要 4.5 分钟，只要录制速度 ≥ 分析吞吐，老切片就被新片无限插队、永远轮不到 —— 线上实测积压 20+ GB 且高光零产出（昨日切片当天就饿死）。正序保证先录的先分析，队列不再无限增长；代价是新切片要排队尾，高光产出滞后。配套新增兜底清理覆盖「排不上队最终被放弃」的文件。
* 新增单测：`TestHighlightSweepRoots`（只删超期源片，高光产物/截图/未超期一律不动）、`TestHighlightSweepRootsKeepsFilesNewerThanCutoff`（保留期长于文件年龄时零误伤）、`TestHighlightShouldDeleteSource` 扩到 8 条用例。

---
### [v2.5.6] - 2026-09-23 (Highlight Clipping & Session Persistence)
#### 🌟 高光切片系统 (Highlight Clipping)
* **核心分析引擎 (`internal/highlight`)**：录制切片落盘后离线分析，按「画面运动量 + 音频能量」双因子自动裁出活跃片段。权重默认 0.8/0.2 偏向运动量——实测跳舞直播里音频与「跳舞」负相关（主播跳舞时停止说话）；综合分经滑动平均平滑后按 z 分自适应判定（非绝对量纲），支持灵敏度阈值、最短/单个最长时长、每切片产出上限、相邻候选段合并间隔等参数（`highlight_*`，平滑窗口与阈值需联动调整，配置注释已说明）。
* **判定链路与删源安全**：ffmpeg 抽帧提特征 → 评分 → 高光片段落盘至「主播目录/&lt;日期&gt;/高光」；上传 pipeline 新增 `BeforeRemove` 删除回调，原片删除前必须经高光模块判定（被认领/有定论/有上传凭证），杜绝「高光还没跑完原片先没了」；未开启上传的实例（采集/训练机）不执行清理，本地即唯一副本。
* **「只传高光」模式**：开启后该主播原片不上传、远端只收高光片段，高光分析结束（含未检出）后原片从本地删除；截图照常上传。全局开关（引擎设置）+ 单主播「高光:1/0」「只传高光:1/0」两级覆盖，经名单后缀持久化、热重载即时生效；高光是离线后处理，修改不中断录制。
* **控制台适配**：引擎设置新增「高光切片」区块（自动提取/只上传高光开关 + 灵敏度阈值、最短、单个最长、每片最多几个四个参数，均带默认值 tooltip）；任务详情抽屉新增单主播高光覆盖，保存即时生效。
* **离线评估工具 (`cmd/hleval`)**：对已录切片批量跑判定并输出 Precision/Recall/F1，用于参数校准与算法迭代。真留一切片下 F1 由 0.584 提升至 0.717（+23%，零代码纯调参），加入主播历史基线后达 0.779；训练素材判据与迭代进展见 `docs/highlight-accuracy-plan.md` / `docs/highlight-progress.md`。
* 新增单测：`features`/`score`/`probe` 三模块单测 + e2e 端到端用例，配置默认值与热重载回写测试，pipeline 删源回调测试。

#### 🔐 会话持久化与鉴权 (Session Persistence)
* **令牌 30 天 + 落盘持久化**：控制台登录令牌 TTL 由 24 小时延长至 30 天（日常要看的页面，隔天打开不再要求重输密码），并落盘 `<dataDir>/sessions.json`，进程重启（含每次部署）后依然有效。
* **改密踢会话**：sessions.json 同时记录账号密码摘要（SHA-256 + 固定盐指纹），一旦修改账号或密码，全部历史会话立即作废——令牌跨重启存活后，改密码必须能踢掉旧会话。
* **会话 Cookie 白名单**：登录时同步下发 `upload_session` Cookie；浏览器原生请求（`<img src>` 封面、`window.open` 下载）无法附加 Authorization 头，故封面图反代与日志下载两个只读接口允许凭 Cookie 通过，其余 `/api/` 接口仍一律要求 Bearer 令牌——把 Cookie 例外收窄到明确的只读面，避免引入 CSRF 面。
* 新增单测：`api/http/auth_test.go`（Cookie 白名单边界）与 `internal/auth/session_persist_test.go`（落盘/重启恢复/改密作废）。

#### 🔧 其他 (Misc)
* 任务状态跳变时打点 `[STATUS]` 日志（旧状态 → 新状态 + 调用点），排查状态机问题不再靠猜。

---
### [v2.5.5] - 2026-09-14 (Per-Task Segment Duration)
#### 🌟 核心特性 (New Features)
* **单主播切片时长覆盖 (Per-Task Segment Duration)**：任务详情抽屉新增「切片时长（分钟）」，录满该时长就自动切分为下一个文件，**录制不中断、不丢帧、不漏录**；留空/填 0 表示跟随「引擎设置」里的全局自动分片时长。名单行支持 `切片:分钟` 后缀并持久化，修改后录制中的会话自动按新时长重开一次（走配置重载通道，不误报下播）。
* **切片语义与「最长录制时长」明确分离**：切片（`切片:` / `segment_time`）是「录多久换一个文件」，由 ffmpeg 原生 `-segment_time` 在同进程内完成；最长录制时长（`录制时长:` / `max_duration`）是「一场最多录多久」，录满即整场收尾。两者可独立配置、互不覆盖，前端抽屉上下相邻展示并各有独立 tooltip 说明。

---
### [v2.5.4] - 2026-09-13 (Cookie Health & Recording Window & Stats)
#### 🌟 核心特性 (New Features)
* **Cookie 失效检测与主动告警 (Cookie Health Monitor)**：B 站（nav 接口 isLogin）与 Twitch（OAuth validate）每 30 分钟权威探活；全平台（含抖音/快手/Soop）基于监控解析结果的「连续 12 次平台级报错」被动检测，疑似失效即经微信/TG 推送「Cookie告警」，恢复自动通知。健康状态经 `/builtin_recorder/cookies/health` 下发，Cookie 面板徽标显示 正常/疑似失效/已失效（标红），探活网络失败不覆盖已有结论，杜绝误报。
* **按主播定时录制窗口 (Per-Task Recording Window)**：任务详情抽屉新增「录制时段」（HH:MM-HH:MM，支持跨午夜如 20:00-02:00，按服务器本地时间），名单行 `时段:` 后缀并持久化。窗口外只探测不调用平台接口；录制中途跨出窗口优雅收尾（状态「非录制时段」），窗口再次打开后自动续录；修改即时热生效，无需重开会话。
* **录制统计 (Recording Stats)**：新增 `/builtin_recorder/stats` 接口按「主播/日期」目录聚合累计体积、文件数与近 14 天趋势（截图归档不计入，60 秒内存缓存防 IO 拖垮）；控制台录制页新增「统计」入口，弹窗内展示总量卡片、每日趋势与主播占用 Top 条形图（纯 CSS 实现，移动端友好）。

---
### [v2.5.3] - 2026-09-13 (Per-Task Quality & Duration & Screenshot Clarity)
#### 🌟 核心特性 (New Features)
* **单主播画质覆盖 (Per-Task Quality Override)**：每个直播间的任务详情抽屉新增「录制画质」选择（跟随全局 / 原画蓝光 / 高清 / 标清），名单行支持 `画质:uhd|hd|sd` 后缀并持久化；监控循环按单主播覆盖值拉流取档，变更后录制中的会话自动按新画质重开（不误报下播）。
* **单主播最长录制时长 (Per-Task Max Duration)**：任务详情抽屉新增「最长录制时长（分钟）」，录满后向 ffmpeg 发送优雅收尾指令并安全落盘，本场直播不再续录，主播下播后自动恢复常规监控；录制中修改即时热生效（调小立即收尾、调大/清零立即解除），名单行支持 `录制时长:分钟` 后缀；前端新增「已录满上限」状态展示。
* **单主播配置全量落盘兼容**：画质与时长覆盖同录屏/截屏/截图间隔/水印一样写回 `builtin_urls.txt`，重启与热重载均不丢失。

#### 📸 截图清晰度优化 (Screenshot Clarity)
* **抽帧窗口扩容**：旁路截图的 TS 尾部读取窗口由 5MB 提升至 12MB，覆盖 10Mbps+ 原画流约 1~2 个 GOP，确保尾部必有干净 I 帧可抽，高码率原画流不再因找不到 I 帧而退化为糊帧。
* **关键帧重试防花屏**：抽帧兜底路径改为先用 `-skip_frame nokey` 仅解码关键帧出图，避免旧逻辑直接从 GOP 中段起解造成花屏/糊块；仍失败才退回首帧兜底。
* **烧录水印画质提升**：视频水印重编码 CRF 由 26 提升至 23，截图与录像不再因过度量化同步发糊（仍保持 ultrafast + 双线程的实时性约束）。

---
### [v2.5.2] - 2026-09-12 (Bilibili & Twitch Support)
#### 🌟 核心特性 (New Features)
* **新增 B 站直播录制 (Bilibili Recorder)**：接入 `xlive getRoomPlayInfo v2` 接口，自动拼装 FLV 直链（host + base_url + extra），按 `accept_qn` 就近匹配画质档位；主播名与头像走 `live_user Master/info`，头像经内置图片代理回显。支持 `b23.tv` 分享短链自动跳转解析（添加入口 + 监控循环双保险），短号房间自动映射真实房间号。配置 SESSDATA Cookie 可解锁原画等登录档位。
* **新增 Twitch 直播录制 (Twitch Recorder)**：走 GQL 公开接口查询开播状态（原生 query + PlaybackAccessToken 持久化查询，与 streamlink 同款哈希），usher 签发主 m3u8 后按带宽挑选 h264 分档（uhd/hd/sd 三档就近映射），AV1/HEVC 频道自动回退可用编码。GQL 请求遵守标准 `HTTPS_PROXY` 环境变量，ffmpeg 拉流同步透传 `-http_proxy`，国内部署经代理即可录制；配置 OAuth Token 可录制受限/成人频道。
* **平台工厂收敛 (Platform Registry)**：新增 `NewBuiltinPlatform` 统一平台构造工厂，替换散落在 Web API、配置热重载、启动加载与 Telegram Bot 中的 8 处 switch 注册，后续扩展新平台只需实现接口 + 工厂登记一行。
* **前端与 Bot 全量适配**：Web 控制台单条/批量添加下拉、Cookie 设置面板新增 B 站与 Twitch 项；Telegram Bot 快速添加帮助文案同步更新。

---
### [v2.5.1] - 2026-08-30 (Security Audit & Stability Hotfix)
#### 🔐 安全审计修复 (Security Audit)
* **全站 API/WS 强制登录鉴权 (Mandatory Authentication)**：修复了登录令牌签发后从未被任何接口校验、整个控制台处于无鉴权裸奔状态的严重漏洞。现全站挂载 `authMiddleware` 强制认证中间件，所有 `/api/` 与 `/ws/` 通道必须持有合法令牌，公开面仅保留登录接口、密钥协商接口与静态资源。令牌升级为 `crypto/rand` 256 位高熵随机值，24 小时 TTL 自动吊销，注销即时失效；WebSocket 握手改为 `?token=` 传参，前端 401 自动登出回登录页。
* **登录链路全面加固 (Login Hardening)**：口令比对改用常数时间算法，杜绝时序侧信道逐字节猜解；新增防爆破熔断，连续失败 10 次锁定 5 分钟。支持通过 `config.json` 的 `dashboardUser`/`dashboardPass` 自定义控制台凭据（该字段不通过 API 回显、不被配置接口覆写），启动时检测到默认弱口令 admin/admin 将打印高危告警。废弃旧版可预测的 `dash-token-时间戳` 静态令牌。
* **图片代理 SSRF 防火墙 (SSRF Guard)**：修复 `/api/v1/builtin_recorder/proxy_image` 可被用于探测内网与云元数据的漏洞。现仅允许 http/https 协议；专用 HTTP 客户端在建连前校验全部解析 IP，命中环回/内网/链路本地/组播网段立即拒绝，并以校验后 IP 直连杜绝 DNS 重绑定绕过；响应体限流 10MB，移除通配 CORS 头。
* **密钥协商容量熔断 (Key-Pool Circuit Breaker)**：未鉴权的密钥协商接口新增 4096 会话池上限，阻断匿名高频协商耗尽内存的 DoS 攻击面。
* **源码敏感信息清理 (Secret Cleanup)**：移除默认配置中硬编码的远端 SSH 口令，新初始化环境不再内置真实凭据。

#### 🔧 核心修复与稳定性 (Bug Fixes & Stability)
* **内置引擎初始化空指针崩溃修复 (Nil-Pointer Crash Fix)**：修复 `GetBuiltinRecorderTasks` 与 `BuiltinRecordStream` 在配置未加载完成时直接解引用 `builtinConfig` 导致的进程崩溃，统一收敛到带兜底的 `getBuiltinSavePath()`；广播防抖协程调整为配置加载完成后启动，消除启动期竞态窗口。
* **WS 广播防抖聚合 (Broadcast Debouncer)**：新增全局 500ms 聚合窗口的广播防抖通道，多主播状态高并发变更时合并推送，消除广播风暴引发的前端卡顿与状态闪回；任务状态更新改用值拷贝 (Copy-On-Write)，根除指针原地修改导致的脏读。
* **混沌并发压测链路修复 (Chaos & Stress Test Fix)**：WS 万级并发压测改为有界并发握手 + 拒连退避重试，解决瞬间 SYN 洪泛打爆 Windows 回环监听队列造成的误报；新增认证中间件边界、爆破锁定、SSRF 协议拒绝三组安全回归测试与五套单元测试。

---
### [v2.5.0] - 2026-06-05 (QQ Bot & Lock-Free Architecture & Built-in Ultra)
#### 🌟 核心特性 (New Features)
* **全面接管 QQ 机器人体系 (QQ Bot / NapCatQQ)**：原生接入 OneBot v11 标准，完美适配 NapCatQQ。底层引入 Base64 流封包技术，彻底解决了跨 Docker 容器部署时的文件物理隔离难题；构建 JSON-RPC Echo 机制，支持通过 `file_id` 穿透提取并下发更新文件。
* **Telegram 动态相册与退避重连 (TG MediaGroup & Backoff)**：TG 机器人引擎再度进化。新增 MediaGroup 防风控相册聚合发送机制，以及基于 `EditMessageMedia` 的原地幻灯片动态刷新。核心网络层引入**指数退避重连机制**，彻底解决系统启动瞬间无网络导致的崩溃失效问题，并支持通过 TG 交互面板直接修改并持久化保存水印配置。
* **双引擎智能防碰撞护盾 (Dual-Engine Anti-Collision)**：外置扫描雷达与内置录制引擎实现内存级状态互通。当检测到某个主播已被内置引擎接管并正处于“录制中”状态时，扫描雷达将触发智能避让，从源头上防止多路引擎并发写入导致的文件破坏与重复录制。

#### 🚀 性能与架构极致优化 (Performance & Architecture)
* **全局无锁化与低延迟通讯 (Lock-Free & Low Latency)**：彻底废弃底层的 `RWMutex` 读写锁，将核心连接池（`wsClients`）与状态树（`dirStatuses`）全面升级为底层原生的无锁 `sync.Map`。同时针对局域网环境深度调优，强制关闭 WebSocket 的内网压缩（`EnableCompression: false`），用极小的带宽开销换取极致的零延迟数据推流。

---
### [v2.4.1] - 2026-04-17 (Telegram Interactive UI & OTA & Performance)
#### 🌟 核心特性 (New Features)
* **可视化多级交互面板 (Interactive UI Panel)**：彻底重构 Telegram 交互逻辑。引入九宫格主菜单与动态二级菜单，通过 `Inline Keyboard` 实现全按键操控，支持“一键挂起”、“极速恢复”、“画面截取”等功能，告别命令行输入。
* **海量主播分页引擎 (Pagination Engine)**：针对 200+ 以上的大规模主播列表，开发了智能内存分页系统。支持自动排序、翻页导航（上一页/下一页）及状态就地刷新，突破了 Telegram 单条消息 100 按钮的物理限制。
* **OTA CGroup 逃逸更新 (CGroup-Escape Hot Update)**：引入企业级 `systemd-run` 逃逸技术。在执行二进制热替换后，通过独立的临时系统单元触发重启，彻底解决了重启脚本被原 Systemd 进程组连坐杀死的 Bug，并支持重启成功后的 ChatID 定向回执。
* **零指令智能链接嗅探 (Zero-Command Sniffer)**：为机器人注入了链接感知识别引擎。用户只需在聊天框直接发送直播间链接，系统将自动拦截并触发解析挂载流程，实现无缝添加任务。

#### 🚀 性能与架构极致优化 (Performance & Architecture)
* **全链路防假死网络动力引擎 (Anti-Deadlock Network Engine)**：针对旁路由/透明代理环境，注入了自定义的高心跳 `http.Client`。开启 15s 级 TCP Keep-Alive 并缩短轮询超时，主动预防长连接被路由器静默掐断导致的“僵尸假死”现象。
* **MD5 指纹映射系统 (Key Fingerprint Mapping)**：利用 MD5 算法为主播生成 8 位短指纹替代原始超长 URL 塞入按键数据。完美规避了 Telegram 64 字节 Callback Data 限制及 UTF-8 截断导致的 UI 报错。
* **内存级日志秒发 (Memory Log Export)**：直接从系统高性能环形日志队列中实时抽取数据并生成 `.txt` 附件发送，实现 0 磁盘读写损耗的实时日志导出。

---
### [v2.4.0] - 历史更新 (Telegram Bot & Headless Chrome & Performance Ultra)
#### 🌟 核心特性 (New Features)
* **全功能 Telegram 机器人接管 (Telegram Bot Console)**：引入了纯原生的 Telegram Bot 控制台底座。通过绑定专属 `ChatID` 实现严格的安全鉴权。支持通过 `/list`, `/add`, `/pause`, `/resume`, `/status` 等指令实现脱离 Web UI 的全天候极速移动端管控，并内置了针对超长监控列表的“智能分片发送”引擎，突破单条消息字符限制。
* **无头浏览器短链解析 (Headless Chrome Parsing)**：彻底重构短链接解析引擎。引入 `chromedp` 无头浏览器进行深度穿透，完美绕过重定向与前端风控滑块；同时辅以原生 HTTP 客户端作为保底降级策略 (Fallback)，实现抖音等平台短链到真实房间号的 100% 极速无感解析。
* **现代级 PushPlus 微信通知 (Modern WeChat Notify)**：升级了通知模块，全面接入 PushPlus 接口。结合现代化的 SVG 矢量图标与情感色彩体系（科技蓝、现代绿、警示橙、危险红），为开播、下播、系统熔断等关键事件提供高颜值的富文本卡片推送。

#### 🚀 性能与架构极致优化 (Performance & Architecture)
* **O(1) 增量聚合图表引擎 (O(1) Incremental Stats)**：彻底重构了数据大盘的计算逻辑。废弃了每次刷新均需全量遍历五十万条记录的 O(N) 灾难级消耗，改用 `sync.Map` 构建高并发无锁的增量聚合池 (`trendStats` 与 `rankStats`)。微秒级吐出图表数据，彻底铲除了高负载下的 CPU 尖峰卡顿。
* **成功记录脏标记落盘剥离 (Dirty Write I/O Optimization)**：重构了海量成功日志的持久化机制。引入 `successLogDirty` 原子脏标记与独立的 `successLogPersistLoop` 后台守护协程。将全量 JSON 重写操作改为在内存中缓存并在每 15 秒批量合并落盘一次。将磁盘 I/O 压力与 GC 开销降低了数个数量级。
* **HTTP 连接池全局复用 (HTTP Connection Pool)**：为全局 `httpCli` 配置了底层的 TCP Keep-Alive 连接池（`MaxIdleConns` 等参数）。在高频检测与海量小文件通信时，免去了频繁握手挥手的开销，极大降低了网络层的 CPU 与内存消耗。
* **WS 广播长短周期分离 (Slow/Fast WS Broadcaster)**：优化前端 WebSocket 推送性能。将高频变化数据（队列、流量）的 2 秒级快刷新与重度 I/O 数据（硬盘容量、目录遍历）的 10 秒级慢刷新进行分离降级，避免前端雷达高频拉取打满底层 I/O。

#### 🔧 核心修复与稳定性 (Bug Fixes & Stability)
* **Token 语义安全隔离 (Token Semantic Isolation)**：修复了远端 Openlist 服务器鉴权 Token 与前端 Dashboard 本地登录 Token 共用单一变量导致互相覆盖的严重鉴权混乱问题。现已将两者在内存与加锁维度（`tokenMu` / `dashboardTokenMu`）完全物理隔离。
* **开播通知防抖护盾 (Notification Debounce)**：针对弱网环境下 FFmpeg 频繁断流重连导致的微信/TG“开播-下播”消息轰炸现象，在内核中引入了 `builtinNotifyDebounce` 并发防抖字典。强制设立 3 分钟的冷却缓冲期，实现无感知的底层静默重连恢复。
* **ECharts 渲染重叠修复 (ECharts Render Fix)**：修复了由于 Vue 响应式数据频繁驱动导致 ECharts 饼状图中心文字残留与图层重叠的排版 Bug（新增 `show: false` 显式屏蔽）。

---
### [v2.3.2] - 历史更新 (Concurrency Lock & Huge File Fix)
#### 🔧 核心修复与优化 (Bug Fixes & Optimization)
* **超大文件上传超时修复 (Huge File Timeout Fix)**：将全局 HTTP 客户端 (`httpCli`) 的 `Timeout` 强制设为 `0`。彻底解决了在上传数十 GB 超大文件或极端弱网环境下，因传输耗时过长导致底层连接被系统强行掐断，进而触发安全熔断误挂起的严重 Bug。
* **高并发读写锁重构 (RWMutex Concurrency Polish)**：全面重构了底层的并发数据结构（`wsClients`, `sessionKeys`, `dirStatuses`, `hashCache` 等）。摒弃了粗暴的全局大锁，转而采用 Go 原生 `map` 配合细粒度的 `sync.RWMutex` 读写锁。特别是在 WebSocket 广播流中引入了“读锁快照拷贝”安全分发机制，从根本上消除了 `concurrent map iteration and map write` 的引擎崩溃风险与广播假死问题。
* **哈希秒传全内存化 (In-Memory Hash Cache)**：重构了 `uploaded_hash.db` 的读写隔离逻辑。秒传判定 `hashExists` 现已完全剥离磁盘 I/O 阻塞，依靠纯内存级别的并发读写锁实现 O(1) 极速匹配，极大提升了十万级海量文件并发扫盘时的系统效能。
* **前端录制列表防闪烁 (Built-in Tasks Anti-Flicker)**：优化了前端 `index.html` 接收内置引擎状态推送 (`builtinTasks`) 的渲染逻辑。摒弃了低效的数组全量覆写，改为精准追踪 `room_id` 进行属性的“原地操作与合并”。完美化解了 WebSocket 每秒高频推送时引发的 DOM 重绘与直播封面图频闪问题。

### [v2.3.1] - 历史更新 (Zero-Byte Shield & UI Stability)
#### 🔧 核心修复 (Bug Fixes)
* **空切片物理粉碎 (Zero-Byte File Shredding)**：修复了由于 FFmpeg 异常断流或卡顿残留的 `0 Bytes` 空视频切片，导致上传引擎向远端发起无载荷的非法请求，进而触发远端网关 `500 Internal Server Error` 以及本地系统连续 30 次失败后最高级安全熔断挂起的致命 Bug。现在，扫描引擎与处理器已构构筑双重护盾，一旦发现 0 字节死文件将直接在底层物理销毁，彻底净化磁盘环境。
* **浮点除零异常修复 (NaN Progress Fix)**：修复了底层文件流进度读取器 (`ProgressReader`) 在处理空文件时，因分母计算为 0 导致浮点数运算出现 `NaN` (Not a Number) 的安全隐患。彻底清除了由此引发的前端 WebSocket 数据解析异常与界面崩溃风险。
* **远端拦截明细透传 (Remote Error Exposing)**：优化了 HTTP 客户端的错误捕捉逻辑。当远端服务器拒绝接收文件（如格式不符或抛出异常）时，系统不再笼统提示“解析响应体失败”，而是精准截获并向前端拦截气泡透传远端的真实状态码（如 500）与详细报错信息，极大提升了排错效率。

---
### [v2.3.0] - 历史更新 (Zero Dependency & Origin Quality)
#### 🌟 核心特性 (New Features)
* **抖音原画级录制 (Origin Quality Support)**：全面升级内置录制引擎的画质嗅探逻辑。当用户选择最高画质时，底层将优先去平台字典中提取 `ORIGIN1` 或 `ORIGIN` 无损原画流，若主播未开启原画则自动平滑降级至 `FULL_HD1` (蓝光)，彻底释放最高录制画质潜力。
* **画质天花板级截帧 (Lossless Cover Extraction)**：全面升级内置引擎的旁路抽帧黑科技。采用 I 帧 (关键帧) 精准提取与无损 PNG 编码引擎 (`-c:v png`)，彻底解除原有 JPEG 的有损压缩限制。直播封面截图画质达到无损天花板（单张体积可突破 1MB~3MB），完美保留原始直播画面的每一处高清细节。
---
#### 🔧 底层与架构调整 (Backend & Architecture)
* **零依赖硬件探针 (Zero-Dependency Monitoring)**：为了大幅降低跨平台编译的复杂度和最终二进制文件的体积，彻底剥离了沉重的 `gopsutil` 第三方硬件库。重构为利用 Go 原生标准库调用底层跨平台 Shell 命令 (`wmic`/`df`/`tasklist`/`ps`) 来实现极低开销的磁盘与内存监控。
* **高并发 IO 锁修复 (Concurrency I/O Fix)**：修复了在高并发触发秒传或写入成功日志时，导致 `uploaded_hash.db` 数据库文件尾部出现乱码、结构破坏或漏检的严重 Bug。全面引入 `sync.RWMutex` 读写锁，保障多 Worker 状态下的绝对数据安全。
---
#### 🎨 界面与交互优化 (UI/UX)
* **严谨的界面术语 (UI Terminology)**：为配合底层原画抓取能力的升级，将前端引擎全局设置中的“蓝光/超清”术语严谨地更正为“原画/蓝光 (最高画质)”。
* **语法规范修复 (Syntax Polish)**：修复了前端 Vue/Arco Design 组件树中存在的下拉框闭合标签错误 (`</select>` 修正为 `</a-select>`)，提升了 DOM 的健壮性。

---
### [v2.2.0] - 历史更新 (Hardware Monitoring & UI Polish)
#### 🌟 核心特性 (New Features)
* **全局硬件资源监控 (Hardware Resource Monitoring)**：底层引擎全面接入 `gopsutil` 硬件级探针，新增对系统磁盘剩余可用空间（Disk Free）与底层 FFmpeg 录制进程物理内存占用（RSS Memory）的毫秒级实时计算与下发。帮助用户直观洞察系统存储瓶颈与运行期内存负载，彻底告别“盲盒式”录制。

#### 🎨 界面与交互优化 (UI/UX)
* **自适应流式卡片重构 (Responsive Cards Polish)**：重构了【系统概览】顶部核心数据指标的响应式栅格系统（由三列优化为平滑的四/六列布局）。
* **防撑爆折行保护 (Anti-Wrap Protection)**：针对数据面板引入了严格的 `white-space: nowrap` 防换行保护机制与动态字号（Desktop 22px / Mobile 18px）自适应缩放引擎。彻底解决了当监控数值字符过长（如 "18.06 MB"）时，文本换行导致卡片高度被异常撑爆、整体排版错位的不美观问题。


---
### [v2.1.0] - 历史更新 (Dynamic RSA+AES API Encryption)
#### 🌟 核心特性 (New Features)
* **商业级动态安全信道 (Dynamic Security)**：引入了基于 RSA-2048 和 AES-256-GCM 的完美前向保密 (PFS) 动态密钥交换机制。前端每次加载自动换取专属 SessionID 与 AES 临时密钥，对 API 传输载荷进行全链路端到端加密，彻底防止中间人 (MITM) 抓包窃听与重放攻击。
* **可视化加密开关 (Encryption Toggle)**：在前端“上传参数”设置面板中新增了“API加密通信”热开关。可随时在明文调试与密文安全模式间无缝动态切换，兼顾极客开发与生产环境的高强度安全需求。
* **无感加解密拦截器 (Seamless Interceptor)**：重构了前端 Axios 请求/响应拦截器与后端 HTTP 中间件，自动完成 JSON 结构体到 Base64 密文的装箱与拆箱，对上层业务代码实现 100% 零侵入透明兼容。

---
### [v1.9.0] - 历史更新 (Ultra-Realtime & Cookie Engine)
#### 🌟 核心特性 (New Features)
* **终极无损内存截帧 (Memory Dual-Output)**：彻底重构内置录制引擎的 FFmpeg 底层调用，引入多通道输出（Dual-Output）黑科技。系统只建立 1 个网络连接，在解码时直接从内存中剥离视频流输出封面。彻底终结了“网络并发抢占被 CDN 403 拦截”与“读写本地 MP4 触发 `moov atom not found`”的行业级痛点。
* **智能防盗链代理 (Smart Anti-Leech Proxy)**：新增后端高防图片反向代理接口。自动携带全套真实浏览器请求头（Accept、Language 等）去获取主播默认头像，并内置了“智能无 Referer 降级重试”机制，100% 免疫各大平台的防盗链 403 拦截，彻底告别裂图。
* **独立截图归档目录 (Screenshot Archiving)**：内置引擎每 20 秒生成的实时画面不仅会推送到前端大屏，还会自动在视频录像同级创建一个独立的 `Screenshots` 文件夹，并按顺序存档高帧率封面图，交由扫描系统自动跟随视频上传至云盘，实现完美图文归档。

#### 🎨 界面与交互优化 (UI/UX)
* **全局独立大图预览 (Global Image Preview)**：重构了前端的图片预览逻辑，剥离了组件自带的内置预览，在系统顶级层挂载独立的 `<a-image-preview>`。现在即使后台每 20 秒不断推送新画面，正在打开的大图预览弹窗绝对不会消失，而是会像幻灯片一样无缝平滑闪切成最新画面！
* **DOM 原地复用防闪烁 (DOM Reuse & Anti-Flicker)**：为前端所有数据表格深度绑定了精准的 `row-key`。在 WebSocket 每秒高频狂推数据时，Vue 引擎只会原地精准更新变化的时间和图片 URL，即使进行勾选、输入、放大等交互也绝不会被打断。

#### 🔧 底层与架构调整 (Backend & Architecture)
* **安全环形报错日志 (Tail Buffer)**：为底层的 FFmpeg 挂载了自定义的 `builtinTailBuffer`。当发生任何导致录制中断的严重错误时，系统不再“沉默背锅”，而是将截获的底层原装红字报错全量打印至控制台。

---
### [v1.8.0] - 历史更新 (Dual-Engine Hot-Reload & WS Deadlock Fix)
* **内置引擎底层热重载**：实现底层 `urls.txt` 极速热重载，三秒内全终端同步。
* **主播名称自动固化**：抓取到的主播名称自动固化写入底层文件，重启永不丢失。
* **瞬间中断唤醒机制**：内置引擎捕获开播后下发硬件级硬中断，“踹醒”扫描休眠器极速接管任务。
* **彻底根除 WS 假死**：拆分全局大锁为 `WSClient` 独立读写小锁，杜绝因网页刷新导致的底层 I/O 阻塞死锁。
* **苹果 Safari 防溢出**：修复手机端横向撑爆问题，支持封面图原生 `Blob` 拦截下载。

---
### [v1.7.2] - 历史更新 (Dashboard & Real-time Alerts)
* **动态可视化大盘**：基于 ECharts 引入 7 日上传流量双 Y 轴面积趋势图与硬盘消耗 TOP 5 热力榜。
* **全局实时强告警**：底层遭遇 Token 失效、网络断开等严重故障时，立刻通过 WS 下推拦截式红色强弹窗。
* **断电/重启状态自愈**：重启后饼图等核心状态数据将从本地日志自动回填恢复。

---
### [v1.7.1] - 历史更新 (Quick Search & Mobile Fixes)
* **极速主播检索**：新增实时搜索栏，支持瞬间通过主播名或链接过滤列表。
* **键盘党福利**：引入 `Ctrl + X` 快捷键一键聚焦搜索框。
* **移动端布局重构**：修复窄屏下控制栏右侧按钮被挤出屏幕的问题。

---
### [v1.7.0] - 历史更新 (Ultra-Realtime & Cookie Engine)
* **无损 INI 覆写**：支持网页端可视化热修改多平台（Douyin, Kuaishou, Soop） Cookie 且绝不损坏原配置。
* **零延迟终端日志**：物理级终端滚动追尾引擎重构，改为事件驱动的 WebSocket 单点突发零延迟推送。
* **跨设备协同热刷新**：在一个设备上修改名单，其他在线设备均会全自动同步。

---
### [v1.6.1] - 历史更新 (Full-Duplex WS & API Refactoring)
* **全栈 WebSocket 双工通信接管**：彻底废弃 `setInterval` 轮询，将大盘状态与队列进度全面转移至 WebSocket。
* **智能推流引擎**：新增独立驻留协程，实现无客户端时不消耗任何资源的零网络开销时钟。