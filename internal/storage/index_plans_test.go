package storage_test

import (
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/storage"
)

// indexPlan is how the database reads q. PostgreSQL, which reads a small table
// whole, is told not to, nor to do what else off says.
func indexPlan(t *testing.T, db *storage.DB, q string, off ...string) string {
	t.Helper()
	if !onPostgres(db) {
		return queryPlan(t, db, "EXPLAIN QUERY PLAN "+q)
	}
	tx, err := db.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	for _, s := range append(off, "seqscan") {
		if _, err := tx.ExecContext(t.Context(), `SET LOCAL enable_`+s+` = off`); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := tx.QueryContext(t.Context(), "EXPLAIN (COSTS OFF) "+q)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var plan []string
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			t.Fatal(err)
		}
		plan = append(plan, line)
	}
	return strings.Join(plan, "; ")
}

// The activities of a target come from one index, with or without its type.
func TestActivitiesOfTargetUseIndex(t *testing.T) {
	db := storage.OpenTestDB(t, ":memory:")
	for _, q := range []string{
		`SELECT id FROM activities WHERE target_id = 'h' AND outcome = 'success'`,
		`SELECT id FROM activities WHERE target_type = 'host' AND target_id = 'h' ORDER BY at DESC, id DESC LIMIT 20`,
		`SELECT at FROM activities WHERE target_type = 'host' AND target_id = 'h' AND coalesce_key IS NULL ORDER BY at LIMIT 1`,
	} {
		plan := indexPlan(t, db, q)
		if !strings.Contains(plan, "idx_activities_target_at") || strings.Contains(plan, "TEMP B-TREE") || strings.Contains(plan, "Sort") {
			t.Errorf("%s\nplan = %q; want idx_activities_target_at without a sort", q, plan)
		}
	}
}

// A search until a time starts in the index at that time.
func TestCommandHistoryUntilSkipsNewer(t *testing.T) {
	db := storage.OpenTestDB(t, ":memory:")
	where, _ := storage.HistorySearchWhere(storage.CommandHistorySearch{ProjectID: "p", UntilUnix: 5})
	plan := indexPlan(t, db, `SELECT id FROM host_command_history WHERE `+strings.NewReplacer("project_id = ?", "project_id = 'p'", "?", "5").Replace(where)+
		` ORDER BY occurred_at_unix DESC, first_seen_at_unix DESC, entry_index DESC, id DESC LIMIT 200`, "bitmapscan")
	want := "project_id=? AND occurred_at_unix<?"
	if onPostgres(db) {
		want = "Index Cond: ((project_id = 'p'::text) AND (occurred_at_unix <= 5))"
	}
	if !strings.Contains(plan, "idx_host_command_history_project_order") || !strings.Contains(plan, want) {
		t.Errorf("plan = %q; want idx_host_command_history_project_order with %q", plan, want)
	}
}

// PostgreSQL finds a part of a command in an index.
func TestCommandHistorySearchUsesIndex(t *testing.T) {
	db := storage.OpenTestDB(t, ":memory:")
	if !onPostgres(db) {
		t.Skip("PostgreSQL only")
	}
	where, _ := storage.HistorySearchWhere(storage.CommandHistorySearch{ProjectID: "p", Query: "docker"})
	// Without the project, whose index is as good for an empty table.
	plan := indexPlan(t, db, `SELECT COUNT(*) FROM host_command_history WHERE `+
		strings.NewReplacer("project_id = ?", "1 = 1", "?", "'%docker%'").Replace(where), "indexscan", "indexonlyscan")
	if !strings.Contains(plan, "idx_host_command_history_command") {
		t.Errorf("plan = %q; want idx_host_command_history_command", plan)
	}
}
