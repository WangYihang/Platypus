package storage

import (
	"context"
	"database/sql"
	"fmt"
	"sync/atomic"
	"testing"
	"time"
)

// BenchmarkPGWriteLock measures the write lock (pgdriver.go) when 1 or 3
// replicas write at once, with and without it; docs/design/multi-replica.md
// has the numbers.
//
//	PLATYPUS_TEST_DB=postgres go test ./internal/storage -run '^$' -bench PGWriteLock
func BenchmarkPGWriteLock(b *testing.B) {
	if !onPostgres() {
		b.Skip("PostgreSQL only (PLATYPUS_TEST_DB=postgres)")
	}
	url := newPGDatabase(b)
	for _, pools := range []int{1, 3} {
		b.Run(fmt.Sprintf("locked/pools=%d", pools), func(b *testing.B) {
			dbs := make([]beginner, pools)
			for i := range dbs {
				db, err := OpenURL(url)
				if err != nil {
					b.Fatal(err)
				}
				defer func() { _ = db.Close() }()
				dbs[i] = db
			}
			benchWriteTx(b, dbs, `INSERT INTO cluster_leases (name, holder, epoch, acquired_at, expires_at)
				VALUES (?, 'bench', 1, ?, ?) ON CONFLICT(name) DO UPDATE SET epoch = cluster_leases.epoch + 1`)
		})
		b.Run(fmt.Sprintf("unlocked/pools=%d", pools), func(b *testing.B) {
			dbs := make([]beginner, pools)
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

type beginner interface {
	BeginTx(ctx context.Context, opts *sql.TxOptions) (*sql.Tx, error)
}

func benchWriteTx(b *testing.B, dbs []beginner, upsert string) {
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
