package storage_test

import (
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/storage"
)

// TestReadingAHostReadsNoOtherLinks: whether a host has an open link comes with
// every read of it, so that must not cost more with every other host.
func TestReadingAHostReadsNoOtherLinks(t *testing.T) {
	storage.SkipOnPostgres(t, "EXPLAIN QUERY PLAN is SQLite's")
	db := storage.OpenTestDB(t, ":memory:")
	plan := queryPlan(t, db, `EXPLAIN QUERY PLAN SELECT `+storage.HostUnlinkedSQL("hosts")+` FROM hosts WHERE agent_id = 'a'`)
	if !strings.Contains(plan, "idx_sessions_open (host_id=?)") || strings.Contains(plan, "SCAN") {
		t.Errorf("plan = %q; want a search of idx_sessions_open and no scan", plan)
	}
}
