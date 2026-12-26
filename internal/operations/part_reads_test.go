package operations

import (
	"slices"
	"strconv"
	"testing"
	"time"
)

func TestPartReads_OneRowInAWindow(t *testing.T) {
	var p partReads
	start := time.Now()
	reader := &TransferAudit{caller: &Caller{IP: "192.0.2.1"}, as: "ada"}
	key := reader.partKey("h1", "/a")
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
		if !p.first(by.partKey(other[2], other[3]), start) {
			t.Errorf("%v shares the row of another read", other)
		}
	}
}

func TestPartReads_ASecondRowWhenItBecomesMuch(t *testing.T) {
	now := time.Now()
	for name, tc := range map[string]struct {
		sent []int64
		want []bool
	}{
		"small parts add up":     {[]int64{4, 6, 4, 1, 100}, []bool{true, false, false, true, false}},
		"one byte, then all":     {[]int64{1, 99, 99}, []bool{true, true, false}},
		"past the end, then all": {[]int64{0, 100}, []bool{true, true}},
		"one byte twice, all":    {[]int64{1, 1, 100}, []bool{true, false, true}},
		"much, a byte, the rest": {[]int64{50, 1, 49, 49}, []bool{true, false, true, false}},
	} {
		var p partReads
		got := make([]bool, len(tc.sent))
		for i, n := range tc.sent {
			got[i] = p.count([32]byte{}, n, 10, now)
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: rows %v, want %v", name, got, tc.want)
		}
		if !p.count([32]byte{}, 1, 10, now.Add(partReadWindow)) {
			t.Errorf("%s: no row after the window", name)
		}
	}
}

func TestPartReads_Bounded(t *testing.T) {
	var p partReads
	reader, now := &TransferAudit{caller: &Caller{}}, time.Now()
	for i := range 2*maxPartReads + 10 {
		if !p.first(reader.partKey("h", strconv.Itoa(i)), now) {
			t.Fatalf("file %d has no row", i)
		}
		if len(p.rows) > maxPartReads {
			t.Fatalf("keeps %d entries, want at most %d", len(p.rows), maxPartReads)
		}
	}
}
