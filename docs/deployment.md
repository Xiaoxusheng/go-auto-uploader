# 部署说明

## Docker / Docker Compose（推荐）

项目提供多阶段构建的 [Dockerfile](../Dockerfile) 与开箱即用的 [docker-compose.yml](../docker-compose.yml)：

- **构建模式**：纯 Go 静态构建（`CGO_ENABLED=0`），原生兼容 `linux/amd64` 与 `linux/arm64`，无姿态语义门动态库依赖。
- **内置组件**：`uploader` 主服务、`ucli` 命令行客户端、`ffmpeg`/`ffprobe`、`procps`（供 FFmpeg 物理内存探针）、`fonts-wqy-microhei`（软链为 `/usr/local/bin/font.ttf` 供水印使用）、`tini`（PID 1 信号转发与僵尸进程回收）与健康检查。
- **优雅停机**：`docker-compose.yml` 已配置 `stop_grace_period: 30s`，完整覆盖 `uploader` 的 `15s` 录制收尾窗口，避免重启强杀正在封装的 FFmpeg 分片。

### 1. 快速启动

```bash
# 拉取代码后在仓库根目录执行
docker compose up -d --build

# 查看实时日志与健康状态
docker compose logs -f
docker compose ps
```

> 国内服务器若 `go mod download` 较慢，可开启 `docker-compose.yml` 中的 `GOPROXY: "https://goproxy.cn,direct"`，或命令行构建：
> ```bash
> docker compose build --build-arg GOPROXY=https://goproxy.cn,direct
> docker compose up -d
> ```

浏览器访问 `http://<服务器IP>:8080`（可通过 `HOST_PORT=8888 docker compose up -d` 改宿主机端口）。
**首次启动默认账号 `admin`、密码 `admin`，请第一时间在「设置」中修改强口令。**

### 2. 数据目录与持久化

| 容器路径 | 默认宿主机挂载 | 用途与注意事项 |
| --- | --- | --- |
| `/app/work` | `./docker-data/work` | 运行工作目录：存放 `config.json`、`builtin_urls.txt`、`data/`、`covers/` 及 `ucli` 配置。**必须整目录挂载，严禁单文件挂载 `config.json` 或 `builtin_urls.txt`**（二者使用同目录原子写 `rename`，单文件挂载会报跨文件系统错误）。 |
| `/app/work/downloads` | `./docker-data/downloads` | 录像落盘与上传扫描目录，与默认 `save_path=./downloads` 及 `-dirs ./downloads` 自动对齐。生产环境建议改为宿主机大容量数据盘（如 `/mnt/data/live:/app/work/downloads`）。 |
| `/usr/local/bin/font.ttf` | *(可选)* | 镜像已内置文泉驿微米黑；如需自定义水印字体，按只读方式挂载 `- ./font.ttf:/usr/local/bin/font.ttf:ro`。 |

**从现有裸机部署迁移到 Docker**：

1. 停止旧版裸机 `uploader` 进程（避免双实例同时录制同一批直播间）。
2. 将旧目录下的 `config.json`、`builtin_urls.txt`、`data/`、`covers/` 复制到 `./docker-data/work/`；原有录像目录可直接挂载到 `/app/work/downloads`。
3. 检查 `config.json` 中的 `dirs` 与 `builtin.save_path`：统一改为 `./downloads`（备选盘 `save_path_fallbacks` 同理改为 `./downloads2` 并追加对应挂载）；若原 `remoteServer` 为 `http://127.0.0.1:5244`，按第 4 节调整为宿主机地址。
4. **复用已有录像目录的权限**：为避免启动卡顿，入口脚本不会对录像目录做递归 `chown`。若宿主机旧录像目录内已有 `root` 属主的主播子目录，请在宿主机执行一次 `chown -R 1000:1000 /你的录像目录`，或将 `docker-compose.yml` 中的 `PUID`/`PGID` 设为宿主机目录原本的属主（如 `0`）。
5. 启动容器：`docker compose up -d`。

> **存储目录变更影响说明**：`uploaded_hash.db`（SHA-256 秒传去重）、`upload_success.json` 与 OpenList 远端目录结构均与宿主机绝对路径无关，换盘/换挂载路径不会导致重复上传或云盘路径错乱；若原路径从绝对路径改为 `./downloads`，仅本地尚未清理的存量原片可能被高光重跑一次，且 `dir_status.json` 会新增 `./downloads` 统计条目（旧条目可忽略或手动清理）。

