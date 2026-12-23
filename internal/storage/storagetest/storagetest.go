// Package storagetest builds large fixtures for scale tests and
// benchmarks: a fleet of projects and hosts, command history and
// environment snapshots of a given size (#480). List endpoints that
// grow with the fleet (#518) can reuse the same fleet.
//
// Only tests import it. Fixtures are written through the repositories,
// so they exercise the same code paths as production writes.
package storagetest

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/pgtest"
	"github.com/WangYihang/Platypus/internal/user"
)

// OpenDB opens a fresh, migrated database on the backend the run
// targets: a SQLite file under tb.TempDir() (as a server runs it, not
// in memory), or a new PostgreSQL database when PLATYPUS_TEST_DB=postgres
// (see pgtest). It is closed when the test ends.
func OpenDB(tb testing.TB) *storage.DB {
	tb.Helper()
	var (
		db  *storage.DB
		err error
	)
	if pgtest.Enabled() {
		db, err = storage.OpenURL(pgtest.NewMigrated(tb, migrate))
	} else {
		db, err = storage.Open(filepath.Join(tb.TempDir(), "scale.db"))
	}
	if err != nil {
		tb.Fatalf("open database: %v", err)
	}
	tb.Cleanup(func() { _ = db.Close() })
	return db
}

func migrate(url string) error {
	db, err := storage.OpenURL(url)
	if err != nil {
		return err
	}
	return db.Close()
}

// Engine names the backend OpenDB targets, for benchmark names.
func Engine() string {
	if pgtest.Enabled() {
		return "postgres"
	}
	return "sqlite"
}

// Fleet is what SeedFleet created.
type Fleet struct {
	Admin    *user.User
	Projects []*storage.Project
	// Hosts[i] are the hosts of Projects[i], in hostname order.
	Hosts [][]*storage.Host
}

// SeedFleet creates an admin user, projects projects and hostsPer
// approved-by-default hosts in each, named host-00000… so they list in
// creation order.
func SeedFleet(tb testing.TB, db *storage.DB, projects, hostsPer int) *Fleet {
	tb.Helper()
	ctx := context.Background()
	now := time.Now().UTC()
	f := &Fleet{Admin: &user.User{ID: "u-scale", Username: "scale", PasswordHash: "x", Role: user.RoleAdmin, CreatedAt: now}}
	if err := db.Users().Create(ctx, f.Admin); err != nil {
		tb.Fatalf("create user: %v", err)
	}
	for p := range projects {
		proj := &storage.Project{ID: fmt.Sprintf("p%03d", p), Name: fmt.Sprintf("P%03d", p), Slug: fmt.Sprintf("p%03d", p), CreatedAt: now, CreatedBy: f.Admin.ID}
		if err := db.Projects().Create(ctx, proj); err != nil {
			tb.Fatalf("create project: %v", err)
		}
		f.Projects = append(f.Projects, proj)
		hosts := make([]*storage.Host, 0, hostsPer)
		for i := range hostsPer {
			id := fmt.Sprintf("%s-%05d", proj.ID, i)
			h, err := db.Hosts().Upsert(ctx, &storage.HostIdentity{
				ProjectID: proj.ID, MachineID: "m-" + id, Fingerprint: "fp-" + id,
				Hostname: fmt.Sprintf("host-%05d", i), OS: "linux", SeenAt: now, AgentID: "ag-" + id,
				Platform: []string{"ubuntu", "debian", "rocky"}[i%3], MachineType: []string{"vm", "baremetal"}[i%2],
				BuildVersion: fmt.Sprintf("2.%d.0", i%5), NumCPU: 2 << (i % 6), MemTotalBytes: int64(4<<(i%6)) << 30,
				InitialApproval: storage.HostApprovalApproved,
			})
			if err != nil {
				tb.Fatalf("create host %s: %v", id, err)
			}
			hosts = append(hosts, h)
		}
		f.Hosts = append(f.Hosts, hosts)
	}
	return f
}

