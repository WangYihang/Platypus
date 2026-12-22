package operations

import (
	"testing"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Topology history is thinned to 500 points by default and at most
// 2000, whoever asks (#518).
func TestBoundedHistory(t *testing.T) {
	for asked, want := range map[int]int{0: 500, -3: 500, 120: 120, 2000: 2000, 1_000_000: 2000} {
		if got := boundedHistory(storage.LinkHistoryOpts{MaxPoints: asked}).MaxPoints; got != want {
			t.Errorf("MaxPoints %d -> %d; want %d", asked, got, want)
		}
	}
}

func TestListPage(t *testing.T) {
	for limit, want := range map[string]int{"": 0, "0": 0, "7": 7, "100000": 100000} {
		if got, err := (ListPage{Limit: limit}).Size(); err != nil || got != want {
			t.Errorf("Size(%q) = %d, %v; want %d", limit, got, err, want)
		}
	}
	for _, bad := range []string{"-1", "x", "1.5"} {
		if _, err := (ListPage{Limit: bad}).Size(); KindOf(err) != apierror.CodeInvalidArgument {
			t.Errorf("Size(%q) err = %v; want invalid argument", bad, err)
		}
	}
	if err := listError("x", storage.ErrInvalidCursor); KindOf(err) != apierror.CodeInvalidArgument {
		t.Errorf("bad cursor: %v", err)
	}
}
