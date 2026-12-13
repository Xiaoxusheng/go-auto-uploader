//go:build !windows

package theme

import "os"

// EnableVT 只有 Windows 旧版控制台需要，其余平台是空操作。
func EnableVT(*os.File) {}

// isPseudoTerminal MSYS 伪终端只存在于 Windows。
func isPseudoTerminal(*os.File) bool { return false }
