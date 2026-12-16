package logship

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/logfwd"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// fixedClock never advances, so the token bucket only refills when a
// test moves it.
type fixedClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *fixedClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *fixedClock) add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

func rec(msg string) *v2pb.LogRecord {
	return &v2pb.LogRecord{Message: msg, Level: v2pb.LogLevel_LOG_LEVEL_WARN}
}

func TestBufferBoundsByCount(t *testing.T) {
	s := New(Options{MaxRecords: 3, Burst: 100, Rate: 1})
	for i := range 5 {
		s.Enqueue(rec(string(rune('a' + i))))
	}
	st := s.Stats()
	if st.Buffered != 3 || st.DroppedBufferFull != 2 {
		t.Fatalf("buffered=%d dropped=%d, want 3 and 2", st.Buffered, st.DroppedBufferFull)
	}
	got := s.buf.peek(10, 1<<20)
	if got[0].GetMessage() != "c" || got[2].GetMessage() != "e" {
		t.Errorf("oldest not evicted first: %q..%q", got[0].GetMessage(), got[2].GetMessage())
	}
}

func TestBufferBoundsByBytes(t *testing.T) {
	s := New(Options{MaxBytes: 300, Burst: 100, Rate: 1})
	for range 10 {
		s.Enqueue(rec(strings.Repeat("x", 100)))
	}
	st := s.Stats()
	if st.BufferedBytes > 300 || st.Buffered == 0 {
		t.Fatalf("buffered %d lines / %d bytes, bound 300", st.Buffered, st.BufferedBytes)
	}
	if st.DroppedBufferFull != uint64(10-st.Buffered) {
		t.Errorf("dropped %d, want %d", st.DroppedBufferFull, 10-st.Buffered)
	}
	// A single line over the byte bound is dropped, not buffered.
	s.Enqueue(&v2pb.LogRecord{Message: strings.Repeat("y", 300), Attrs: map[string]string{"a": strings.Repeat("z", 200)}})
	if got := s.Stats().DroppedBufferFull; got != st.DroppedBufferFull+1 {
		t.Errorf("oversized line: dropped %d, want %d", got, st.DroppedBufferFull+1)
	}
}

func TestRateLimitDropsAndRefills(t *testing.T) {
	clk := &fixedClock{t: time.Unix(0, 0)}
	s := New(Options{Rate: 10, Burst: 5, Now: clk.now})
	for range 8 {
		s.Enqueue(rec("burst"))
	}
	st := s.Stats()
	if st.Buffered != 5 || st.DroppedRateLimited != 3 {
		t.Fatalf("buffered=%d rate_limited=%d, want 5 and 3", st.Buffered, st.DroppedRateLimited)
	}
	clk.add(200 * time.Millisecond) // 2 tokens
	for range 3 {
		s.Enqueue(rec("later"))
	}
	if st = s.Stats(); st.Buffered != 7 || st.DroppedRateLimited != 4 {
		t.Fatalf("after refill buffered=%d rate_limited=%d, want 7 and 4", st.Buffered, st.DroppedRateLimited)
	}
}

func TestTruncationCounted(t *testing.T) {
	s := New(Options{})
	s.Enqueue(rec(strings.Repeat("m", logfwd.MaxMessageBytes+1)))
	if s.Stats().Truncated != 1 {
		t.Fatalf("truncated = %d", s.Stats().Truncated)
	}
	if got := s.buf.peek(1, 1<<20)[0].GetMessage(); len(got) != logfwd.MaxMessageBytes {
		t.Errorf("message %d bytes", len(got))
	}
}

