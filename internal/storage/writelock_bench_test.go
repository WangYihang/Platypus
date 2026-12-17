package storage

import (
	"context"
	"database/sql"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage/pgtest"
)

// BenchmarkPGWriteLock measures what the global write lock (pgdriver.go)
// costs when several replicas write at once (#425): small write
// transactions (BEGIN, one upsert, COMMIT) from 1 or 3 connection pools,
// with the lock (storage.DB) and without it (plain pgx, for comparison).
// PostgreSQL only:
//
//	PLATYPUS_TEST_DB=postgres go test ./internal/storage -run '^$' -bench PGWriteLock
//
// docs/design/multi-replica.md records the numbers and the decision.
func BenchmarkPGWriteLock(b *testing.B) {
	if !onPostgres() {
		b.Skip("PostgreSQL only (PLATYPUS_TEST_DB=postgres)")
	}
	url := pgtest.NewDatabase(b, pgTemplate(b))
	for _, pools := range []int{1, 3} {
		b.Run(fmt.Sprintf("locked/pools=%d", pools), func(b *testing.B) {
			dbs := make([]*sql.DB, pools)
			for i := range dbs {
				db, err := OpenURL(url)
				if err != nil {
					b.Fatal(err)
				}
				defer func() { _ = db.Close() }()
				dbs[i] = db.DB
			}
			benchWriteTx(b, dbs, `INSERT INTO cluster_leases (name, holder, epoch, acquired_at, expires_at)
				VALUES (?, 'bench', 1, ?, ?) ON CONFLICT(name) DO UPDATE SET epoch = cluster_leases.epoch + 1`)
		})
		b.Run(fmt.Sprintf("unlocked/pools=%d", pools), func(b *testing.B) {
			dbs := make([]*sql.DB, pools)
			for i := range dbs {
				db, err := sql.Open("pgx", url)
				if err != nil {
					b.Fatal(err)
				}
				defer func() { _ = db.Close() }()
				dbs[i] = db
			}
			benchWriteTx(b, dbs, `INSERT INTO cluster_leases (name, holder, epoch, acquired_at, expires_at)
				VALUES ($1, 'bench', 1, $2, $3) ON CONFLICT(name) DO UPDATE SET epoch = cluster_leases.epoch + 1`)
		})
	}
}

func benchWriteTx(b *testing.B, dbs []*sql.DB, upsert string) {
	var next atomic.Int64
	b.SetParallelism(4) // 4×GOMAXPROCS writers spread over the pools
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		i := next.Add(1)
		db := dbs[int(i)%len(dbs)]
		ctx := context.Background()
		for pb.Next() {
			now := time.Now().UTC()
			tx, err := db.BeginTx(ctx, nil)
			if err != nil {
				b.Error(err)
				return
			}
			if _, err := tx.ExecContext(ctx, upsert, fmt.Sprintf("bench-%d", i%64), now, now); err != nil {
				_ = tx.Rollback()
				b.Error(err)
				return
			}
			if err := tx.Commit(); err != nil {
				b.Error(err)
				return
			}
		}
	})
}
