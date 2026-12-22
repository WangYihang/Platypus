package plugin

import (
	"context"
	"testing"
	"time"
)

func TestRecentPools(t *testing.T) {
	recent := &recentPools{}
	pools := make([]*fakePool, maxLoaded+3)
	for i := range pools {
		pools[i] = newFakePool(2)
		pools[i].recent = recent
		if i != 1 { // max_instances: 1 never unloads
			pools[i].unloadWhenIdle(time.Hour)
		}
	}
	unloaded := func() (is []int) {
		for i, p := range pools {
			if p.closedCompiled.Load() > 0 {
				is = append(is, i)
			}
		}
		return is
	}
	busy, err := pools[0].acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range pools[1:] {
		call(t, p)
	}
	// 0 fell out while a call ran, 2 is the oldest of the others.
	if got := unloaded(); len(got) != 1 || got[0] != 2 {
		t.Errorf("unloaded %v; want only 2", got)
	}
	pools[0].release(busy, false)
	call(t, pools[0])
	if got := unloaded(); len(got) != 2 || got[1] != 3 {
		t.Errorf("unloaded %v; want 2 and 3", got)
	}
	call(t, pools[4])
	if got := unloaded(); len(got) != 2 {
		t.Errorf("a loaded plugin was used again, but %v were unloaded", got)
	}
}
