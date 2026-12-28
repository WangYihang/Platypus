package inventory

import (
	"context"
	"testing"
	"time"
)

// A log without anything new is read again from an hour before its last record.
// What was summed since is not stored a second time.
func TestCollectAuthEvents_NotAgainWhatIsSummed(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	a := &loginAgent{logs: map[string][]item{"btmp": failedLogins("btmp", 20, now)}, covers: map[string]any{"btmp": int64(1)}}
	c := newLoginCollection(t, a)
	c.collect()
	c.now = now.Add(40 * 24 * time.Hour)
	gc := NewGC(c.db, fakeGCSettings{}, nil)
	gc.now = func() time.Time { return c.now }
	gc.Sweep(context.Background())
	if res := c.collect(); res.NewEvents != 0 {
		t.Errorf("stored %d again", res.NewEvents)
	}
	days, err := c.db.AuthEvents().CountsByDay(context.Background(), c.host.ID, 0)
	if err != nil || len(days) != 1 || days[0].Count != 20 {
		t.Errorf("counted %v, %v", days, err)
	}

	// A host that was off for so long has new ones that are old.
	a.logs["btmp"] = append(failedLogins("btmp", 5, now.Add(24*time.Hour)), a.logs["btmp"]...)
	if res := c.collect(); res.NewEvents != 5 {
		t.Errorf("stored %d of 5 that were not read before", res.NewEvents)
	}
}
