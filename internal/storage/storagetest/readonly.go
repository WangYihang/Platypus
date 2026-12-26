package storagetest

import (
	"database/sql"
	"testing"

	"github.com/WangYihang/Platypus/internal/storage"
)

// connections are few, as each of them is told to refuse writes, and enough
// for queries within others.
const connections = 8

// BlockWrites makes every write of db fail, as with a full disk, until allow
// is called; reads work.
func BlockWrites(tb testing.TB, db *storage.DB) (allow func()) {
	tb.Helper()
	block, free := `PRAGMA query_only = ON`, `PRAGMA query_only = OFF`
	if db.Dialect.Name() == "postgres" {
		block, free = `SET SESSION CHARACTERISTICS AS TRANSACTION READ ONLY`, `SET SESSION CHARACTERISTICS AS TRANSACTION READ WRITE`
	}
	db.LimitConnections(connections)
	pools := []*sql.DB{db.PoolStats().Connections}
	if w := db.PoolStats().Writer; w != nil {
		pools = append(pools, w)
	}
	run := func(pool *sql.DB, q string) {
		tb.Helper()
		all := make([]*sql.Conn, pool.Stats().MaxOpenConnections)
		for i := range all {
			conn, err := pool.Conn(tb.Context())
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
	each := func(q string) {
		for _, pool := range pools {
			run(pool, q)
		}
	}
	each(block)
	return func() { each(free) }
}
