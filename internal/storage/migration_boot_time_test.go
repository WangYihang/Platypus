package storage

import (
	"database/sql"
	"testing"
	"time"
)

// The boot time of Linux hosts was that of the enrollment. After the upgrade
// the first true one must not look like a restart, whether the host was offline
// before the upgrade or is recorded so before it connects again (#700).
func TestMigrationBootTime(t *testing.T) {
	raw, err := sql.Open("sqlite", buildDSN(t.TempDir()+"/upgrade.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = raw.Close() })
	migrateTo(t, raw, 162)
	db, ctx := &DB{Pool: newPool(raw, raw, nil)}, t.Context()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, q := range []string{
		`INSERT INTO users (id, username, password_hash, role, created_at) VALUES ('u1', 'a', 'h', 'admin', CURRENT_TIMESTAMP)`,
		`INSERT INTO projects (id, name, slug, created_by, created_at) VALUES ('p1', 'P', 'p', 'u1', CURRENT_TIMESTAMP)`,
		`INSERT INTO hosts (id, project_id, machine_id, fingerprint, fingerprint_fallback, hostname, os, first_seen_at, last_seen_at, agent_id, boot_time_unix) VALUES
			('lin', 'p1', 'lin', 'lin', 0, 'lin', 'linux', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP, 'a-lin', 1000),
			('late', 'p1', 'late', 'late', 0, 'late', '', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP, 'a-late', 1000),
			('win', 'p1', 'win', 'win', 0, 'win', 'windows', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP, 'a-win', 1000)`,
		`INSERT INTO host_presence (host_id, online, changed_at, was) VALUES
			('lin', 0, 5, '{"last_seen_at":"2026-12-01T00:00:00Z","boot_time_unix":1000,"os":"linux","num_cpu":4}'),
			('late', 1, 5, ''),
			('win', 0, 5, '{"last_seen_at":"2026-12-01T00:00:00Z","boot_time_unix":1000,"os":"windows"}')`,
	} {
		if _, err := raw.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	must(runMigrations(raw, sqliteDialect{}))
	must(inTx(ctx, db.Pool, func(tx *sql.Tx) error { return keepBefore(ctx, tx, "late") }))
	for id, want := range map[string]int64{"lin": 0, "late": 0, "win": 1000} {
		before, err := db.Alerts().HostBefore(ctx, id)
		must(err)
		if before.BootTimeUnix != want || before.LastSeenAt.IsZero() {
			t.Errorf("%s: before %+v, want the boot time %d", id, before, want)
		}
		h, err := db.Hosts().Upsert(ctx, &HostIdentity{ProjectID: "p1", MachineID: id, Fingerprint: id, Hostname: id, AgentID: "a-" + id, SeenAt: time.Unix(9000, 0), BootTimeUnix: 5000})
		must(err)
		if h.ID != id || h.BootTimeUnix != 5000 {
			t.Errorf("%s: %s booted at %d after it connected", id, h.ID, h.BootTimeUnix)
		}
	}
}
