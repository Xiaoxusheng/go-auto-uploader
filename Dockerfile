# ==============================================================================
# Go Auto Uploader — 多阶段 Docker 构建（纯 Go 轻量版，含 uploader + ucli）
#
# - 编译期固定 CGO_ENABLED=0，原生支持 linux/amd64 与 linux/arm64（无姿态门动态库依赖）
# - 运行期基于 debian:bookworm-slim，内置 ffmpeg/ffprobe、procps、中文字体、tini、curl
# - 二进制放 /usr/local/bin，工作目录放 /app/work，确保整目录挂载与原子写安全
# ==============================================================================

ARG GO_VERSION=1.25
FROM golang:${GO_VERSION}-bookworm AS builder

ARG VERSION=docker
ARG BUILD_TIME=unknown
ARG TARGETOS=linux
ARG TARGETARCH
ARG GOPROXY

WORKDIR /src

# 先拷贝依赖清单，充分利用构建缓存
COPY go.mod go.sum ./
RUN set -eu; \
    if [ -n "${GOPROXY:-}" ]; then export GOPROXY="$GOPROXY"; fi; \
    go mod download

# 拷贝编译所需源码（.dockerignore 采用白名单机制，录像与凭证不会进入构建上下文）
COPY api ./api
COPY cmd ./cmd
COPY internal ./internal
COPY web ./web

# 编译主服务 uploader 与彩色命令行客户端 ucli（纯 Go 静态二进制，剥离调试符号）
RUN set -eu; \
    OS="${TARGETOS:-linux}"; \
    ARCH="${TARGETARCH:-$(go env GOARCH)}"; \
    CGO_ENABLED=0 GOOS="$OS" GOARCH="$ARCH" \
      go build -trimpath \
      -ldflags "-w -s -X main.Version=${VERSION} -X main.BuildTime=${BUILD_TIME}" \
      -o /out/uploader ./cmd/uploader; \
    CGO_ENABLED=0 GOOS="$OS" GOARCH="$ARCH" \
      go build -trimpath \
      -ldflags "-w -s -X main.version=${VERSION} -X main.buildTime=${BUILD_TIME}" \
      -o /out/ucli ./cmd/ucli

# ==============================================================================
# 运行阶段
# - ffmpeg：提供 ffmpeg + ffprobe（录制拉流、TS→MP4 转码、高光分析、花屏检测、弹幕探测）
# - procps：提供 GNU ps（支持 ps -eo comm,rss 统计 FFmpeg 内存占用）
# - fonts-wqy-microhei：开源中文字体（~5MB），软链为 font.ttf 供水印烧录/截图使用
# - tini：PID 1 进程管理，负责僵尸进程回收与 SIGTERM 优雅停机转发
# - curl：轻量健康检查探针
# ==============================================================================
FROM debian:bookworm-slim AS runtime

ARG DEBIAN_FRONTEND=noninteractive

RUN set -eu; \
    apt-get update; \
    apt-get install -y --no-install-recommends \
      ca-certificates \
      curl \
      ffmpeg \
      fonts-wqy-microhei \
      procps \
      tini \
      tzdata; \
    rm -rf /var/lib/apt/lists/*; \
    ln -sf /usr/share/fonts/truetype/wqy/wqy-microhei.ttc /usr/local/bin/font.ttf; \
    groupadd -g 1000 uploader; \
    useradd -u 1000 -g 1000 -d /app/work -s /usr/sbin/nologin -M uploader; \
    mkdir -p /app/work/data /app/work/covers /app/work/downloads; \
    chown -R 1000:1000 /app/work

COPY --from=builder /out/uploader /usr/local/bin/uploader
COPY --from=builder /out/ucli /usr/local/bin/ucli
COPY docker/entrypoint.sh /usr/local/bin/docker-entrypoint.sh

# 防御 Windows 检出可能带来的 CRLF 行尾，保证 Linux 容器内正常执行
RUN sed -i 's/\r$//' /usr/local/bin/docker-entrypoint.sh \
    && chmod 0755 /usr/local/bin/uploader /usr/local/bin/ucli /usr/local/bin/docker-entrypoint.sh

ENV TZ=Asia/Shanghai \
    WORK_DIR=/app/work \
    DOWNLOAD_DIR=/app/work/downloads \
    UCLI_CONFIG_DIR=/app/work/data/ucli \
    WEB_PORT=8080

WORKDIR /app/work

VOLUME ["/app/work", "/app/work/downloads"]

EXPOSE 8080

HEALTHCHECK --interval=30s --timeout=5s --start-period=15s --retries=3 \
  CMD sh -c 'curl -fsS --max-time 3 "http://127.0.0.1:${WEB_PORT:-8080}/api/v1/sec/pubkey" >/dev/null || exit 1'

ENTRYPOINT ["/usr/bin/tini", "--", "/usr/local/bin/docker-entrypoint.sh"]
CMD ["/usr/local/bin/uploader", "-dirs", "./downloads", "-web-port", "8080"]
