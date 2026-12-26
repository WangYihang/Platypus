package storage

import (
	"context"
	"database/sql"
	"testing"
	"time"
)

// migrateTo applies every migration up to and including version, the
// way runMigrations would, so a test can seed rows in an older schema.
func migrateTo(t *testing.T, db *sql.DB, version int64) {
	t.Helper()
	if _, err := db.Exec(`CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY, applied_at INTEGER NOT NULL)`); err != nil {
		t.Fatalf("schema_migrations: %v", err)
	}
	all, err := loadMigrations(0, dialectSQLite)
	if err != nil {
		t.Fatalf("loadMigrations: %v", err)
	}
	for _, m := range all {
		if m.version > version {
			break
		}
		if _, err := db.Exec(m.body); err != nil {
			t.Fatalf("apply %06d_%s: %v", m.version, m.name, err)
		}
		if _, err := db.Exec(`INSERT INTO schema_migrations(version, applied_at) VALUES (?, unixepoch())`, m.version); err != nil {
			t.Fatalf("record %06d: %v", m.version, err)
		}
	}
}

// TestMigration_ActivitiesFTS_Backfill seeds activities under the
// pre-#427 schema (migration 40), runs migration 41 and checks that the
// old rows are searchable, count as single calls, and that new writes
// keep the index in sync.
func TestMigration_ActivitiesFTS_Backfill(t *testing.T) {
	raw, err := sql.Open("sqlite", buildDSN(t.TempDir()+"/backfill.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = raw.Close() })
	migrateTo(t, raw, 40)

	at := time.Date(2025, 12, 1, 9, 0, 0, 0, time.UTC)
	for _, r := range []struct{ action, label, meta string }{
		{"download.file", "/var/log/syslog", `{"transfer_id":"t1"}`},
		{"command.exec", "", `{"command":"whoami"}`},
		{"file.list", "", `{"path":"/opt/legacy"}`},
	} {
		if _, err := raw.Exec(`
			INSERT INTO activities (at, actor_type, category, action, target_label, outcome, meta)
			VALUES (?, 'user', 'file', ?, ?, 'success', ?)`,
			at, r.action, nullableString(r.label), r.meta); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}

	if err := runMigrations(raw, sqliteDialect{}); err != nil {
		t.Fatalf("runMigrations: %v", err)
	}
	repo := &ActivityRepo{db: newPool(raw, raw, nil)}
	ctx := context.Background()

	for q, want := range map[string]string{
		"syslog": "download.file",
		"whoami": "command.exec",
		"legacy": "file.list",
	} {
		got, _, err := repo.List(ctx, AllHosts(), ActivityFilter{Search: q})
		if err != nil {
			t.Fatalf("List(q=%q): %v", q, err)
		}
		if len(got) != 1 || got[0].Action != want {
			t.Fatalf("q=%q: got %d rows; want one %s", q, len(got), want)
		}
		if got[0].Count != 1 || !got[0].LastAt.Equal(got[0].At) {
			t.Fatalf("q=%q: old row count=%d last_at=%v; want 1, at", q, got[0].Count, got[0].LastAt)
		}
	}

	// Legacy rows have no coalesce key, so a new read never folds into
	// them; and new inserts land in the index.
	pid := ""
	e := &Activity{At: at.Add(time.Second), ProjectID: &pid, ActorType: ActorTypeUser, Category: CategoryFile, Action: "file.list", Meta: `{"path":"/opt/legacy"}`}
	if err := repo.Record(ctx, e); err != nil {
		t.Fatalf("Record: %v", err)
	}
	got, _, err := repo.List(ctx, AllHosts(), ActivityFilter{Search: "legacy"})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("after new insert: legacy hits = %d; want 2", len(got))
	}
}
