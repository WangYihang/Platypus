package storage_test

import (
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/storage"
)

// TestAuthEventPagesReadAnIndexInOrder: the indexes do not have the id of
// the events (#560), so a page sorts those of the same time by it, and
// nothing more: not all events of the host or project.
func TestAuthEventPagesReadAnIndexInOrder(t *testing.T) {
	storage.SkipOnPostgres(t, "EXPLAIN QUERY PLAN is SQLite's")
	db := storage.OpenTestDB(t, ":memory:")
	for _, c := range []struct{ index, where string }{
		{"host_ts", `host_id = 'h'`},
		{"host_kind_ts", `host_id = 'h' AND kind = 'login'`},
		{"project_ts", `project_id = 'p'`},
		{"ip_ts", `project_id = 'p' AND remote_ip = 'i' AND remote_ip <> ''`},
		{"user_ts", `project_id = 'p' AND username = 'u' AND username <> ''`},
	} {
		for _, cursor := range []string{"", " AND (ts_us, id) < (5, 'x')"} {
			plan := queryPlan(t, db, "EXPLAIN QUERY PLAN SELECT * FROM host_auth_events WHERE "+c.where+cursor+" ORDER BY ts_us DESC, id DESC LIMIT 50")
			if !strings.Contains(plan, "idx_host_auth_events_"+c.index+" (") ||
				strings.Contains(strings.ReplaceAll(plan, "TEMP B-TREE FOR LAST TERM", ""), "TEMP B-TREE") {
				t.Errorf("%s%s: plan = %q; want a search of idx_host_auth_events_%s that sorts only by id", c.where, cursor, plan, c.index)
			}
		}
	}
	// The login alerts' question what is new.
	plan := queryPlan(t, db, `EXPLAIN QUERY PLAN SELECT MIN(ts_us) FROM host_auth_events
		WHERE host_id = 'h' AND dup_of = '' AND kind IN ('login', 'login_failed') AND collected_at_unix >= 5 AND ts_us >= 5`)
	if !strings.Contains(plan, "ts_us>") {
		t.Errorf("new attempts: plan = %q; want a search with the time of the event", plan)
	}
}