// History returns n entries of one history file, oldest first, each
// command cmdBytes long (at least the "echo N" prefix). Every tenth
// command contains "needle", for searches. Stamped entries carry the
// time the shell recorded; unstamped ones do not, as bash writes its
// history by default, so they all sort on the time they were first
// collected.
func History(n, cmdBytes int, stamped bool) []*storage.CommandHistoryEntry {
	out := make([]*storage.CommandHistoryEntry, n)
	for i := range out {
		cmd := fmt.Sprintf("echo %d", i)
		if i%10 == 0 {
			cmd += " needle"
		}
		if pad := cmdBytes - len(cmd) - 1; pad > 0 {
			cmd += " " + strings.Repeat("x", pad)
		}
		out[i] = &storage.CommandHistoryEntry{
			Username: "root", Shell: "bash", SourcePath: "/root/.bash_history",
			EntryIndex: int64(i), LineNo: int64(i + 1), Command: cmd,
		}
		if stamped {
			out[i].OccurredAtUnix = int64(1_600_000_000 + i)
		}
	}
	return out
}

// SeedHistory writes n unstamped entries per host in batches of batch
// (the collector's page size), as one collection would. Hosts are
// collected one second apart.
func SeedHistory(tb testing.TB, db *storage.DB, hosts []*storage.Host, n, cmdBytes, batch int) {
	tb.Helper()
	ctx := context.Background()
	entries := History(n, cmdBytes, false)
	for k, h := range hosts {
		for i := 0; i < n; i += batch {
			if _, err := db.CommandHistory().UpsertEntries(ctx, h.ID, h.ProjectID, entries[i:min(i+batch, n)], int64(1_700_000_000+k)); err != nil {
				tb.Fatalf("seed history: %v", err)
			}
		}
	}
	analyze(tb, db)
}

// analyze refreshes PostgreSQL's planner statistics, as autovacuum
// does a while after a bulk write; until then a freshly loaded table is
// planned as nearly empty. SQLite gathers none unless asked (the server
// never runs ANALYZE), so it is left alone.
func analyze(tb testing.TB, db *storage.DB) {
	tb.Helper()
	if !pgtest.Enabled() {
		return
	}
	if _, err := db.ExecContext(context.Background(), "ANALYZE"); err != nil {
		tb.Fatalf("analyze: %v", err)
	}
}

// Snapshot returns an environment snapshot of procs processes with
// vars variables each (values valueBytes long) and files env files of
// vars variables. Every process has a SECRET_TOKEN variable.
func Snapshot(procs, files, vars, valueBytes int) *inventory.Snapshot {
	value := strings.Repeat("v", valueBytes)
	env := func() map[string]string {
		m := make(map[string]string, vars)
		m["SECRET_TOKEN"] = value
		for i := 1; i < vars; i++ {
			m[fmt.Sprintf("VAR_%04d", i)] = value
		}
		return m
	}
	s := &inventory.Snapshot{CollectedAtUnix: 1_700_000_000, Hostname: "scale", Processes: []inventory.EnvProcess{}, Files: []inventory.EnvFile{}}
	for i := range procs {
		s.Processes = append(s.Processes, inventory.EnvProcess{
			PID: i + 1, PPID: 1, User: "root", Name: fmt.Sprintf("proc-%d", i),
			Cmdline: []string{"/usr/bin/app", "--id", fmt.Sprint(i)}, Executable: "/usr/bin/app", Environment: env(),
		})
	}
	for i := range files {
		s.Files = append(s.Files, inventory.EnvFile{Path: fmt.Sprintf("/home/u%d/.profile", i), Kind: "shell", User: fmt.Sprintf("u%d", i), Variables: env()})
	}
	s.ProcessCount, s.FileCount = procs, files
	if procs+files > 0 {
		s.VariableCount = vars
	}
	return s
}

// SeedSnapshots stores snap as every host's environment snapshot and
// returns the payload size.
func SeedSnapshots(tb testing.TB, db *storage.DB, hosts []*storage.Host, snap *inventory.Snapshot) int {
	tb.Helper()
	payload, err := json.Marshal(snap)
	if err != nil {
		tb.Fatal(err)
	}
	hash := inventory.ContentHash(snap)
	for _, h := range hosts {
		if err := db.EnvSnapshots().Save(context.Background(), &storage.EnvSnapshot{
			HostID: h.ID, ProjectID: h.ProjectID, CollectedAtUnix: snap.CollectedAtUnix, UpdatedAtUnix: snap.CollectedAtUnix,
			Payload: payload, ContentHash: hash,
		}); err != nil {
			tb.Fatalf("seed snapshot: %v", err)
		}
	}
	analyze(tb, db)
	return len(payload)
}