func TestHandlerLevelAndSources(t *testing.T) {
	s := New(Options{})
	var local strings.Builder
	logger := slog.New(s.Handler(slog.NewJSONHandler(&local, &slog.HandlerOptions{Level: slog.LevelError}))).
		With("service", "platypus-agent", "hostname", "h1", "component", "link")

	logger.Info("quiet")                 // below warn: not forwarded, below error: not local
	logger.Warn("careful", "attempt", 3) // forwarded only
	logger.Error("plugin.log", "plugin_id", "com.example.p", "msg", "from plugin")

	recs := s.buf.peek(10, 1<<20)
	if len(recs) != 2 {
		t.Fatalf("forwarded %d lines, want 2", len(recs))
	}
	w := recs[0]
	if w.GetMessage() != "careful" || w.GetSource() != v2pb.LogSource_LOG_SOURCE_AGENT || w.GetLevel() != v2pb.LogLevel_LOG_LEVEL_WARN {
		t.Errorf("agent line = %+v", w)
	}
	if w.GetAttrs()["attempt"] != "3" || w.GetAttrs()["component"] != "link" {
		t.Errorf("attrs = %v", w.GetAttrs())
	}
	if _, ok := w.GetAttrs()["hostname"]; ok {
		t.Error("base field hostname forwarded")
	}
	p := recs[1]
	if p.GetSource() != v2pb.LogSource_LOG_SOURCE_PLUGIN || p.GetPluginId() != "com.example.p" || p.GetMessage() != "from plugin" {
		t.Errorf("plugin line = %+v", p)
	}
	if strings.Count(local.String(), "\n") != 1 {
		t.Errorf("local handler got %q, want only the error line", local.String())
	}
}

func TestLevelOffForwardsNothing(t *testing.T) {
	s := New(Options{})
	s.SetLevel(logfwd.LevelOff)
	h := s.Handler(slog.NewTextHandler(io.Discard, &slog.HandlerOptions{Level: slog.LevelError}))
	if h.Enabled(context.Background(), slog.LevelWarn) {
		t.Error("handler enabled for warn with forwarding off and local at error")
	}
	slog.New(h).Error("x")
	if n, _ := s.buf.len(); n != 0 {
		t.Errorf("%d lines buffered with forwarding off", n)
	}
	s.SetLevel(logfwd.LevelDebug)
	if !h.Enabled(context.Background(), slog.LevelDebug) {
		t.Error("debug forwarding does not enable debug records")
	}
}

// pipeOpener hands out the client end of a net.Pipe per open and the
// server end on a channel.
type pipeOpener struct {
	server chan net.Conn
	fail   error
}

func newPipeOpener() *pipeOpener { return &pipeOpener{server: make(chan net.Conn, 4)} }

func (o *pipeOpener) OpenContext(_ context.Context, t v2pb.StreamType, _ []byte, _ string) (io.ReadWriteCloser, error) {
	if o.fail != nil {
		return nil, o.fail
	}
	if t != v2pb.StreamType_STREAM_TYPE_LOG_FORWARD {
		return nil, errors.New("wrong stream type")
	}
	c, srv := net.Pipe()
	o.server <- srv
	return c, nil
}

func readBatch(t *testing.T, r io.Reader) *v2pb.LogBatch {
	t.Helper()
	var b v2pb.LogBatch
	if err := link.ReadFrame(r, &b); err != nil {
		t.Fatalf("read batch: %v", err)
	}
	return &b
}

func messages(b *v2pb.LogBatch) []string {
	var out []string
	for _, r := range b.GetRecords() {
		out = append(out, r.GetMessage())
	}
	return out
}

func TestBatching(t *testing.T) {
	s := New(Options{BatchRecords: 2, FlushInterval: time.Hour})
	for _, m := range []string{"a", "b", "c", "d", "e"} {
		s.Enqueue(rec(m))
	}
	var buf safeBuffer
	reported, err := s.flush(&buf, nil)
	if err != nil {
		t.Fatal(err)
	}
	var sizes []int
	for {
		var b v2pb.LogBatch
		if err := link.ReadFrame(&buf, &b); err != nil {
			break
		}
		sizes = append(sizes, len(b.GetRecords()))
	}
	if len(sizes) != 3 || sizes[0] != 2 || sizes[2] != 1 {
		t.Fatalf("batch sizes %v, want [2 2 1]", sizes)
	}
	if st := s.Stats(); st.Sent != 5 || st.Buffered != 0 {
		t.Errorf("sent=%d buffered=%d", st.Sent, st.Buffered)
	}
	// Nothing new: no frame at all.
	if _, err := s.flush(&buf, reported); err != nil || buf.Len() != 0 {
		t.Errorf("idle flush wrote %d bytes, err %v", buf.Len(), err)
	}
}

