package storage

import (
	"errors"
	"testing"
	"testing/fstest"
	"time"
)

func withEdition(t *testing.T, e *EditionSchema) {
	t.Helper()
	before := edition
	UseEdition(e)
	t.Cleanup(func() { UseEdition(before) })
}

func sampleEdition(name string, extra ...string) *EditionSchema {
	files := fstest.MapFS{
		"migrations/000001_note.sql":  {Data: []byte(`CREATE TABLE sample_notes (activity_id BIGINT PRIMARY KEY REFERENCES activities(id) ON DELETE CASCADE, note TEXT);`)},
		"migrations/000002_index.sql": {Data: []byte(`CREATE INDEX idx_sample_notes ON sample_notes(note);`)},
	}
	for i := 0; i+1 < len(extra); i += 2 {
		files["migrations/"+extra[i]] = &fstest.MapFile{Data: []byte(extra[i+1])}
	}
	return &EditionSchema{Name: name, Files: files, KeepActivity: `EXISTS (SELECT 1 FROM sample_notes n WHERE n.activity_id = activities.id)`}
}

// A program of an edition takes a database of the open one, and from then on
// only that edition opens it.
func TestEditionOwnsItsDatabase(t *testing.T) {
	url := rollingURL(t)
	open := func(e *EditionSchema) error { withEdition(t, e); return openRelease(url, migrationsFS) }
	if err := open(nil); err != nil {
		t.Fatal(err)
	}
	if err := open(&EditionSchema{Name: "empty"}); err != nil {
		t.Fatal(err)
	}
	if err := open(nil); err != nil {
		t.Fatalf("after an edition without tables: %v", err)
	}
	for range 2 {
		if err := open(sampleEdition("sample")); err != nil {
			t.Fatal(err)
		}
	}
	db, err := OpenExisting(url)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	name, schema, err := db.Edition(t.Context())
	public, _ := ExpectedSchemaVersion()
	at, _ := db.SchemaVersion(t.Context())
	requires, _ := db.SchemaRequires(t.Context())
	if name != "sample" || schema != 2 || err != nil || at != public || requires > public {
		t.Errorf("%s %d %v, schema %d requires %d", name, schema, err, at, requires)
	}
	for who, e := range map[string]*EditionSchema{"open": nil, "empty": {Name: "empty"}, "other": sampleEdition("other")} {
		if err := open(e); !errors.Is(err, ErrOtherEdition) {
			t.Errorf("%s: %v", who, err)
		}
		if _, _, err := db.Edition(t.Context()); !errors.Is(err, ErrOtherEdition) {
			t.Errorf("%s asks: %v", who, err)
		}
	}
	// What a server from before there were editions does.
	var old int64
	if err := db.QueryRowContext(t.Context(), `SELECT MAX(requires) FROM schema_contracts`).Scan(&old); err != nil || old <= public {
		t.Errorf("an old server sees %d, %v", old, err)
	}
}

// The numbers of an edition are its own, also those of contract migrations.
func TestEditionMigrations(t *testing.T) {
	url := rollingURL(t)
	first, dropped := sampleEdition("sample"), sampleEdition("sample", "000003_drop.sql", "-- platypus:contract requires=000003 unused\nDROP TABLE sample_notes;")
	withEdition(t, sampleEdition("sample", "000003_bad.sql", "CREATE TABLE sample_half (id BIGINT);\nnot sql;"))
	if err := openRelease(url, migrationsFS); err == nil {
		t.Fatal("a broken migration passed")
	}
	UseEdition(nil)
	if err := openRelease(url, migrationsFS); err != nil {
		t.Fatalf("the broken one left something: %v", err)
	}
	for _, e := range []*EditionSchema{first, dropped} {
		UseEdition(e)
		if err := openRelease(url, migrationsFS); err != nil {
			t.Fatal(err)
		}
	}
	UseEdition(first)
	if err := openRelease(url, migrationsFS); !errors.Is(err, ErrSchemaTooNew) {
		t.Errorf("before the contract: %v", err)
	}
}

func TestEditionKeepsActivity(t *testing.T) {
	withEdition(t, sampleEdition("sample"))
	db, err := openURLWith(rollingURL(t), migrationsFS)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	ctx, now := t.Context(), time.Now()
	var ids []int64
	for range 2 {
		a := &Activity{At: now.Add(-time.Hour), Category: CategoryFile, Action: "file.read", Outcome: OutcomeSuccess}
		if err := db.Activities().Record(ctx, a); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, a.ID)
	}
	if _, err := db.ExecContext(ctx, db.Dialect.Rebind(`INSERT INTO sample_notes (activity_id) VALUES (?)`), ids[0]); err != nil {
		t.Fatal(err)
	}
	if n, err := db.Activities().DeleteOlderThan(ctx, now); err != nil || n != 1 {
		t.Fatalf("deleted %d, %v", n, err)
	}
	if left, err := db.Activities().ByIDs(ctx, ids, false); err != nil || len(left) != 1 || left[0].ID != ids[0] {
		t.Errorf("left %v, %v", left, err)
	}
}

func TestCopyEditionToPostgres(t *testing.T) {
	if !OnPostgres() {
		t.Skip("PostgreSQL run only (PLATYPUS_TEST_DB=postgres)")
	}
	ctx := t.Context()
	open := func(url string, e *EditionSchema) *DB {
		t.Helper()
		UseEdition(e)
		db, err := openURLWith(url, migrationsFS)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = db.Close() })
		return db
	}
	withEdition(t, sampleEdition("sample"))
	older := open(t.TempDir()+"/older.db", sampleEdition("sample"))
	newer := sampleEdition("sample", "000003_more.sql", "CREATE TABLE sample_more (id BIGINT PRIMARY KEY);")
	src, dst := open(t.TempDir()+"/src.db", newer), open(rollingURL(t), newer)
	a := &Activity{At: time.Now(), Category: CategoryFile, Action: "file.read", Outcome: OutcomeSuccess}
	if err := src.Activities().Record(ctx, a); err != nil {
		t.Fatal(err)
	}
	if _, err := src.ExecContext(ctx, `INSERT INTO sample_notes (activity_id, note) VALUES (?, 'mine')`, a.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := CopySQLiteToPostgres(ctx, older, dst, CopyOptions{}); err == nil {
		t.Error("another schema of the edition was copied")
	}
	if _, err := CopySQLiteToPostgres(ctx, src, dst, CopyOptions{}); err != nil {
		t.Fatal(err)
	}
	var note string
	if err := dst.QueryRowContext(ctx, `SELECT note FROM sample_notes`).Scan(&note); err != nil || note != "mine" {
		t.Errorf("%q, %v", note, err)
	}
	if name, schema, err := dst.Edition(ctx); name != "sample" || schema != 3 || err != nil {
		t.Errorf("%s %d %v", name, schema, err)
	}
}

// Replicas of an edition may start at once on the database of the open one.
func TestEditionStartsTogether(t *testing.T) {
	url := rollingURL(t)
	if err := openRelease(url, migrationsFS); err != nil {
		t.Fatal(err)
	}
	withEdition(t, sampleEdition("sample"))
	errs := make(chan error)
	for range 4 {
		go func() { errs <- openRelease(url, migrationsFS) }()
	}
	for range 4 {
		if err := <-errs; err != nil {
			t.Error(err)
		}
	}
}
