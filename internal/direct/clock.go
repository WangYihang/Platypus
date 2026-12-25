package direct

import (
	"sync"
	"time"
)

// Clock is the time in which a way could show what it does. It stands still
// while the copy waits for something else: whoever reads it, or its source.
// The zero value runs.
type Clock struct {
	mu    sync.Mutex
	stops int
	at    time.Time // of the first stop
	lost  time.Duration
}

// Now is the time of the clock.
func (c *Clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.stops > 0 {
		return c.at.Add(-c.lost)
	}
	return time.Now().Add(-c.lost)
}

// Stop stops it until as many calls of Go.
func (c *Clock) Stop() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.stops++; c.stops == 1 {
		c.at = time.Now()
	}
}

// skip takes d, which has passed, off the clock.
func (c *Clock) skip(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.lost += d
}

// Go lets it run on, and returns how long it stood still.
func (c *Clock) Go() time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.stops--; c.stops > 0 {
		return 0
	}
	stood := time.Since(c.at)
	c.lost += stood
	return stood
}
