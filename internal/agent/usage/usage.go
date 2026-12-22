// Package usage measures how busy the host is and sends it to the
// server over the agent link (#553): processor, memory, swap, load, file
// systems and network, as average and maximum of each interval.
//
// The server decides the interval. Nothing is measured before it says
// so, and nothing when it says 0 or does not know the stream. While the
// link is down, measuring goes on and samples are held for maxAge, so a
// restart of the server leaves no hole; older ones are dropped.
package usage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"
	"sync/atomic"
	"time"

	"github.com/WangYihang/Platypus/internal/link"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

const (
	// readEvery is the time between two readings of a sample.
	readEvery = 10 * time.Second
	// maxAge is how long a sample waits for a link.
	maxAge = 10 * time.Minute
	// retryEvery is the pause before a failed stream is opened again.
	retryEvery = 10 * time.Second
	// minInterval guards against a server that asks too much.
	minInterval = readEvery
)

// Opener opens a stream on the link; *link.Session implements it.
type Opener interface {
	OpenContext(ctx context.Context, t v2pb.StreamType, metadata []byte, correlationID string) (io.ReadWriteCloser, error)
}

// ErrRejected means the server does not take usage samples.
var ErrRejected = errors.New("usage: server refused the stream")

// Meter measures and sends. Create one per process with New, start Run
// once and Serve for every link.
type Meter struct {
	read        func(ctx context.Context) reading
	fileSystems func(ctx context.Context) []*v2pb.FileSystemUsage
	services    func() *serviceScan
	kernelLog   func() ([]logRecord, error)
	now         func() time.Time

	// interval changes what Run does; ready tells Serve of a sample.
	interval chan time.Duration
	ready    chan struct{}

	// recall asks for the kills that were sent on an earlier stream too:
	// some may have been lost.
	recall atomic.Bool
	oom    oomWatch

	mu   sync.Mutex
	held []sample
}

// sample is a finished sample and when it ended.
type sample struct {
	end time.Time
	msg *v2pb.HostMetricsSample
}

// New returns a meter reading this host. fileSystems says how full they
// are; it runs once per sample.
func New(fileSystems func(ctx context.Context) []*v2pb.FileSystemUsage) *Meter {
	return &Meter{
		read: readSystem, fileSystems: fileSystems, now: time.Now,
		services: func() *serviceScan { return scanServices(procDir) }, kernelLog: readKernelLog,
		interval: make(chan time.Duration), ready: make(chan struct{}, 1),
	}
}

// Run measures until ctx ends.
func (m *Meter) Run(ctx context.Context) {
	var w window
	tick := time.NewTicker(readEvery)
	tick.Stop()
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case d := <-m.interval:
			if d == w.length {
				continue
			}
			w = window{length: d}
			if d == 0 {
				tick.Stop()
				m.drop(func(sample) bool { return true })
				continue
			}
			tick.Reset(readEvery)
			w.add(m.now(), m.read(ctx))
		case <-tick.C:
			m.tick(ctx, &w)
		}
	}
}

// tick takes a reading and closes the sample when its time is over.
func (m *Meter) tick(ctx context.Context, w *window) {
	now := m.now()
	if w.slept(now) {
		// The clock the ages are measured with stood still.
		m.drop(func(sample) bool { return true })
		*w = window{length: w.length}
	}
	w.add(now, m.read(ctx))
	m.watchServices(w)
	if !w.over(now) {
		return
	}
	msg := w.sample()
	msg.FileSystems = m.fileSystems(ctx)
	msg.Services = m.topServices(w)
	msg.OomKills = m.oom.kills(w.prev.kills, m.recall.Swap(false), m.kernelLog)
	m.hold(sample{end: now, msg: msg})
	w.restart()
}

func (m *Meter) hold(s sample) {
	m.drop(func(old sample) bool { return m.now().Sub(old.end) > maxAge })
	m.mu.Lock()
	m.held = append(m.held, s)
	m.mu.Unlock()
	select {
	case m.ready <- struct{}{}:
	default:
	}
}

// drop forgets the held samples that match.
func (m *Meter) drop(match func(sample) bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	kept := m.held[:0]
	for _, s := range m.held {
		if !match(s) {
			kept = append(kept, s)
		}
	}
	m.held = kept
}

// next returns the oldest sample held, with its age, or nil.
func (m *Meter) next() *sample {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.held) == 0 {
		return nil
	}
	s := m.held[0]
	s.msg.AgeMs = uint32(max(m.now().Sub(s.end), 0).Milliseconds()) //nolint:gosec // G115: at most about maxAge
	return &s
}

// Serve sends the samples over o until ctx ends or the server refuses
// them, and opens the stream again when it fails while the link is up.
func (m *Meter) Serve(ctx context.Context, o Opener) error {
	for {
		err := m.serveStream(ctx, o)
		if ctx.Err() != nil {
			return nil
		}
		if errors.Is(err, ErrRejected) {
			m.setInterval(ctx, 0)
			return err
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(retryEvery):
		}
	}
}

func (m *Meter) setInterval(ctx context.Context, d time.Duration) {
	if d > 0 {
		d = max(d, minInterval)
	}
	select {
	case m.interval <- d:
	case <-ctx.Done():
	}
}

func (m *Meter) serveStream(ctx context.Context, o Opener) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	stream, err := o.OpenContext(ctx, v2pb.StreamType_STREAM_TYPE_HOST_METRICS, nil, "host-metrics")
	if err != nil {
		return err
	}
	defer func() { _ = stream.Close() }()
	context.AfterFunc(ctx, func() { _ = stream.Close() })
	// Samples wait for the server's first word: one that refuses the
	// stream would let them be written and never read.
	if err := m.readControl(ctx, stream); err != nil {
		return err
	}
	m.recall.Store(true)
	go func() {
		for {
			if err := m.readControl(ctx, stream); err != nil {
				cancel(err)
				return
			}
		}
	}()
	for {
		if err := m.send(stream); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return context.Cause(ctx)
		case <-m.ready:
		}
	}
}

// readControl applies the server's next frame.
func (m *Meter) readControl(ctx context.Context, r io.Reader) error {
	var ctl v2pb.HostMetricsControl
	if err := link.ReadFrame(r, &ctl); err != nil {
		return fmt.Errorf("usage: read control: %w", err)
	}
	if ctl.GetRejectCode() != "" {
		return fmt.Errorf("%w: %s: %s", ErrRejected, ctl.GetRejectCode(), ctl.GetRejectMessage())
	}
	m.setInterval(ctx, time.Duration(ctl.GetIntervalSeconds())*time.Second)
	return nil
}

// send writes what is held. A sample is forgotten once written.
func (m *Meter) send(w io.Writer) error {
	for s := m.next(); s != nil; s = m.next() {
		if err := link.WriteFrame(w, s.msg); err != nil {
			return err
		}
		m.drop(func(old sample) bool { return old.msg == s.msg })
	}
	return nil
}
