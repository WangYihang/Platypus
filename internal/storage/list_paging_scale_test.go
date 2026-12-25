package storage_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
)

// Benchmarks of the paged REST lists on a fleet-sized project:
//
//	go test ./internal/storage -run '^$' -bench ListPaging -benchtime 20x
//
// (PLATYPUS_SKIP_POSTGRES=1 for SQLite alone; PLATYPUS_TEST_DB=postgres
// for PostgreSQL alone). first and last are one page of 50 at either end
// of the list; walk reads every page of 200.

const benchListRows = 5000

type benchList struct {
	name string
	page func(storage.PageOpts) (n int, next string, err error)
}

func benchListSeed(b *testing.B) []benchList {
	b.Helper()
	db := storagetest.OpenDB(b)
	f := storagetest.SeedFleet(b, db, 1, benchListRows)
	ctx := context.Background()
	proj := f.Projects[0]
	hostIDs := make([]string, 0, benchListRows)
	for i, h := range f.Hosts[0] {
		hostIDs = append(hostIDs, h.ID)
		if err := db.HostAnnotations().SetTag(ctx, h.ID, proj.ID, "env", fmt.Sprint(i%3), f.Admin.ID, 1); err != nil {
			b.Fatal(err)
		}
	}
	base := time.Now().UTC()
	for i := range benchListRows {
		if err := db.FileTransfers().Create(ctx, &storage.FileTransfer{
			ID: fmt.Sprintf("ft-%05d", i), ProjectID: proj.ID, HostID: hostIDs[i%len(hostIDs)], UserID: f.Admin.ID,
			Direction: storage.TransferDirectionDownload, Kind: storage.TransferKindArchive, Format: "tar.gz",
			PathsJSON: `["/etc"]`, Status: storage.TransferStatusDone, StartedAt: base.Add(-time.Duration(i) * time.Second),
		}); err != nil {
			b.Fatal(err)
		}
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		b.Fatal(err)
	}
	for i := range benchListRows {
		if err := db.IssuedCerts().InsertTx(ctx, tx, &storage.IssuedCert{
			Serial: int64(i + 1), ProjectID: proj.ID, AgentID: fmt.Sprintf("ag-%d", i%1000), CertPEM: "c", PubKeyPEM: "k",
			IssuedAt: base, NotBefore: base.Add(-time.Minute), NotAfter: base.Add(time.Hour), IssuedReason: "rotation",
		}); err != nil {
			b.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		b.Fatal(err)
	}
	if storagetest.Engine() == "postgres" { // planner statistics, as autovacuum would gather
		if _, err := db.ExecContext(ctx, "ANALYZE"); err != nil {
			b.Fatal(err)
		}
	}
	return []benchList{
		{"hosts", func(p storage.PageOpts) (int, string, error) {
			pg, err := db.Hosts().ListPage(ctx, storage.AllHosts(), storage.HostListOpts{ProjectIDs: []string{proj.ID}, PageOpts: p})
			if err != nil {
				return 0, "", err
			}
			ids := make([]string, len(pg.Hosts))
			for i, h := range pg.Hosts {
				ids[i] = h.ID
			}
			// What a page of the REST list also reads.
			if _, err := db.HostAnnotations().TagsByHosts(ctx, ids); err != nil {
				return 0, "", err
			}
			_, err = db.SecurityScans().LatestSummariesForHosts(ctx, ids)
			return len(ids), pg.NextCursor, err
		}},
		{"transfers", func(p storage.PageOpts) (int, string, error) {
			rows, next, err := db.FileTransfers().List(ctx, storage.AllHosts(), storage.FileTransferFilter{ProjectID: proj.ID, PageOpts: p})
			return len(rows), next, err
		}},
		{"certs", func(p storage.PageOpts) (int, string, error) {
			rows, next, err := db.IssuedCerts().ListByProject(ctx, proj.ID, false, base, p)
			return len(rows), next, err
		}},
	}
}

func BenchmarkListPaging(b *testing.B) {
	for _, l := range benchListSeed(b) {
		// The cursor of the last page of 50.
		last := ""
		for seen := 0; seen < benchListRows-storage.DefaultPageLimit; {
			n, next, err := l.page(storage.PageOpts{Cursor: last})
			if err != nil || n == 0 {
				b.Fatal(n, err)
			}
			seen, last = seen+n, next
		}
		for _, c := range []struct {
			name   string
			cursor string
		}{{"first", ""}, {"last", last}} {
			b.Run(fmt.Sprintf("%s/%s/rows=%d/%s", storagetest.Engine(), l.name, benchListRows, c.name), func(b *testing.B) {
				for b.Loop() {
					if n, _, err := l.page(storage.PageOpts{Cursor: c.cursor}); err != nil || n != storage.DefaultPageLimit {
						b.Fatalf("%d rows, %v", n, err)
					}
				}
			})
		}
		b.Run(fmt.Sprintf("%s/%s/rows=%d/walk", storagetest.Engine(), l.name, benchListRows), func(b *testing.B) {
			for b.Loop() {
				total := 0
				for cursor := ""; ; {
					n, next, err := l.page(storage.PageOpts{Limit: storage.MaxPageLimit, Cursor: cursor})
					if err != nil {
						b.Fatal(err)
					}
					if total += n; next == "" {
						break
					}
					cursor = next
				}
				if total != benchListRows {
					b.Fatalf("walked %d rows", total)
				}
			}
		})
	}
}

// BenchmarkHostList is what the web UI's host list asks for: a page of
// 100 in every order and with filters, from the start and from the
// middle, and the counts beside it.
func BenchmarkHostList(b *testing.B) {
	db := storagetest.OpenDB(b)
	f := storagetest.SeedFleet(b, db, 1, benchListRows)
	ctx := context.Background()
	proj := f.Projects[0]
	for i, h := range f.Hosts[0] {
		if err := db.HostAnnotations().SetTag(ctx, h.ID, proj.ID, "env", fmt.Sprint(i%3), f.Admin.ID, 1); err != nil {
			b.Fatal(err)
		}
	}
	if storagetest.Engine() == "postgres" {
		if _, err := db.ExecContext(ctx, "ANALYZE"); err != nil {
			b.Fatal(err)
		}
	}
	after := time.Now().Add(-time.Minute)
	oldBuilds, err := db.Hosts().Builds(ctx, storage.AllHosts(), []string{proj.ID})
	if err != nil {
		b.Fatal(err)
	}
	both := []storage.HostState{storage.HostStateOnline, storage.HostStateOffline}
	for _, c := range []struct {
		name string
		opts storage.HostListOpts
	}{
		{"hostname", storage.HostListOpts{States: both}},
		{"os", storage.HostListOpts{States: both, Sort: storage.HostSortOS}},
		{"last_seen", storage.HostListOpts{States: both, Sort: storage.HostSortLastSeen, Desc: true}},
		{"cpu", storage.HostListOpts{States: both, Sort: storage.HostSortCPU, Desc: true}},
		{"memory", storage.HostListOpts{States: both, Sort: storage.HostSortMemory, Desc: true}},
		{"search", storage.HostListOpts{States: both, Query: "host-0"}},
		{"filters", storage.HostListOpts{States: both, Platforms: []string{"ubuntu"}, Tags: []storage.TagFilter{{Key: "env", Value: "0"}}}},
		{"outdated", storage.HostListOpts{States: both, NeedsUpgrade: true, OldBuilds: oldBuilds}},
	} {
		c.opts.ProjectIDs, c.opts.OnlineAfter, c.opts.Limit = []string{proj.ID}, after, 100
		for _, at := range []string{"first", "middle"} {
			b.Run(fmt.Sprintf("%s/%s/%s", storagetest.Engine(), c.name, at), func(b *testing.B) {
				o := c.opts
				for i := 0; at == "middle" && i < 8; i++ {
					pg, err := db.Hosts().ListPage(ctx, storage.AllHosts(), o)
					if err != nil || pg.NextCursor == "" {
						b.Fatal(pg, err)
					}
					o.Cursor = pg.NextCursor
				}
				for b.Loop() {
					if pg, err := db.Hosts().ListPage(ctx, storage.AllHosts(), o); err != nil || len(pg.Hosts) != 100 {
						b.Fatal(err)
					}
				}
			})
		}
	}
	b.Run(storagetest.Engine()+"/facets", func(b *testing.B) {
		for b.Loop() {
			if _, err := db.Hosts().Facets(ctx, storage.AllHosts(), proj.ID, after); err != nil {
				b.Fatal(err)
			}
		}
	})
}
