package operations

import (
	"context"
	"database/sql"
	"io"
	"net"
	"testing"
	"time"

	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"

	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/drain"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/settings"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/pgtest"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
)

// A stop must not cost statements for each link: with hundreds of them they
// wait for the database longer than a server is given to stop.
func TestStopWithManyLinks(t *testing.T) {
	spans := tracetest.NewInMemoryExporter()
	tracer, before := sdktrace.NewTracerProvider(sdktrace.WithSyncer(spans)), otel.GetTracerProvider()
	otel.SetTracerProvider(tracer) // before a database is opened
	t.Cleanup(func() { otel.SetTracerProvider(before) })
	t.Run("sqlite", func(t *testing.T) { stopWithManyLinks(t, storagetest.OpenDB(t), tracer, spans) })
	t.Run("postgres", func(t *testing.T) {
		if pgtest.Skipped() {
			t.Skip("PostgreSQL is switched off")
		}
		db, err := storage.OpenURL(pgtest.NewDatabase(t, ""))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = db.Close() })
		stopWithManyLinks(t, db, tracer, spans)
	})
}

func stopWithManyLinks(t *testing.T, db *storage.DB, tracer *sdktrace.TracerProvider, spans *tracetest.InMemoryExporter) {
	const many, most = 500, 20
	ctx, dr, links := t.Context(), drain.New(), newLinks()
	fleet := storagetest.SeedFleet(t, db, 1, many+1)
	project, hosts := fleet.Projects[0].ID, fleet.Hosts[0]
	if _, err := db.ExecContext(ctx, `UPDATE projects SET relay_enabled = 1`); err != nil {
		t.Fatal(err)
	}
	if err := db.AdminSettings().Upsert(ctx, settings.KeyRelayEnabled, "true", fleet.Admin.ID, time.Now()); err != nil {
		t.Fatal(err)
	}
	other := &storage.Session{ID: "of another server", ProjectID: project, HostID: hosts[many].ID, ConnectedAt: time.Now()}
	if err := db.Sessions().Insert(ctx, other); err != nil {
		t.Fatal(err)
	}

	s := New(Deps{DB: db, Links: links, Settings: settings.New(db, nil)})
	// The database shows only what belongs to a trace.
	linkCtx, root := tracer.Tracer("").Start(drain.WithState(context.Background(), dr), "links")
	defer root.End()
	for _, h := range hosts[:many] {
		agentEnd, serverEnd := net.Pipe()
		l := &AgentLink{s: s, agent: authz.Agent{AgentID: h.AgentID, ProjectID: project}, relay: &link.HelloRelay{}}
		go l.Serve(linkCtx, serverEnd, AgentLinkPeer{Start: time.Now()})
		agent, err := link.NewClientSession(agentEnd)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = agent.Close() })
		go func() {
			for {
				_, st, err := agent.Accept()
				if err != nil {
					return
				}
				go func() { _, _ = io.Copy(io.Discard, st); _ = st.Close() }()
			}
		}()
	}
	count := func(q string) (n int) {
		t.Helper()
		if err := db.QueryRowContext(ctx, q).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	// Until each link has stored all that it does at its start: that is not to count.
	// A link whose session took too long to store tries again with its heartbeat.
	settled := func() bool {
		return count(`SELECT COUNT(*) FROM sessions WHERE disconnected_at IS NULL`) > many &&
			count(`SELECT COUNT(*) FROM hosts WHERE latency_ms IS NOT NULL`) >= many &&
			count(`SELECT COUNT(*) FROM host_relay`) >= many
	}
	for limit := time.Now().Add(time.Minute); !settled(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(limit) {
			t.Fatal("not all links are recorded")
		}
	}

	// The connects still do something; a link that is up does little.
	for seen, i := 0, 0; i < 100 && len(spans.GetSpans())-seen > 10; i++ {
		seen = len(spans.GetSpans())
		time.Sleep(200 * time.Millisecond)
	}
	spans.Reset()
	dr.Shutdown(ctx, drain.Plan{
		Grace:    20 * time.Second,
		Handover: func(ctx context.Context, by time.Time) { links.Handover(ctx, core.HandoverOptions{IdleBy: by}) },
		Ended: func(ctx context.Context) {
			if err := s.EndSessions(trace.ContextWithSpan(ctx, root)); err != nil {
				t.Error(err)
			}
		},
	})
	statements := 0
	for _, sp := range spans.GetSpans() {
		if sp.Name == "sql.conn.exec" || sp.Name == "sql.conn.query" {
			statements++
		}
	}
	if statements == 0 || statements > most {
		t.Errorf("%d statements for the end of %d links, want 1 to %d", statements, many, most)
	}
	if n := count(`SELECT COUNT(*) FROM sessions WHERE disconnected_at IS NULL`); n != 1 {
		t.Errorf("%d sessions are open, want only that of another server", n)
	}
	if n := count(`SELECT COUNT(*) FROM sessions WHERE ended_by = 'server'`); n != many {
		t.Errorf("%d links say that the server ended them, want %d", n, many)
	}
	if n := count(`SELECT COUNT(*) FROM activities a JOIN hosts h ON h.agent_id = a.actor_user AND h.project_id = a.project_id
		JOIN sessions s ON s.id = a.session_id AND s.host_id = h.id AND s.disconnected_at = a.at WHERE a.action = 'session.end'`); n != many {
		t.Errorf("the activity log has the end of %d links, want %d", n, many)
	}
}

