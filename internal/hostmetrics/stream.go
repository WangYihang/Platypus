package hostmetrics

import (
	"io"
	"sync"
	"time"

	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/logfwd"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// stream is the usage stream of an agent.
type stream struct {
	projectID, agentID string
	budget             *logfwd.Bucket
	// writing keeps frames whole.
	writing sync.Mutex
	w       io.Writer

	mu       sync.Mutex
	interval time.Duration

	// last is the minute of the last sample and end when it ended. Only
	// the goroutine that reads the stream uses them.
	last, end time.Time
}

// setInterval reports whether d is another interval than before.
func (s *stream) setInterval(d time.Duration) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	changed := s.interval != d
	s.interval = d
	return changed
}

func (s *stream) every() time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.interval
}

// tell sends the interval in force to the agent.
func (s *stream) tell() error {
	s.writing.Lock()
	defer s.writing.Unlock()
	return link.WriteFrame(s.w, &v2pb.HostMetricsControl{IntervalSeconds: uint32(s.every() / time.Second)}) //nolint:gosec // G115: an hour at most
}

// Reject answers a stream the server will not serve, in the shape agents
// read as a refusal.
func Reject(w io.Writer, code, message string) error {
	return link.WriteFrame(w, &v2pb.HostMetricsControl{RejectCode: code, RejectMessage: message})
}

// minute is the minute a sample that ended at end is stored under: the
// one most of its last 60 seconds were in. Samples a minute apart get
// minutes of their own although they arrive a little early or late.
func (s *stream) minute(end time.Time) time.Time {
	at := end.Add(-30 * time.Second).Truncate(time.Minute)
	if at.Equal(s.last) && end.Sub(s.end) > 30*time.Second {
		at = at.Add(time.Minute)
	}
	s.last, s.end = at, end
	return at.UTC()
}
