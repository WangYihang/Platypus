package usage

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// procDir is where Linux says what it does. Other systems have none, and
// report nothing of what is read there.
const procDir = "/proc"

var pressureFiles = [3]string{"cpu", "memory", "io"}

// The order of pressureFiles.
const (
	pressureCPU = iota
	pressureMemory
)

// readPressure returns the time in which something waited since the host
// started, as the kernel's pressure stall information has it (#450). A
// kernel may be too old for it or have it switched off.
func readPressure(proc string) (out [3]counters) {
	for i, name := range pressureFiles {
		raw, err := os.ReadFile(filepath.Join(proc, "pressure", name)) //nolint:gosec // G304: a constant name
		if err != nil {
			continue
		}
		if us, ok := parsePressure(string(raw)); ok {
			out[i] = counters{ok: true, a: us / 1e6}
		}
	}
	return out
}

// parsePressure returns the microseconds of the line
// "some avg10=0.00 avg60=0.00 avg300=0.00 total=1234".
func parsePressure(raw string) (float64, bool) {
	for line := range strings.Lines(raw) {
		if f := strings.Fields(line); len(f) > 1 && f[0] == "some" {
			total, ok := strings.CutPrefix(f[len(f)-1], "total=")
			us, err := strconv.ParseUint(total, 10, 64)
			return float64(us), ok && err == nil
		}
	}
	return 0, false
}

// readKills returns how many processes the kernel ended for lack of
// memory since the host started.
func readKills(proc string) counters {
	raw, err := os.ReadFile(filepath.Join(proc, "vmstat")) //nolint:gosec // G304: a constant name
	if err != nil {
		return counters{}
	}
	for line := range strings.Lines(string(raw)) {
		if v, ok := strings.CutPrefix(line, "oom_kill "); ok {
			n, err := strconv.ParseUint(strings.TrimSpace(v), 10, 64)
			return counters{ok: err == nil, a: float64(n)}
		}
	}
	return counters{}
}

// waited is the share of the time d in which something waited, in percent.
func waited(from, to counters, d time.Duration) (float64, bool) {
	seconds, _, ok := rates(from, to, d)
	return min(100*seconds, 100), ok
}
