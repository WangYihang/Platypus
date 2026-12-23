package api

import (
	"context"
	"math"
	"os"
	"sync/atomic"
	"time"

	procinfo "github.com/shirou/gopsutil/v4/process"
)

// CPUPercent gives /api/v1/info its cpu_percent. The server sets it to the
// Percent of a sampler (internal/server/engine.go).
var CPUPercent func() float64 = func() float64 { return 0 }

// CPUSampler measures the CPU use of this process in the background, as each
// measurement takes a second. The value is by core, so it can exceed 100 %.
type CPUSampler struct {
	proc *procinfo.Process
	pct  atomic.Uint64 // float64 bit pattern; load with math.Float64frombits
}

// NewCPUSampler attaches to the current process. Returns an error if
// gopsutil refuses to look up the PID — extremely unlikely on the
// platforms we target, but we surface it so main.go can degrade
// gracefully rather than panicking on startup.
func NewCPUSampler() (*CPUSampler, error) {
	p, err := procinfo.NewProcess(int32(os.Getpid()))
	if err != nil {
		return nil, err
	}
	return &CPUSampler{proc: p}, nil
}

// Start measures every second until ctx ends. After an error the last value
// stays.
func (s *CPUSampler) Start(ctx context.Context) {
	go func() {
		for {
			pct, err := s.proc.PercentWithContext(ctx, time.Second)
			if ctx.Err() != nil {
				return
			}
			if err == nil && !math.IsNaN(pct) && pct >= 0 {
				s.pct.Store(math.Float64bits(pct))
			}
		}
	}()
}

// Percent returns the most recently sampled CPU percent. Safe to
// call concurrently. Returns 0 before the first sample lands.
func (s *CPUSampler) Percent() float64 {
	return math.Float64frombits(s.pct.Load())
}
