package main

import (
	"os"
	"runtime/debug"
)

// gcPercent makes Go collect garbage when the heap has grown by half
// instead of doubled: less memory for a little more CPU (#562).
const gcPercent = 50

// limitHeapGrowth applies gcPercent unless the operator set GOGC.
func limitHeapGrowth() {
	if os.Getenv("GOGC") == "" {
		debug.SetGCPercent(gcPercent)
	}
}
