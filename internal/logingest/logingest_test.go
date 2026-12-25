package logingest

import (
	"context"
	"io"
	"maps"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/logfwd"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// capture is an Emitter recording what reached the server's output.
type capture struct {
	mu    sync.Mutex
	lines []emitted
}

type emitted struct {
	labels Labels
	rec    *v2pb.LogRecord
}

func (c *capture) emit(_ context.Context, l Labels, rec *v2pb.LogRecord) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.lines = append(c.lines, emitted{l, rec})
}

func (c *capture) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.lines)
}

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

var testLabels = Labels{ProjectID: "p1", HostID: "h1", Hostname: "Web-01", AgentID: "a1", AgentVersion: "1.2.3"}

func warn(msg string) *v2pb.LogRecord {
	return &v2pb.LogRecord{Message: msg, Level: v2pb.LogLevel_LOG_LEVEL_WARN, UnixNano: time.Unix(100, 0).UnixNano()}
}

// serve runs hub.Serve on one end of a pipe and returns the agent end,
// after reading the initial level frame.
func serve(t *testing.T, hub *Hub, labels Labels, level logfwd.Level) (net.Conn, chan error) {
	t.Helper()
	agent, srv := net.Pipe()
	done := make(chan error, 1)
	go func() { done <- hub.Serve(context.Background(), srv, labels, level) }()
	var ctl v2pb.LogForwardControl
	if err := link.ReadFrame(agent, &ctl); err != nil {
		t.Fatalf("initial control: %v", err)
	}
	if got := logfwd.LevelFromConfig(ctl.GetConfig()); got != level {
		t.Fatalf("initial level %q, want %q", got, level)
	}
	return agent, done
}

