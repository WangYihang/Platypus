package secondfactor

import "time"

const (
	freeFailures = 5
	firstLock    = 30 * time.Second
	longestLock  = 24 * time.Hour
)

// LockFor is how long the codes of a user are locked after so many wrong ones
// in a row: not for the first five, then 30 seconds, doubling up to a day.
func LockFor(failures int) time.Duration {
	if failures < freeFailures {
		return 0
	}
	lock := firstLock
	for i := freeFailures; i < failures && lock < longestLock; i++ {
		lock *= 2
	}
	return min(lock, longestLock)
}