// A link whose handshake began before the drain comes when the hand-over has
// made its list. It must end by itself, and leave nothing in the database.
func TestALinkThatComesInTheDrainEnds(t *testing.T) {
	db, dr, links := storagetest.OpenDB(t), drain.New(), newLinks()
	fleet := storagetest.SeedFleet(t, db, 1, 1)
	s := New(Deps{DB: db, Links: links, Settings: settings.New(db, nil)})
	l := &AgentLink{s: s, agent: authz.Agent{AgentID: fleet.Hosts[0][0].AgentID, ProjectID: fleet.Projects[0].ID}, relay: &link.HelloRelay{}}
	agentEnd, serverEnd := net.Pipe()
	dr.Begin()
	served := make(chan struct{})
	go func() {
		defer close(served)
		l.Serve(drain.WithState(context.Background(), dr), serverEnd, AgentLinkPeer{Start: time.Now()})
	}()
	agent, err := link.NewClientSession(agentEnd)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = agent.Close() }()
	select {
	case <-served:
	case <-time.After(10 * time.Second):
		t.Fatal("the link stays")
	}
	var n int
	if err := db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM sessions`).Scan(&n); err != nil || n != 0 || links.Count() != 0 {
		t.Errorf("%d sessions, %d links, %v", n, links.Count(), err)
	}
}

// An insert that is cut off may have reached the database, one that is refused
// has not.
func TestARowThatWasNotConfirmedIsClosed(t *testing.T) {
	db := storagetest.OpenDB(t)
	fleet := storagetest.SeedFleet(t, db, 1, 1)
	s := New(Deps{DB: db, Links: newLinks()})
	l := &AgentLink{s: s, agent: authz.Agent{AgentID: fleet.Hosts[0][0].AgentID, ProjectID: "refused"}}
	connect := func(ctx context.Context) []storage.SessionEnd {
		t.Helper()
		if id := l.startLiveSession(ctx, AgentLinkPeer{}); id != "" {
			t.Fatal("stored")
		}
		return s.sessions.take(time.Now())
	}
	if ends := connect(t.Context()); len(ends) != 0 {
		t.Errorf("refused, to be closed: %v", ends)
	}

	if pgtest.Enabled() {
		return // it mostly confirms that it cancelled
	}
	l.agent.ProjectID = fleet.Projects[0].ID
	db.LimitConnections(2)
	var other *sql.Tx
	if err := storagetest.Elsewhere(func() (err error) { other, err = db.BeginTx(t.Context(), nil); return err }); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = other.Rollback() }()
	if _, err := other.Exec(`DELETE FROM sessions`); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	if ends := connect(ctx); len(ends) != 1 || ends[0].ID == "" {
		t.Errorf("cut off, to be closed: %v", ends)
	}
}
