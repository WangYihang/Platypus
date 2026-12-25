package storagetest

import (
	"database/sql"
	"testing"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/pgtest"
)

// connections are few, as each of them is told to refuse writes, and enough
// for queries within others.
const connections = 8

// BlockWrites makes every write of db fail, as with a full disk, until allow
// is called; reads work.
func BlockWrites(tb testing.TB, db *storage.DB) (allow func()) {
	tb.Helper()
	block, free := `PRAGMA query_only = ON`, `PRAGMA query_only = OFF`
	if pgtest.Enabled() {
		block, free = `SET SESSION CHARACTERISTICS AS TRANSACTION READ ONLY`, `SET SESSION CHARACTERISTICS AS TRANSACTION READ WRITE`
	}
	db.LimitConnections(connections)
	run := func(q string) {
		tb.Helper()
		all := make([]*sql.Conn, connections)
		for i := range all {
			conn, err := db.Conn(tb.Context())
			if err == nil {
				_, err = conn.ExecContext(tb.Context(), q)
			}
			if err != nil {
				tb.Fatalf("%s: %v", q, err)
			}
			all[i] = conn
		}
		for _, conn := range all {
			_ = conn.Close() // back to the pool
		}
	}
	run(block)
	return func() { run(free) }
}
