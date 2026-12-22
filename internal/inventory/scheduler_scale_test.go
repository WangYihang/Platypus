package inventory

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/pgtest"
	"github.com/WangYihang/Platypus/internal/user"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// What a collection of the logins and the SSH audit costs the server on a
// fleet of 5,000 hosts, with agents that answer at once. 500 of them are
// collected, all have stored keys and statuses. A small write every 10 ms shows how
// long the rest of the server waits meanwhile:
//
//	go test ./internal/inventory -run '^$' -bench Scheduler -benchtime 1x
//
// (PLATYPUS_TEST_DB=postgres for PostgreSQL). Each host has 20
// authorized keys, two of them on every host, and brings 20 new login
// events each time.

const benchHosts, benchConnected = 5000, 500

func benchAgent(host string) func(*v2pb.PluginCallRequest) *v2pb.PluginCallResponse {
	var items []item
	for u := range 4 {
		user := fmt.Sprint("user", u)
		account := manyKeys(user, 5)
		for k, key := range account[1:] {
			if u > 1 || k > 0 {
				key["fingerprint"] = fmt.Sprintf("SHA256:%s-%s-%d", host, user, k)
			}
		}
		items = append(items, account...)
	}
	return func(pc *v2pb.PluginCallRequest) *v2pb.PluginCallResponse {
		switch {
		case pc.GetMethod() == sshConfigMethod:
			return pluginResp(item{"sshd": item{"path": "/usr/sbin/sshd"}, "effective": item{"source": "none"}})
		case pc.GetPluginId() == SSHAuditPluginID:
			return pluginResp(item{"items": items, "users_total": 4, "done": true, "truncated": false})
		}
		now := time.Now()
		events := make([]item, 20)
		for i := range events {
			events[i] = loginAt("secure", "login_failed", "root", now.Add(-time.Duration(i)*time.Millisecond))
		}
		return pluginResp(item{"events": events, "done": true, "sources_status": []item{}})
	}
}

// benchDB is storagetest.OpenDB, which imports this package, with a
// project p1.
func benchDB(b *testing.B) *storage.DB {
	b.Helper()
	open := func() (*storage.DB, error) { return storage.Open(b.TempDir() + "/scale.db") }
	if pgtest.Enabled() {
		open = func() (*storage.DB, error) { return storage.OpenURL(pgtest.NewDatabase(b, "")) }
	}
	db, err := open()
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = db.Close() })
	if err := db.Users().Create(b.Context(), &user.User{ID: "u1", Username: "u1", PasswordHash: "x", Role: user.RoleAdmin}); err != nil {
		b.Fatal(err)
	}
	if err := db.Projects().Create(b.Context(), &storage.Project{ID: "p1", Name: "p1", Slug: "p1", CreatedBy: "u1"}); err != nil {
		b.Fatal(err)
	}
	return db
}

// otherWrites writes a small row every 10 ms, as the rest of the server
// does, and returns how many milliseconds the writes took.
func otherWrites(b *testing.B, db *storage.DB) func() (p99, longest float64) {
	stop, done := make(chan struct{}), make(chan []float64)
	go func() {
		var took []float64
		for {
			select {
			case <-stop:
				done <- took
				return
			case <-time.After(10 * time.Millisecond):
			}
			start := time.Now()
			if err := db.AdminSettings().Upsert(context.Background(), "bench", "1", "u1", start); err != nil {
				b.Errorf("other write: %v", err)
			}
			took = append(took, float64(time.Since(start).Microseconds())/1000)
		}
	}()
	return func() (float64, float64) {
		close(stop)
		took := <-done
		slices.Sort(took)
		return took[len(took)*99/100], took[len(took)-1]
	}
}

func BenchmarkScheduler(b *testing.B) {
	ctx := context.Background()
	db := benchDB(b)
	if err := db.InventoryPolicies().Put(ctx, &storage.InventoryPolicy{
		ProjectID: "p1", Mode: storage.InventoryModeFull, UpdatedAtUnix: 1,
		Skip: map[string]bool{storage.InventoryKindEnv: true, storage.InventoryKindHistory: true},
	}); err != nil {
		b.Fatal(err)
	}
	svc := core.NewAgentLinkService()
	now := time.Now()
	var all []string
	hosts := make([]*storage.Host, benchHosts)
	for i := range hosts {
		id := fmt.Sprintf("agent-%05d", i)
		h, err := db.Hosts().Upsert(ctx, &storage.HostIdentity{
			ProjectID: "p1", MachineID: id, Fingerprint: id, Hostname: id, OS: "linux", SeenAt: now.UTC(), AgentID: id,
		})
		if err != nil {
			b.Fatal(err)
		}
		hosts[i] = h
		all = append(all, id)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		b.Fatal(err)
	}
	exec := func(q string, args ...any) {
		if _, err := tx.ExecContext(ctx, q, args...); err != nil {
			b.Fatal(err)
		}
	}
	for i, h := range hosts {
		id := h.AgentID
		for _, kind := range Kinds {
			exec(`INSERT INTO host_inventory_status (host_id, kind, project_id, last_attempt_unix, last_success_unix) VALUES (?, ?, 'p1', ?, ?)`,
				h.ID, kind, now.Unix(), now.Unix())
		}
		for k := range 20 {
			fp := fmt.Sprintf("SHA256:%s-%d", id, k)
			if k < 2 {
				fp = fmt.Sprintf("SHA256:user%d-1", k)
			}
			exec(`INSERT INTO host_ssh_keys (host_id, seq, project_id, kind, username, path, key_type, fingerprint)
				VALUES (?, ?, 'p1', 'authorized', 'root', '/k', 'ssh-ed25519', ?)`, h.ID, k, fp)
		}
		if i < benchConnected {
			sess, _ := fakePluginAgent(b, id, benchAgent(id)).Get(id)
			svc.Register(id, sess)
		}
	}
	if err := tx.Commit(); err != nil {
		b.Fatal(err)
	}
	if pgtest.Enabled() { // planner statistics, as autovacuum would gather
		if _, err := db.ExecContext(ctx, "ANALYZE"); err != nil {
			b.Fatal(err)
		}
	}
	s := NewScheduler(db, svc, fixedInterval(time.Hour), discardLogger())
	s.now = func() time.Time { return now }
	sweep := func(name string, want int) {
		b.Run(name, func(b *testing.B) {
			waits := func() (float64, float64) { return 0, 0 }
			if want > 0 {
				waits = otherWrites(b, db)
			}
			for b.Loop() {
				if n := s.Sweep(ctx); n != want {
					b.Fatalf("%d collections, want %d", n, want)
				}
			}
			if want > 0 {
				b.ReportMetric(float64(want*b.N)/b.Elapsed().Seconds(), "collections/s")
				p99, longest := waits()
				b.ReportMetric(p99, "ms/other-write-p99")
				b.ReportMetric(longest, "ms/other-write-max")
			}
		})
	}
	s.connected = func() []string { return all }
	sweep("nothing due", 0)
	s.connected = svc.IDs
	now = now.Add(3 * time.Hour)
	sweep("first", 2*benchConnected)
	// The same keys again, and new logins.
	now = now.Add(3 * time.Hour)
	sweep("again", 2*benchConnected)
	var failed int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM host_inventory_status WHERE last_error <> ''`).Scan(&failed); err != nil || failed > 0 {
		b.Fatalf("%d collections failed, %v", failed, err)
	}
}
