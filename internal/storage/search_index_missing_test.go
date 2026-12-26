package storage

import (
	"bytes"
	"database/sql"
	"log/slog"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/storage/pgtest"
)

// A user who may not create the extension pg_trgm gets a server that works and
// says what to do.
func TestSearchWithoutTrigramExtension(t *testing.T) {
	if !onPostgres() {
		t.Skip("PostgreSQL run only (PLATYPUS_TEST_DB=postgres)")
	}
	url := pgtest.NewDatabase(t, "")
	admin, err := sql.Open("pgx", url)
	must(t, err)
	const role = "platypus_test_lowly"
	_, err = admin.ExecContext(t.Context(), `
		DO $$ BEGIN CREATE ROLE `+role+`; EXCEPTION WHEN duplicate_object OR unique_violation THEN NULL; END $$;
		GRANT CREATE ON SCHEMA public TO `+role+`; CREATE EXTENSION unaccent`)
	must(t, err)
	must(t, admin.Close())

	var said bytes.Buffer
	old := log.L
	log.L = slog.New(slog.NewTextHandler(&said, nil))
	defer func() { log.L = old }()
	db, err := OpenURL(url + "&role=" + role)
	must(t, err)
	defer func() { _ = db.Close() }()
	if n := strings.Count(said.String(), "database.search_index_missing"); n != 1 {
		t.Errorf("said it %d times: %s", n, said.String())
	}

	project := seedProjectForCluster(t, db)
	h, err := db.Hosts().Upsert(t.Context(), &HostIdentity{ProjectID: project, Fingerprint: "fp"})
	must(t, err)
	_, err = db.CommandHistory().UpsertEntries(t.Context(), h.ID, project, []*CommandHistoryEntry{{SourcePath: "/h", Command: "docker ps"}}, 1)
	must(t, err)
	found, err := db.CommandHistory().Search(t.Context(), AllHosts(), CommandHistorySearch{ProjectID: project, Query: "OCKER"})
	must(t, err)
	if found.Total != 1 {
		t.Errorf("found %d commands, want 1", found.Total)
	}
}

// The migration counts the table after it made the index. Without that,
// PostgreSQL takes every text for a rare one, and a common one took 500 ms, not 2.
func TestSearchIndexHasStatistics(t *testing.T) {
	if !onPostgres() {
		t.Skip("PostgreSQL run only (PLATYPUS_TEST_DB=postgres)")
	}
	url := pgtest.NewDatabase(t, "")
	before, err := openURLWith(url, migrationsBefore(t, "000158"))
	must(t, err)
	project := seedProjectForCluster(t, before)
	h, err := before.Hosts().Upsert(t.Context(), &HostIdentity{ProjectID: project, Fingerprint: "fp"})
	must(t, err)
	_, err = before.CommandHistory().UpsertEntries(t.Context(), h.ID, project, []*CommandHistoryEntry{{SourcePath: "/h", Command: "docker ps"}}, 1)
	must(t, err)
	must(t, before.Close())

	db, err := OpenURL(url)
	must(t, err)
	defer func() { _ = db.Close() }()
	var n int
	must(t, db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM pg_stats WHERE tablename = 'idx_host_command_history_command'`).Scan(&n))
	if n != 1 {
		t.Errorf("statistics of the index: %d, want 1", n)
	}
}
