#!/bin/sh
set -eu

WORK_DIR="${WORK_DIR:-/app/work}"
DOWNLOAD_DIR="${DOWNLOAD_DIR:-${WORK_DIR}/downloads}"
PUID="${PUID:-1000}"
PGID="${PGID:-1000}"

is_uint() {
    case "$1" in
        ''|*[!0-9]*) return 1 ;;
        *) return 0 ;;
    esac
}

# 允许直接传参数启动（例如 docker run ... -web-port 8888）
if [ "$#" -eq 0 ]; then
    set -- /usr/local/bin/uploader -dirs ./downloads -web-port "${WEB_PORT:-8080}"
elif [ "${1#-}" != "$1" ]; then
    set -- /usr/local/bin/uploader "$@"
fi

# 仅在以 root 启动 uploader 主进程时准备目录权限并降权运行，
# 避免影响 docker run ... ucli/sh 等一次性工具调用。
case "$1" in
    uploader|/usr/local/bin/uploader)
        if ! is_uint "$PUID" || ! is_uint "$PGID"; then
            echo "[ENTRYPOINT][ERR] PUID ($PUID) 与 PGID ($PGID) 必须为非负整数" >&2
            exit 1
        fi

        if [ "$(id -u)" -eq 0 ]; then
            mkdir -p "$WORK_DIR" "$WORK_DIR/data" "$WORK_DIR/covers" "$DOWNLOAD_DIR"

            if [ "$PUID" != "0" ] || [ "$PGID" != "0" ]; then
                # /app/work 顶层只放配置与名单，data/covers 为小文件，修正归属极快；
                # /app/work/downloads 可能含海量录像，绝不做递归 chown，防止启动阻塞。
                chown "${PUID}:${PGID}" "$WORK_DIR" 2>/dev/null \
                    || echo "[ENTRYPOINT][WARN] 无法修改 $WORK_DIR 归属，请确认 UID=$PUID 具备写权限" >&2
                chown -R "${PUID}:${PGID}" "$WORK_DIR/data" "$WORK_DIR/covers" 2>/dev/null || true
                find "$WORK_DIR" -maxdepth 1 -type f -exec chown "${PUID}:${PGID}" {} + 2>/dev/null || true
                chown "${PUID}:${PGID}" "$DOWNLOAD_DIR" 2>/dev/null \
                    || echo "[ENTRYPOINT][WARN] 无法修改 $DOWNLOAD_DIR 归属（NFS/SMB 等特殊挂载若已可写可忽略）" >&2

                export HOME="$WORK_DIR"
                exec setpriv --reuid="$PUID" --regid="$PGID" --clear-groups -- "$@"
            fi
        fi
        ;;
esac

exec "$@"
