package cmd

import (
	"fmt"
	"os/exec"
	"runtime"
)

// openWithDefaultApp 调用系统默认程序打开本地文件（用于 thumb --open）。
func openWithDefaultApp(path string) error {
	var c *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		c = exec.Command("cmd", "/c", "start", "", path)
	case "darwin":
		c = exec.Command("open", path)
	default:
		c = exec.Command("xdg-open", path)
	}
	if err := c.Start(); err != nil {
		return fmt.Errorf("启动系统默认程序失败: %w", err)
	}
	return nil
}
