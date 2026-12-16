package logship

import (
	"sync/atomic"
	"time"

	"github.com/WangYihang/Platypus/internal/logfwd"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Options bound the shipper. Zero fields take the defaults below.
type Options struct {
	// MaxRecords / MaxBytes bound the buffer.
	MaxRecords int
	MaxBytes   int
	// Rate / Burst are the token bucket lines enter the buffer
	// through, in lines per second.
	Rate  float64
	Burst float64
	// BatchRecords / BatchBytes bound one LogBatch frame.
	BatchRecords int
	BatchBytes   int
	// FlushInterval is how long a partial batch waits.
	FlushInterval time.Duration
	// RetryInterval is the pause before reopening a failed stream on
	// a link that is still up.
	RetryInterval time.Duration
	// Now is the clock (tests).
	Now func() time.Time
}

// Defaults.
const (
	DefaultMaxRecords    = 2000
	DefaultMaxBytes      = 1 << 20
	DefaultRate          = 50
	DefaultBurst         = 500
	DefaultBatchRecords  = 200
	DefaultBatchBytes    = 128 << 10
	DefaultFlushInterval = time.Second
	DefaultRetryInterval = 10 * time.Second
)

func (o Options) withDefaults() Options {
	o.MaxRecords = orDefault(o.MaxRecords, DefaultMaxRecords)
	o.MaxBytes = orDefault(o.MaxBytes, DefaultMaxBytes)
	o.BatchRecords = orDefault(o.BatchRecords, DefaultBatchRecords)
	o.BatchBytes = orDefault(o.BatchBytes, DefaultBatchBytes)
	o.Rate = orDefault(o.Rate, DefaultRate)
	o.Burst = orDefault(o.Burst, DefaultBurst)
	o.FlushInterval = orDefault(o.FlushInterval, DefaultFlushInterval)
	o.RetryInterval = orDefault(o.RetryInterval, DefaultRetryInterval)
	if o.Now == nil {
		o.Now = time.Now
	}
	return o
}

func orDefault[T int | float64 | time.Duration](v, def T) T {
	if v <= 0 {
		return def
	}
	return v
}

// Stats are the shipper's counters since the process started.
type Stats struct {
	// Sent lines (written to a stream).
	Sent uint64
	// Dropped lines, by reason.
	DroppedBufferFull  uint64
	DroppedRateLimited uint64
	// Truncated lines (forwarded, cut to size).
	Truncated uint64
	// Buffered lines and their bytes right now.
	Buffered      int
	BufferedBytes int
	// Level is the forwarding level in force.
	Level logfwd.Level
}

// Shipper buffers and forwards log lines. Create one per process with
// New, put Handler in front of the local log handler, and run Serve
// for every link.
type Shipper struct {
	opts   Options
	buf    *buffer
	bucket *logfwd.Bucket
	level  atomic.Value // logfwd.Level
	// wake nudges the sender when a full batch is waiting.
	wake chan struct{}

	sent, droppedFull, droppedRate, truncated atomic.Uint64
}

// New returns a shipper forwarding at logfwd.DefaultLevel until the
// server says otherwise.
func New(opts Options) *Shipper {
	opts = opts.withDefaults()
	s := &Shipper{
		opts:   opts,
		buf:    newBuffer(opts.MaxRecords, opts.MaxBytes),
		bucket: logfwd.NewBucket(opts.Rate, opts.Burst, opts.Now),
		wake:   make(chan struct{}, 1),
	}
	s.level.Store(logfwd.DefaultLevel)
	return s
}

// Level is the forwarding level in force.
func (s *Shipper) Level() logfwd.Level { return s.level.Load().(logfwd.Level) }

// SetLevel changes the forwarding level. Lines already buffered stay.
func (s *Shipper) SetLevel(l logfwd.Level) { s.level.Store(l) }

// Enqueue offers one record: rate limited, cut to size, buffered.
// It never blocks on the link.
func (s *Shipper) Enqueue(rec *v2pb.LogRecord) {
	if !s.bucket.Allow(1) {
		s.droppedRate.Add(1)
		return
	}
	if logfwd.Bound(rec) {
		s.truncated.Add(1)
	}
	if n := s.buf.push(rec); n > 0 {
		s.droppedFull.Add(uint64(n))
	}
	if n, _ := s.buf.len(); n >= s.opts.BatchRecords {
		s.nudge()
	}
}

func (s *Shipper) nudge() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// Stats returns the counters.
func (s *Shipper) Stats() Stats {
	n, bytes := s.buf.len()
	return Stats{
		Sent:               s.sent.Load(),
		DroppedBufferFull:  s.droppedFull.Load(),
		DroppedRateLimited: s.droppedRate.Load(),
		Truncated:          s.truncated.Load(),
		Buffered:           n,
		BufferedBytes:      bytes,
		Level:              s.Level(),
	}
}

func (s *Shipper) dropCounts() *v2pb.LogDropCounts {
	return &v2pb.LogDropCounts{
		BufferFull:  s.droppedFull.Load(),
		RateLimited: s.droppedRate.Load(),
		Truncated:   s.truncated.Load(),
	}
}
