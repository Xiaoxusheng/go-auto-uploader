//go:build windows

package theme

import (
	"os"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// EnableVT 打开 Windows 控制台的 VT100 转义处理，让老版 PowerShell 5.1 / CMD
// 也能正确渲染 ANSI 颜色而不是打出乱码。非控制台句柄（管道）直接跳过。
func EnableVT(f *os.File) {
	h := windows.Handle(f.Fd())
	var mode uint32
	if err := windows.GetConsoleMode(h, &mode); err != nil {
		return
	}
	if mode&windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING != 0 {
		return
	}
	_ = windows.SetConsoleMode(h, mode|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING)
}

// isPseudoTerminal 判断句柄是否为 MSYS2 / Git Bash（mintty）的伪终端。
//
// mintty 下原生控制台程序的标准流是命名管道（\msys-<id>-ptyN-to-master、
// \cygwin-<id>-ptyN-from-master），GetConsoleMode 必然失败，标准 isatty 会把它
// 误判成重定向，导致 Git Bash 里颜色全被剥掉。
func isPseudoTerminal(f *os.File) bool {
	const bufSize = uint32(2048)
	buf := make([]byte, bufSize)
	if err := windows.GetFileInformationByHandleEx(windows.Handle(f.Fd()), windows.FileNameInfo, &buf[0], bufSize); err != nil {
		return false
	}
	// FILE_NAME_INFO = { DWORD FileNameLength; WCHAR FileName[1] }，长度按字节计。
	n := *(*uint32)(unsafe.Pointer(&buf[0]))
	if n == 0 || n > bufSize-4 || n%2 != 0 {
		return false
	}
	chars := unsafe.Slice((*uint16)(unsafe.Pointer(&buf[4])), n/2)
	return strings.Contains(windows.UTF16ToString(chars), "-pty")
}