func send(t *testing.T, w io.Writer, b *v2pb.LogBatch) {
	t.Helper()
	if err := link.WriteFrame(w, b); err != nil {
		t.Fatalf("send batch: %v", err)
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

func TestServeIngestsWithLabels(t *testing.T) {
	sink := &capture{}
	hub := New(Options{}, sink.emit)
	agent, done := serve(t, hub, testLabels, logfwd.LevelWarn)
	send(t, agent, &v2pb.LogBatch{Records: []*v2pb.LogRecord{
		warn("disk almost full"),
		{Message: "plugin says", Level: v2pb.LogLevel_LOG_LEVEL_ERROR, Source: v2pb.LogSource_LOG_SOURCE_PLUGIN, PluginId: "com.example.p"},
	}})
	waitFor(t, func() bool { return sink.count() == 2 })
	if !hub.Status("a1").Streaming {
		t.Error("status not streaming")
	}
	_ = agent.Close()
	if err := <-done; err != nil {
		t.Fatalf("Serve: %v", err)
	}
	if hub.Status("a1").Streaming {
		t.Error("still streaming after close")
	}
	l := sink.lines[0].labels
	if l.Hostname != "web-01" || l.ProjectID != "p1" || l.AgentVersion != "1.2.3" {
		t.Errorf("labels = %+v", l)
	}
	entries := hub.Recent("a1", Query{Limit: 10})
	if len(entries) != 2 || entries[0].Message != "disk almost full" || entries[1].Source != "plugin" || entries[1].Plugin != "com.example.p" {
		t.Fatalf("window = %+v", entries)
	}
}

func TestLabelNormalisation(t *testing.T) {
	got := Labels{ProjectID: "p 1", Hostname: "HOST\nX" + strings.Repeat("y", 100), AgentVersion: "v1.0.0\"evil"}.Normalized()
	if got.ProjectID != "p_1" || got.HostID != "unknown" || got.AgentID != "unknown" {
		t.Errorf("ids = %+v", got)
	}
	if len(got.Hostname) != logfwd.MaxLabelBytes || strings.ContainsAny(got.Hostname, "\nH") {
		t.Errorf("hostname = %q", got.Hostname)
	}
	if got.AgentVersion != "v1.0.0_evil" {
		t.Errorf("agent version = %q", got.AgentVersion)
	}
	// A plugin line without a plugin id, and an agent line claiming one.
	r1 := &v2pb.LogRecord{Source: v2pb.LogSource_LOG_SOURCE_PLUGIN}
	r2 := &v2pb.LogRecord{Source: v2pb.LogSource(42), PluginId: "x"}
	normalizeSource(r1)
	normalizeSource(r2)
	if r1.PluginId != "unknown" || r2.PluginId != "" || r2.Source != v2pb.LogSource_LOG_SOURCE_AGENT {
		t.Errorf("sources: %+v %+v", r1, r2)
	}
	attrs := got.Attrs(&v2pb.LogRecord{PluginId: "p", Attrs: map[string]string{"k": "v"}})
	keys := map[string]bool{}
	for _, a := range attrs {
		keys[a.Key] = true
	}
	for _, k := range []string{KeyService, KeySource, KeyProject, KeyHostID, KeyHostname, KeyAgentVersion, KeyPlugin, KeyAttrs} {
		if !keys[k] {
			t.Errorf("label %q missing", k)
		}
	}
}

func TestIngestCaps(t *testing.T) {
	clk := &clock{t: time.Unix(0, 0)}
	sink := &capture{}
	hub := New(Options{Rate: 1, Burst: 3, ByteRate: 1, ByteBurst: 1 << 20, MaxBatchRecords: 5, Now: clk.now}, sink.emit)
	st := hub.attach(testLabels.Normalized(), newConn(io.Discard, logfwd.LevelWarn))
	recs := make([]*v2pb.LogRecord, 0, 8)
	for range 8 {
		recs = append(recs, warn("x"))
	}
	hub.ingest(context.Background(), st, logfwd.LevelWarn, &v2pb.LogBatch{Records: recs})
	// 8 sent: 3 dropped as batch_too_large, of the 5 left 3 fit the burst.
	if sink.count() != 3 {
		t.Fatalf("emitted %d lines, want 3 (burst)", sink.count())
	}
	// The byte budget applies too.
	hub2 := New(Options{ByteRate: 1, ByteBurst: 200, Now: clk.now}, sink.emit)
	st2 := hub2.attach(testLabels.Normalized(), newConn(io.Discard, logfwd.LevelWarn))
	hub2.ingest(context.Background(), st2, logfwd.LevelWarn, &v2pb.LogBatch{Records: []*v2pb.LogRecord{
		warn(strings.Repeat("a", 150)), warn(strings.Repeat("b", 150)),
	}})
	if got := len(hub2.Recent("a1", Query{})); got != 1 {
		t.Errorf("byte budget let %d lines through, want 1", got)
	}
}

func TestIngestEnforcesLevelAndSize(t *testing.T) {
	sink := &capture{}
	hub := New(Options{}, sink.emit)
	st := hub.attach(testLabels.Normalized(), newConn(io.Discard, logfwd.LevelError))
	hub.ingest(context.Background(), st, logfwd.LevelError, &v2pb.LogBatch{Records: []*v2pb.LogRecord{
		warn("below the project level"),
		{Level: v2pb.LogLevel_LOG_LEVEL_ERROR, Message: strings.Repeat("z", logfwd.MaxMessageBytes*2)},
	}})
	if sink.count() != 1 {
		t.Fatalf("emitted %d, want 1", sink.count())
	}
	if n := len(sink.lines[0].rec.GetMessage()); n != logfwd.MaxMessageBytes {
		t.Errorf("message %d bytes, want cut to %d", n, logfwd.MaxMessageBytes)
	}
}

func TestRecentWindowBounds(t *testing.T) {
	w := newWindow(3, 1<<20)
	for _, m := range []string{"a", "b", "c", "d"} {
		w.add(Entry{Message: m, Source: "agent"})
	}
	got := w.tail(Query{Limit: 10})
	if len(got) != 3 || got[0].Message != "b" || got[2].Message != "d" {
		t.Fatalf("count bound: %+v", got)
	}
	wb := newWindow(100, 300)
	for range 10 {
		wb.add(Entry{Message: strings.Repeat("x", 100)})
	}
	if wb.bytes > 300 || len(wb.entries) == 0 {
		t.Fatalf("byte bound: %d bytes in %d entries", wb.bytes, len(wb.entries))
	}
}

func TestRecentQuery(t *testing.T) {
	hub := New(Options{}, (&capture{}).emit)
	st := hub.attach(testLabels.Normalized(), newConn(io.Discard, logfwd.LevelDebug))
	recs := []*v2pb.LogRecord{
		warn("agent 1"),
		{Message: "p 1", Level: v2pb.LogLevel_LOG_LEVEL_WARN, Source: v2pb.LogSource_LOG_SOURCE_PLUGIN, PluginId: "p"},
		warn("agent 2"),
		{Message: "q 1", Level: v2pb.LogLevel_LOG_LEVEL_WARN, Source: v2pb.LogSource_LOG_SOURCE_PLUGIN, PluginId: "q"},
	}
	hub.ingest(context.Background(), st, logfwd.LevelDebug, &v2pb.LogBatch{Records: recs})
	if got := hub.Recent("a1", Query{Plugin: "p"}); len(got) != 1 || got[0].Message != "p 1" {
		t.Errorf("plugin filter: %+v", got)
	}
	if got := hub.Recent("a1", Query{Source: "agent", Limit: 1}); len(got) != 1 || got[0].Message != "agent 2" {
		t.Errorf("source filter + limit keeps the newest: %+v", got)
	}
	if got := hub.Counts("a1"); !maps.Equal(got, map[string]int{"": 2, "p": 1, "q": 1}) {
		t.Errorf("counts: %v", got)
	}
	if got := hub.Recent("nobody", Query{}); got == nil || len(got) != 0 {
		t.Errorf("unknown agent: %#v", got)
	}
}

func TestSetProjectLevelPushes(t *testing.T) {
	hub := New(Options{}, (&capture{}).emit)
	agent, done := serve(t, hub, testLabels, logfwd.LevelWarn)
	other, otherDone := serve(t, hub, Labels{ProjectID: "p2", AgentID: "a2"}, logfwd.LevelWarn)

	hub.SetProjectLevel("p1", logfwd.LevelDebug)
	var ctl v2pb.LogForwardControl
	if err := link.ReadFrame(agent, &ctl); err != nil {
		t.Fatal(err)
	}
	if got := logfwd.LevelFromConfig(ctl.GetConfig()); got != logfwd.LevelDebug {
		t.Fatalf("pushed %q", got)
	}
	if hub.Status("a1").Level != logfwd.LevelDebug || hub.Status("a2").Level != logfwd.LevelWarn {
		t.Errorf("levels: a1=%q a2=%q", hub.Status("a1").Level, hub.Status("a2").Level)
	}
	// The new level applies to ingest at once.
	send(t, agent, &v2pb.LogBatch{Records: []*v2pb.LogRecord{{Message: "dbg", Level: v2pb.LogLevel_LOG_LEVEL_DEBUG}}})
	waitFor(t, func() bool { return len(hub.Recent("a1", Query{})) == 1 })
	_ = agent.Close()
	_ = other.Close()
	<-done
	<-otherDone
}

func TestDropGrowth(t *testing.T) {
	if growth(5, 7) != 2 || growth(7, 3) != 3 || growth(0, 0) != 0 {
		t.Error("growth")
	}
	hub := New(Options{}, (&capture{}).emit)
	st := hub.attach(testLabels.Normalized(), newConn(io.Discard, logfwd.LevelWarn))
	hub.ingest(context.Background(), st, logfwd.LevelWarn, &v2pb.LogBatch{Dropped: &v2pb.LogDropCounts{BufferFull: 4}})
	hub.ingest(context.Background(), st, logfwd.LevelWarn, &v2pb.LogBatch{})
	if st.reported.GetBufferFull() != 4 {
		t.Errorf("a batch without a report reset the agent's counters: %v", st.reported)
	}
}

func TestReject(t *testing.T) {
	var buf strings.Builder
	if err := Reject(&buf, "unsupported_type", "off"); err != nil {
		t.Fatal(err)
	}
	var ctl v2pb.LogForwardControl
	if err := link.ReadFrame(strings.NewReader(buf.String()), &ctl); err != nil || ctl.GetRejectCode() != "unsupported_type" {
		t.Fatalf("reject = %v, %v", &ctl, err)
	}
}

func TestRelabelOpenStream(t *testing.T) {
	sink := &capture{}
	hub := New(Options{}, sink.emit)
	hub.Relabel(testLabels) // no stream yet: ignored, nothing created
	if hub.Status("a1").Streaming {
		t.Fatal("relabel created a stream")
	}
	early := testLabels
	early.Hostname, early.AgentVersion = "", ""
	agent, done := serve(t, hub, early, logfwd.LevelWarn)
	send(t, agent, &v2pb.LogBatch{Records: []*v2pb.LogRecord{warn("before")}})
	waitFor(t, func() bool { return sink.count() == 1 })
	hub.Relabel(testLabels)
	send(t, agent, &v2pb.LogBatch{Records: []*v2pb.LogRecord{warn("after")}})
	waitFor(t, func() bool { return sink.count() == 2 })
	_ = agent.Close()
	<-done
	if l := sink.lines[0].labels; l.Hostname != "unknown" || l.AgentVersion != "unknown" {
		t.Errorf("before relabel: %+v", l)
	}
	if l := sink.lines[1].labels; l.Hostname != "web-01" || l.AgentVersion != "1.2.3" {
		t.Errorf("after relabel: %+v", l)
	}
}
