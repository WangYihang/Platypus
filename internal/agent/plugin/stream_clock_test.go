package plugin

import (
	"testing"
	"testing/synctest"
	"time"
)

func TestStreamClock(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		ended := make(chan time.Duration, 1)
		c := newStreamClock(time.Second, func() { ended <- time.Since(start) })
		moved, not := true, false

		time.Sleep(900 * time.Millisecond) // computes
		c.pause()
		time.Sleep(24 * time.Hour) // waits for the peer
		c.resume(&moved)
		time.Sleep(900 * time.Millisecond)
		c.pause()
		time.Sleep(time.Hour)
		c.resume(&not) // the end of the stream: 100 ms are left

		if got, want := <-ended, 25*time.Hour+1900*time.Millisecond; got != want {
			t.Errorf("ended after %v, want %v", got, want)
		}
	})
}
