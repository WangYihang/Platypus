package recording

import (
	"fmt"
	"math"
	"time"

	"github.com/WangYihang/Platypus/internal/desktoprec"
)

const (
	// maxWaiting is what waits in memory while a cast cannot be written.
	maxWaiting = 1 << 20
	// writeAgain is how long after a write that failed the next is tried.
	writeAgain = 200 * time.Millisecond
)

// gap holds the events of a cast that are not written yet, and since when some
// are lost. The terminal goes on whatever happens to its recording.
type gap struct {
	waiting     []byte
	events      int64
	first, last float64 // seconds, of what waits
	lost        bool    // since the last write
	from, to    float64 // of what was lost since the last write
	dropped     bool    // ever
	missing     float64 // seconds in all
	failed      time.Time
}

func (g *gap) add(at float64, line string) {
	if g.events == 0 {
		g.first = at
	}
	g.last = at
	g.waiting = append(g.waiting, line...)
	g.events++
}

// drop gives up what waits.
func (g *gap) drop() {
	if g.events == 0 {
		return
	}
	if !g.lost {
		g.lost, g.from, g.to = true, g.first, g.first
	}
	g.missing += g.last - g.to
	g.to = g.last
	g.waiting, g.events, g.dropped = nil, 0, true
}

// marker is the event where something is missing: players show it on the time line.
func (g *gap) marker() string {
	return fmt.Sprintf("[%.6f, \"m\", \"missing here: %s that could not be written\"]\n", g.from, wholeSeconds(g.to-g.from))
}

// wholeSeconds rounds up, so that a short gap is not none.
func wholeSeconds(s float64) time.Duration {
	return time.Duration(max(math.Ceil(s), 1)) * time.Second
}

// writeWaiting writes the events that wait; w.mu is held. What fails is tried
// again with the next event, or at the end.
func (w *Writer) writeWaiting(end bool) error {
	g := &w.gap
	if g.events == 0 && !g.lost || !end && !g.failed.IsZero() && time.Since(g.failed) < writeAgain && len(g.waiting) < maxWaiting {
		return nil
	}
	b := g.waiting
	if g.lost {
		b = append([]byte(g.marker()), b...)
	}
	if err := desktoprec.WriteWhole(w.f, b, w.bytesWritten); err != nil {
		g.failed = time.Now()
		if len(g.waiting) >= maxWaiting {
			g.drop()
		}
		return fmt.Errorf("recording: write event: %w", err)
	}
	w.bytesWritten += int64(len(b))
	w.frameCount += g.events
	g.waiting, g.events, g.lost, g.failed = g.waiting[:0], 0, false, time.Time{}
	return nil
}

// Missing says how long a stretch of the cast could not be written, or "".
func (w *Writer) Missing() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.gap.dropped {
		return ""
	}
	return missingText("what happened", wholeSeconds(w.gap.missing))
}

// missingText is what the entry of a recording says of a gap.
func missingText(what string, d time.Duration) string {
	return what + " is missing for " + d.String() + ", as it could not be written"
}
