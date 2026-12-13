// Command ucli 是 Go Auto Uploader 的彩色命令行与交互式命令提示符客户端。
//
// 它通过 uploader 的 REST 接口与 /ws/live 控制后台的录制与上传守护进程，
// 自身不碰录制核心逻辑，也不接管终端全屏：随时打开、随时退出，不影响 7x24 录制。
package main

import (
	"context"
	"os"

	"upload/internal/cli/cmd"
)

// 版本信息由构建脚本通过 -ldflags "-X main.version=… -X main.buildTime=…" 注入。
var (
	version   = "dev"
	buildTime = "unknown"
)

func main() {
	cmd.Version, cmd.BuildTime = version, buildTime
	os.Exit(cmd.Execute(context.Background(), os.Args[1:]))
}
