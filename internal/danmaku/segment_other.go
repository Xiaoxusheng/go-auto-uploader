//go:build !linux && !windows && !darwin

package danmaku

import "time"

func segmentBirthTime(string) time.Time {
	return time.Time{}
}
