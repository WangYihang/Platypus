package logfwd

import (
	"sync"
	"time"
)

// Bucket is a token bucket: it holds up to Burst tokens and refills
// at Rate tokens per second. Safe for concurrent use. The clock is
// injectable for tests.
type Bucket struct {
	mu     sync.Mutex
	rate   float64
	burst  float64
	tokens float64
	last   time.Time
	now    func() time.Time
}

// NewBucket returns a full bucket. now may be nil (time.Now).
func NewBucket(rate, burst float64, now func() time.Time) *Bucket {
	if now == nil {
		now = time.Now
	}
	return &Bucket{rate: rate, burst: burst, tokens: burst, last: now(), now: now}
}

// Allow takes n tokens when that many are available.
func (b *Bucket) Allow(n float64) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	t := b.now()
	if elapsed := t.Sub(b.last).Seconds(); elapsed > 0 {
		b.tokens = min(b.burst, b.tokens+elapsed*b.rate)
		b.last = t
	}
	if b.tokens < n {
		return false
	}
	b.tokens -= n
	return true
}
