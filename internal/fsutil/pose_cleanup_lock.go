package fsutil

import (
	"errors"
	"os"
)

// LockPoseCleanup 串行化删除源片和删除抽帧两条路径，避免双方同时看见对方副本后各删一份。
// 锁锚定在共同的帧根目录，自定义 -frames 也有效。异常退出的残留锁须由运维确认后移除。
func LockPoseCleanup(frames *os.Root) (func(), error) {
	const name = ".pose-cleanup.lock"
	f, err := frames.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return nil, errors.New("已有清理任务或遗留锁 .pose-cleanup.lock，请确认任务已退出后再处理")
		}
		return nil, err
	}
	return func() {
		created, err := f.Stat()
		_ = f.Close()
		current, statErr := frames.Lstat(name)
		if err == nil && statErr == nil && os.SameFile(created, current) {
			_ = frames.Remove(name)
		}
	}, nil
}
