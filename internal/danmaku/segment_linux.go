package danmaku

import (
	"time"

	"golang.org/x/sys/unix"
)

// 老内核或部分网络文件系统不提供 btime，此时使用录制协程首次观测的时间。
func segmentBirthTime(path string) time.Time {
	var st unix.Statx_t
	if err := unix.Statx(unix.AT_FDCWD, path, 0, unix.STATX_BTIME, &st); err != nil || st.Mask&unix.STATX_BTIME == 0 {
		return time.Time{}
	}
	return time.Unix(st.Btime.Sec, int64(st.Btime.Nsec))
}