func TestResumeAfterReconnect(t *testing.T) {
	s := New(Options{FlushInterval: 10 * time.Millisecond, RetryInterval: 10 * time.Millisecond})
	s.Enqueue(rec("before-1"))
	s.Enqueue(rec("before-2"))

	// First link: the write fails (peer gone), nothing is lost.
	if _, err := s.flush(failingWriter{}, nil); err == nil {
		t.Fatal("flush to a dead link succeeded")
	}
	if n, _ := s.buf.len(); n != 2 {
		t.Fatalf("buffer lost lines on a failed write: %d left", n)
	}
	s.Enqueue(rec("while-down"))

	// Second link: everything still buffered goes out, in order.
	o := newPipeOpener()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- s.Serve(ctx, o) }()
	srv := <-o.server
	go func() { _ = link.WriteFrame(srv, &v2pb.LogForwardControl{Config: logfwd.LevelWarn.Config()}) }()
	got := messages(readBatch(t, srv))
	if strings.Join(got, ",") != "before-1,before-2,while-down" {
		t.Fatalf("resumed batch %v", got)
	}
	cancel()
	if err := <-done; err != nil {
		t.Errorf("Serve after cancel: %v", err)
	}
}

func TestLevelChangeFromServer(t *testing.T) {
	s := New(Options{FlushInterval: 10 * time.Millisecond})
	o := newPipeOpener()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = s.Serve(ctx, o) }()
	srv := <-o.server
	go func() { _, _ = io.Copy(io.Discard, srv) }()

	if err := link.WriteFrame(srv, &v2pb.LogForwardControl{Config: logfwd.LevelDebug.Config()}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return s.Level() == logfwd.LevelDebug })
	if err := link.WriteFrame(srv, &v2pb.LogForwardControl{Config: logfwd.LevelOff.Config()}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return s.Level() == logfwd.LevelOff })
}

func TestRejectedStreamStops(t *testing.T) {
	s := New(Options{FlushInterval: time.Hour, RetryInterval: time.Millisecond})
	o := newPipeOpener()
	done := make(chan error, 1)
	go func() { done <- s.Serve(context.Background(), o) }()
	srv := <-o.server
	go func() { _, _ = io.Copy(io.Discard, srv) }()
	// What a server without log forwarding writes: a plain StreamReject.
	if err := link.WriteFrame(srv, &v2pb.StreamReject{Code: "unsupported_type", Message: "no handler"}); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if !errors.Is(err, ErrRejected) {
			t.Fatalf("Serve = %v, want ErrRejected", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Serve kept running after a refusal")
	}
	if len(o.server) != 0 {
		t.Error("shipper reopened a refused stream")
	}
}

func TestDropCountsReported(t *testing.T) {
	clk := &fixedClock{t: time.Unix(0, 0)}
	s := New(Options{Rate: 1, Burst: 1, Now: clk.now})
	s.Enqueue(rec("kept"))
	s.Enqueue(rec("limited"))
	var buf safeBuffer
	if _, err := s.flush(&buf, nil); err != nil {
		t.Fatal(err)
	}
	b := readBatch(t, &buf)
	if b.GetDropped().GetRateLimited() != 1 || len(b.GetRecords()) != 1 {
		t.Fatalf("batch = %v", b)
	}
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("condition not met")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

type safeBuffer struct {
	mu   sync.Mutex
	data []byte
}

func (b *safeBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.data = append(b.data, p...)
	return len(p), nil
}

func (b *safeBuffer) Read(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.data) == 0 {
		return 0, io.EOF
	}
	n := copy(p, b.data)
	b.data = b.data[n:]
	return n, nil
}

func (b *safeBuffer) Len() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.data)
}
