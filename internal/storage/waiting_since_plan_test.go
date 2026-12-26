package storage

import (
	"strings"
	"testing"
)

// TestWhoWaitsIsJoinedByHost: right after a stop PostgreSQL expects no ended
// links, and any way to join them seems cheap to it. None may compare each host
// with each link.
func TestWhoWaitsIsJoinedByHost(t *testing.T) {
	if !onPostgres() {
		t.Skip("SQLite looks each link up by its id")
	}
	db := openTestDB(t, ":memory:")
	tx, err := db.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	// Leave it the way that was slow.
	for _, way := range []string{"hashjoin", "mergejoin", "seqscan", "bitmapscan"} {
		if _, err := tx.ExecContext(t.Context(), "SET LOCAL enable_"+way+" = off"); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := tx.QueryContext(t.Context(), "EXPLAIN "+waitingSinceQuery("", "1 = 0", ""), "p")
	if err != nil {
		t.Fatal(err)
	}
	lines, err := scanStrings(rows)
	if err != nil {
		t.Fatal(err)
	}
	plan := strings.Join(lines, "\n")
	if !strings.Contains(plan, "hashed SubPlan") {
		t.Errorf("the open links are read anew for each host:\n%s", plan)
	}
	if _, link, _ := strings.Cut(plan, "on sessions s "); !strings.Contains(firstCond(link), "host_id = h.id") {
		t.Errorf("hosts are not joined to their links by an index:\n%s", plan)
	}
}

// firstCond is the first condition of an index in plan.
func firstCond(plan string) string {
	_, cond, _ := strings.Cut(plan, "Index Cond:")
	cond, _, _ = strings.Cut(cond, "\n")
	return cond
}
