package agent

import (
	"runtime/debug"
	"testing"
)

func TestLimitHeapGrowth_LeavesTheOperatorsGOGC(t *testing.T) {
	before := debug.SetGCPercent(100)
	defer debug.SetGCPercent(before)
	for env, want := range map[string]int{"": gcPercent, "80": 100} {
		debug.SetGCPercent(100) // what GOGC=80 would have set does not matter here
		t.Setenv("GOGC", env)
		limitHeapGrowth()
		if got := debug.SetGCPercent(100); got != want {
			t.Errorf("GOGC=%q: percent = %d; want %d", env, got, want)
		}
	}
}