### 3. 使用内置 `ucli` 命令行客户端

镜像已预装 `ucli`，且配置目录固定在 `/app/work/data/ucli`（随工作目录持久化，重建容器不丢登录态）：

```bash
# 首次登录（容器内统一连 127.0.0.1:8080）
docker exec -it go-auto-uploader ucli login -s http://127.0.0.1:8080 -u admin

# 日常高频命令
docker exec -it go-auto-uploader ucli st
docker exec -it go-auto-uploader ucli ls -w
docker exec -it go-auto-uploader ucli log -f
docker exec -it go-auto-uploader ucli          # 进入交互式命令提示符
```

### 4. 对接宿主机 OpenList / 代理服务

容器内的 `127.0.0.1` 指向容器自身而非宿主机。若 OpenList 或代理跑在宿主机上，推荐两种方式：

- **方式 A（默认桥接网络，推荐）**：`docker-compose.yml` 已配置 `host.docker.internal:host-gateway`，在控制台「系统设置 → 远端服务器」填入 `http://host.docker.internal:5244`（需宿主机 OpenList 监听 `0.0.0.0:5244` 或对 `docker0` 网段放行）。
- **方式 B（Linux 宿主机网络）**：如 OpenList 仅监听 `127.0.0.1`，可在 `docker-compose.yml` 中移除 `ports` / `extra_hosts`，改为 `network_mode: host`，并确保 `WEB_PORT` 与 `-web-port` 一致。

### 5. 权限、升级与注意事项

- **非 root 运行与权限映射**：容器默认通过 `PUID=1000` / `PGID=1000` 降权运行（且不会递归 `chown` 海量录像目录）；若需对齐宿主机特定用户，修改 `PUID`/`PGID` 环境变量即可。需要更严格加固时，可手动在宿主机 `chown` 好目录后，于 compose 中配置 `user: "1000:1000"`、`read_only: true` 与 `tmpfs: ["/tmp"]`。
- **升级镜像**：
  ```bash
  git pull
  docker compose build --no-cache
  docker compose up -d
  ```
- **与裸机模式的已知差异**：
  - 纯 Go 镜像不含姿态语义门（ONNX Runtime）；若需姿态门请按裸机文档启用 `CGO_ENABLED=1` 编译部署。
  - Telegram 机器人的 `systemd-run` OTA 自更新不适用于容器环境，升级请使用上方 `docker compose` 流程。
  - 镜像未打包无头 Chromium（节省约 300MB 体积），抖音分享短链走纯 HTTP 重定向解析；若遇个别反爬短链解析失败，直接在控制台填 `https://live.douyin.com/<房间号>` 即可。

---

## Linux systemd

示例单元（与线上一致，路径按实际修改）：

```ini
[Unit]
Description=File Auto Uploader Service
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
ExecStart=/home/upload/uploader \
  -dirs=/path/to/live1,/path/to/live2 \
  -workers=5 \
  -server=http://127.0.0.1:5244 \
  -web-port=8888
WorkingDirectory=/home/upload
Restart=always
RestartSec=10
StandardOutput=journal
StandardError=journal
LimitNOFILE=1048576

[Install]
WantedBy=multi-user.target
```

```bash
# 交叉编译
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags "-w -s" -o uploader ./cmd/uploader

systemctl stop uploader
cp uploader /home/upload/uploader
systemctl start uploader
journalctl -u uploader -f
```

工作目录需有：`config.json`、可选 `font.ttf`（水印）、ffmpeg 在 PATH。

## Windows

```powershell
go build -o uploader.exe .
.\uploader.exe -dirs=D:\live -web-port=8888
```

可注册为服务（nssm / WinSW），工作目录指向 exe 所在目录。

## 依赖

| 组件 | 用途 | 可选 |
|------|------|------|
| ffmpeg | 录制 / 截图 / TS→MP4 | 录制功能必填 |
| docker | 外置 DouyinLiveRecorder | 仅外置引擎 |
| SMTP/微信/TG/QQ | 通知 | 可关 |

## 升级

1. 备份二进制与 `config.json`
2. 替换二进制
3. `systemctl restart uploader`
4. 确认 `journalctl` 无 Fatal，Web 端口可访问

配置与数据文件格式保持向后兼容；升级勿删 `uploaded_hash.db`。
