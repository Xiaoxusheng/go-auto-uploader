package danmaku

import (
	"os"
	"syscall"
	"time"
)

func segmentBirthTime(path string) time.Time {
	if st, err := os.Stat(path); err == nil {
		if attr, ok := st.Sys().(*syscall.Win32FileAttributeData); ok {
			return time.Unix(0, attr.CreationTime.Nanoseconds())
		}
	}
	return time.Time{}
}
