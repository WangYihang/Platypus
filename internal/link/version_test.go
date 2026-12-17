package link

import "testing"

// TestVersionSkewPolicy holds the rule from docs/upgrading.md: a new
// server keeps accepting agents one protocol version older, so the
// floor trails the current version by at most one.
func TestVersionSkewPolicy(t *testing.T) {
	if err := checkSkewPolicy(ProtocolVersion, MinSupportedProtocolVersion); err != "" {
		t.Fatal(err)
	}
	for _, c := range []struct {
		cur, floor uint32
		ok         bool
	}{
		{1, 1, true}, {2, 1, true}, {3, 2, true}, {3, 1, true},
		{2, 2, false}, {3, 3, false}, {1, 2, false}, {1, 0, false},
	} {
		if got := checkSkewPolicy(c.cur, c.floor) == ""; got != c.ok {
			t.Errorf("checkSkewPolicy(%d, %d) ok=%v, want %v", c.cur, c.floor, got, c.ok)
		}
	}
}

func checkSkewPolicy(cur, floor uint32) string {
	switch {
	case floor < 1:
		return "MinSupportedProtocolVersion must be at least 1"
	case floor > cur:
		return "MinSupportedProtocolVersion is above ProtocolVersion"
	case cur > 1 && floor > cur-1:
		return "MinSupportedProtocolVersion must stay at or below ProtocolVersion-1 so agents of the previous release keep connecting during a rolling upgrade"
	}
	return ""
}
