package storage_test

import (
	"database/sql"
	"testing"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
)

// A command with a NUL, or with bytes that are no UTF-8, does not keep a host's
// history from being stored. It is known again the next time.
func TestHistoryWithBadText(t *testing.T) {
	ctx := t.Context()
	db := storagetest.OpenDB(t)
	host := storagetest.SeedFleet(t, db, 1, 1).Hosts[0][0]
	for now := int64(1); now <= 2; now++ {
		rec := db.CommandHistory().Recorder(host.ID, host.ProjectID, now)
		var entries []*storage.CommandHistoryEntry
		for i, c := range []string{"ls", "echo a\x00b", "echo \xff", `echo '\u0000'`} {
			entries = append(entries, &storage.CommandHistoryEntry{Username: "root", Shell: "bash", SourcePath: "/root/.bash_history", EntryIndex: int64(i), Command: c})
		}
		if err := rec.Add(ctx, entries); err != nil {
			t.Fatal(err)
		}
		if err := rec.Close(ctx, true); err != nil {
			t.Fatalf("collection %d: %v", now, err)
		}
	}
	page, err := db.CommandHistory().List(ctx, host.ID, storage.CommandHistoryFilter{Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range page.Entries {
		got = append(got, e.Command)
	}
	want := []string{`echo '\u0000'`, "echo \uFFFD", "echo a\uFFFDb", "ls"}
	if len(got) != len(want) {
		t.Fatalf("history = %q; want %q", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("entry %d = %q; want %q", i, got[i], want[i])
		}
	}
}

type namedText string

// All text goes through the driver, whatever its Go type; bytes stay as they are.
func TestDriversCleanText(t *testing.T) {
	db := storagetest.OpenDB(t)
	bad, want := "a\x00b\xff", "a\uFFFDb\uFFFD"
	for name, arg := range map[string]any{
		"string": bad, "*string": &bad, "named": namedText(bad), "NullString": sql.NullString{String: bad, Valid: true},
	} {
		var got string
		if err := db.QueryRowContext(t.Context(), `SELECT CAST(? AS TEXT)`, arg).Scan(&got); err != nil || got != want {
			t.Errorf("%s = %q, %v; want %q", name, got, err, want)
		}
	}
	var none *string
	var got sql.NullString
	if err := db.QueryRowContext(t.Context(), `SELECT CAST(? AS TEXT)`, none).Scan(&got); err != nil || got.Valid {
		t.Errorf("nil = %+v, %v", got, err)
	}
	if _, err := db.ExecContext(t.Context(), `CREATE TABLE raw_bytes (b `+map[bool]string{true: "BYTEA", false: "BLOB"}[storage.OnPostgres()]+`)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(t.Context(), `INSERT INTO raw_bytes VALUES (?)`, []byte(bad)); err != nil {
		t.Fatal(err)
	}
	var b []byte
	if err := db.QueryRowContext(t.Context(), `SELECT b FROM raw_bytes`).Scan(&b); err != nil || string(b) != bad {
		t.Errorf("bytes = %q, %v; want %q", b, err, bad)
	}
}
