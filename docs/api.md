# API 摘要

所有 `/api/*` 与 `/ws/*` 需登录（除 login / pubkey / exchange）。

可选载荷加密：`EnableEncryption` 时 body 为 `{"encrypted":"..."}`。

## 认证

| 方法 | 路径 | 说明 |
|------|------|------|
| POST | `/api/v1/auth/login` | `{username,password}` → token |
| POST | `/api/v1/auth/logout` | 注销 |
| GET | `/api/v1/sec/pubkey` | RSA 公钥 |
| POST | `/api/v1/sec/exchange` | 交换 AES Session |

Header：`Authorization: Bearer <token>` 或 `?token=`

## 控制与状态

| 方法 | 路径 | 说明 |
|------|------|------|
| GET | `/api/v1/status` | 系统状态（含配置上限 `workers` 及实际活跃 `activeWorkers`/`poolWorkers`） |
| GET | `/api/v1/stats/trend` | 近 7 日上传趋势 + 主播占用 TOP 5（CLI 一次性快照） |
| GET | `/api/v1/tasks/live` | 进行中任务（常驻）+ 最近 30 分钟内已结束任务 |
| GET | `/api/v1/tasks/history` | 上传历史分页检索 |
| GET | `/api/v1/tasks/queue` | 上传队列五维计数 |
| POST | `/api/v1/control/start\|pause\|stop\|relogin\|rescan` | 启停/重登/重扫（`stop` 同步取消在途上传） |
| POST | `/api/v1/control/clear-fail-queue\|retry-fail-queue\|clear-success-queue` | 队列操作（暂停或关闭自动上传时 `retry-fail-queue` 返回 409） |
| GET | `/api/v1/dirs/status` | 监控目录统计 |
| GET/PUT | `/api/v1/config` | 读写系统配置（落盘失败返回 500 且不改内存；未传 `builtin` 时保留内置设置） |

## 录制

| 方法 | 路径 | 说明 |
|------|------|------|
| GET/POST/PUT | `/api/v1/streamers` | 外置名单查询 / `POST` 批量追加（保留原行与暂停态）/ `PUT` 整表替换 |
| GET | `/api/v1/recorder/status` | 外置录制容器状态 |
| GET | `/api/v1/recorder/control?action=start\|stop\|restart` | 外置录制容器控制 |
| GET | `/api/v1/recorder/logs` | 外置录制容器尾部日志 |
| GET | `/api/v1/builtin_recorder/tasks` | 内置引擎当前任务快照（CLI 一次性拉取） |
| GET/POST | `/api/v1/builtin_recorder/*` | 内置引擎配置（`highlight_merge_gap=0` 合法表示不合并）/ Cookie / 批量启停（校验 `pause_all`/`resume_all`） |
| GET | `/ws/live` | 实时状态与进度 WebSocket |

## 统一响应（加密关闭时）

```json
{ "code": 200, "message": "success", "data": {} }
```

加密开启时，成功响应会将整个 JSON 对象加密，返回 `{"encrypted":"..."}`。

## WebSocket

`/ws/live?token=...`

消息：`{ "type": "...", "payload": {} }`

常见 type：`systemStatus` `queueStatus` `uploadProgress` `taskDone` `statsTrend` `builtinTasks` `systemAlert`

## AI 全动作接口（MCP / OpenAPI REST / 密钥管理）

以下接口**不受 `EnableEncryption` 加密信封限制**，直接走标准 JSON，支持独立签发的 AI API Key（`Authorization: Bearer uai_...`）或管理员登录令牌，匿名访问一律返回 `401`。

| 方法 | 路径 | 说明 |
|------|------|------|
| POST | `/mcp` | 原生 MCP Streamable HTTP（JSON-RPC 2.0：`initialize` / `tools/list` / `tools/call` / `resources/list` / `resources/read`） |
| GET | `/api/v1/ai/openapi.json` | 动态生成当前权限范围的 OpenAPI 3.1 规范 |
| GET | `/api/v1/ai/actions` | 列出当前权限可用的全覆盖 Action（10 大域 50+2 项，含参数 JSON Schema） |
| POST | `/api/v1/ai/actions/{name}` | 执行指定 Action（支持 `?dry_run=true` 预演、所有写动作均为 Patch 增量语义、高危动作支持 `X-Confirm-Token` / `confirm_token` 两阶段确认） |
| GET/PUT | `/api/v1/ai/config` | 管理员读写 MCP / REST / 可选 B 站投稿开关与确认码有效期 |
| GET/POST/PATCH/DELETE | `/api/v1/ai/keys[/{id}]` | 管理员签发、启停、切换确认闸与吊销独立 AI API Key（明文仅创建时展示一次） |
| GET | `/api/v1/ai/audit` | 查询 AI 调用审计流水（`data/ai_audit.jsonl`）与可撤销快照列表 |

