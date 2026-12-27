package operations

import (
	"slices"
	"time"

	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/storage"
)

// mostQuiet is far more than an agent goes without a link, and no overflow.
const mostQuiet = 365 * 24 * time.Hour

// What is taken of the numbers of an agent, as in internal/relay.
const (
	mostRTT  = time.Minute
	mostLoad = 1 << 20
)

// way is what the agent said about how it got here.
func (l *AgentLink) way() (w storage.SessionWay) {
	if l.relay == nil {
		return w
	}
	_, w.Through = l.reported("")
	if slices.Contains(link.Lefts, l.relay.Why) {
		w.Why = l.relay.Why
	}
	w.Quiet = time.Duration(min(max(l.relay.QuietMS, 0), mostQuiet.Milliseconds())) * time.Millisecond
	if b := l.relay.Better; b != nil {
		ms := func(n int64) int64 { return min(max(n, 0), mostRTT.Milliseconds()) }
		count := func(n int64) int64 { return min(max(n, 0), mostLoad) }
		w.Better = &storage.BetterWay{WasRTTMS: ms(b.WasRTTMS), RTTMS: ms(b.RTTMS), WasLoad: count(b.WasLoad), Load: count(b.Load)}
	}
	return w
}
