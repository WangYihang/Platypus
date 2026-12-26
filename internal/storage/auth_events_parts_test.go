package storage_test

import (
	"testing"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
)

// Many events are stored in parts. One that breaks off after the first loses
// and doubles nothing when the host is collected from again, also where the two
// records of a sign-in are in different parts.
func TestAuthEvents_PartsLoseAndDoubleNothing(t *testing.T) {
	db := storagetest.OpenDB(t)
	h := storagetest.SeedFleet(t, db, 1, 1).Hosts[0][0]
	page := func() (events []*storage.AuthEvent) {
		for i := range 1201 {
			at := float64(i * 60)
			events = append(events, authEvent("journal", "login", "alice", at), authEvent("wtmp", "login", "alice", at+1))
		}
		return events
	}
	const all, brokenOff = 2402, 1001
	if n := insertAuth(t, db, h, page()[:brokenOff]...); n != brokenOff {
		t.Fatalf("%d stored, want %d", n, brokenOff)
	}
	if n := insertAuth(t, db, h, page()...); n != all-brokenOff {
		t.Errorf("%d stored the second time, want %d", n, all-brokenOff)
	}
	if n := insertAuth(t, db, h, page()...); n != 0 {
		t.Errorf("%d stored the third time", n)
	}
	var rows, seconds int
	if err := db.QueryRowContext(t.Context(), `SELECT COUNT(*), COUNT(CASE WHEN dup_of <> '' THEN 1 END) FROM host_auth_events`).Scan(&rows, &seconds); err != nil || rows != all || seconds != all/2 {
		t.Errorf("%d rows, %d of them second records, %v; want %d and %d", rows, seconds, err, all, all/2)
	}
}
