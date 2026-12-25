package operations

import (
	"strconv"
	"testing"
	"time"
)

func TestPartReads_OneRowInAWindow(t *testing.T) {
	var p partReads
	start := time.Now()
	reader := &TransferAudit{caller: &Caller{IP: "192.0.2.1"}, as: "ada"}
	key := reader.partKey("h1", "/a", 1)
	for _, tc := range []struct {
		after time.Duration
		want  bool
	}{{0, true}, {time.Minute, false}, {partReadWindow - 1, false}, {partReadWindow, true}, {partReadWindow + time.Minute, false}} {
		if got := p.first(key, start.Add(tc.after)); got != tc.want {
			t.Errorf("after %v: first = %v, want %v", tc.after, got, tc.want)
		}
	}
	for _, other := range [][4]string{
		{"192.0.2.2", "ada", "h1", "/a"}, {"192.0.2.1", "root", "h1", "/a"}, {"192.0.2.1", "ada", "h2", "/a"}, {"192.0.2.1", "ada", "h1", "/b"},
	} {
		by := &TransferAudit{caller: &Caller{IP: other[0]}, as: other[1]}
		if !p.first(by.partKey(other[2], other[3], 1), start) {
			t.Errorf("%v shares the row of another read", other)
		}
	}
}

func TestPartReads_ALargePartHasItsOwnRow(t *testing.T) {
	var p partReads
	reader, now := &TransferAudit{caller: &Caller{}}, time.Now()
	for _, tc := range []struct {
		asked int64
		want  bool
	}{{1, true}, {largePart, false}, {largePart + 1, true}, {0, false}, {2, false}} {
		if got := p.first(reader.partKey("h", "/a", tc.asked), now); got != tc.want {
			t.Errorf("%d bytes: first = %v, want %v", tc.asked, got, tc.want)
		}
	}
}

func TestPartReads_Bounded(t *testing.T) {
	var p partReads
	reader, now := &TransferAudit{caller: &Caller{}}, time.Now()
	for i := range 2*maxPartReads + 10 {
		if !p.first(reader.partKey("h", strconv.Itoa(i), 1), now) {
			t.Fatalf("file %d has no row", i)
		}
		if len(p.rows) > maxPartReads {
			t.Fatalf("keeps %d entries, want at most %d", len(p.rows), maxPartReads)
		}
	}
}
