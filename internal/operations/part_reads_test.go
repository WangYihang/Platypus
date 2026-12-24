package operations

import (
	"strconv"
	"testing"
	"time"
)

func TestPartReads_OneRowInAWindow(t *testing.T) {
	var p partReads
	start := time.Now()
	key := partReadKey(&Caller{IP: "192.0.2.1"}, "h1", "/a")
	for _, tc := range []struct {
		after time.Duration
		want  bool
	}{{0, true}, {time.Minute, false}, {partReadWindow - 1, false}, {partReadWindow, true}, {partReadWindow + time.Minute, false}} {
		if got := p.first(key, start.Add(tc.after)); got != tc.want {
			t.Errorf("after %v: first = %v, want %v", tc.after, got, tc.want)
		}
	}
	for _, other := range [][3]string{{"192.0.2.2", "h1", "/a"}, {"192.0.2.1", "h2", "/a"}, {"192.0.2.1", "h1", "/b"}} {
		if !p.first(partReadKey(&Caller{IP: other[0]}, other[1], other[2]), start) {
			t.Errorf("%v shares the row of another read", other)
		}
	}
}

func TestPartReads_Bounded(t *testing.T) {
	var p partReads
	now := time.Now()
	for i := range 2*maxPartReads + 10 {
		if !p.first(partReadKey(&Caller{}, "h", strconv.Itoa(i)), now) {
			t.Fatalf("file %d has no row", i)
		}
		if len(p.rows) > maxPartReads {
			t.Fatalf("keeps %d entries, want at most %d", len(p.rows), maxPartReads)
		}
	}
}
