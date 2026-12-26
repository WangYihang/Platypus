package storage

import (
	"strings"
	"testing"
)

// TestNearEventsAreFoundByTime: the search runs while nothing else can be
// written. It must read the events around the new ones, not all of the host.
func TestNearEventsAreFoundByTime(t *testing.T) {
	if !onPostgres() {
		t.Skip("SQLite looks each span up, see TestAuthEventPagesReadAnIndexInOrder")
	}
	db := openTestDB(t, ":memory:")
	tx, err := db.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	// The table is empty here, and reading all of it the cheapest.
	if _, err := tx.ExecContext(t.Context(), "SET LOCAL enable_seqscan = off"); err != nil {
		t.Fatal(err)
	}
	rows, err := tx.QueryContext(t.Context(), "EXPLAIN "+nearEventsQuery(2), 1, 2, 5, 6, "h", 1, 6)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var plan strings.Builder
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			t.Fatal(err)
		}
		plan.WriteString(line + "\n")
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	for line := range strings.Lines(plan.String()) {
		if strings.Contains(line, "Index Cond") && strings.Contains(line, "ts_us >=") {
			return
		}
	}
	t.Errorf("the index is not searched by time:\n%s", &plan)
}
