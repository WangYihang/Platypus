package storage_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
)

// Scale tests and benchmarks of the host inventory tables (#480). The
// tests are small and assert the caps; the benchmarks run the same
// queries on fleet-sized data:
//
//	scripts/task bench:inventory
//
// or, for one engine, go test ./internal/storage -run '^$' -bench Inventory
// -benchmem (PLATYPUS_SKIP_POSTGRES=1 for SQLite alone; PLATYPUS_TEST_DB=postgres
// for PostgreSQL alone). docs/design/performance.md records the numbers.

// Sizes of the benchmark datasets.
const (
	// benchHistoryRows is one host's history at the collector's cap
	// per collection.
	benchHistoryRows = 50_000
	benchFleetHosts  = 1000
	benchFleetRows   = 100 // history entries per host of the fleet
	benchBatch       = 500 // the collector's page of history entries
)

func historyIDs(t *testing.T, entries []storage.CommandHistoryEntry, seen map[string]bool) {
	t.Helper()
	for _, e := range entries {
		if seen[e.ID] {
			t.Fatalf("entry %s returned twice", e.ID)
		}
		seen[e.ID] = true
	}
}

// TestCommandHistoryPagingLimits pages one host's history and a fleet
// search to the end and checks the default and maximum page sizes.
func TestCommandHistoryPagingLimits(t *testing.T) {
	db := storage.OpenTestDB(t, ":memory:")
	ctx := context.Background()
	f := storagetest.SeedFleet(t, db, 1, 3)
	hosts := f.Hosts[0]
	const n = 2500
	storagetest.SeedHistory(t, db, hosts[:1], n, 20, benchBatch)
	storagetest.SeedHistory(t, db, hosts[1:], 10, 20, benchBatch)
	repo := db.CommandHistory()

	for _, c := range []struct{ limit, want int }{{0, 200}, {5000, 1000}, {7, 7}} {
		page, err := repo.List(ctx, hosts[0].ID, storage.CommandHistoryFilter{Limit: c.limit})
		if err != nil || page.Limit != c.want || len(page.Entries) != c.want || page.Total != n {
			t.Fatalf("limit %d: page limit %d, %d entries, total %d, err %v; want %d of %d",
				c.limit, page.Limit, len(page.Entries), page.Total, err, c.want, n)
		}
	}
	// Paging by offset at the maximum reaches every entry once, newest
	// first, and the page after the end is empty.
	seen := map[string]bool{}
	last := int64(1 << 62)
	for off := 0; ; off += 1000 {
		page, err := repo.List(ctx, hosts[0].ID, storage.CommandHistoryFilter{Limit: 1000, Offset: off})
		if err != nil {
			t.Fatal(err)
		}
		if len(page.Entries) == 0 {
			break
		}
		historyIDs(t, page.Entries, seen)
		for _, e := range page.Entries {
			if e.EntryIndex >= last {
				t.Fatalf("entry %d after %d: not newest first", e.EntryIndex, last)
			}
			last = e.EntryIndex
		}
	}
	if len(seen) != n {
		t.Fatalf("paged %d entries, want %d", len(seen), n)
	}

	// The fleet search: default 200, capped at MaxSearchLimit, the
	// query narrows the total.
	for _, c := range []struct {
		search          storage.CommandHistorySearch
		wantLimit, want int
	}{
		{storage.CommandHistorySearch{}, 200, n + 20},
		{storage.CommandHistorySearch{Limit: 1 << 20}, storage.MaxSearchLimit, n + 20},
		{storage.CommandHistorySearch{Query: "NEEDLE"}, 200, n/10 + 2},
		{storage.CommandHistorySearch{HostIDs: []string{hosts[1].ID, hosts[2].ID}}, 200, 20},
	} {
		c.search.ProjectID = f.Projects[0].ID
		page, err := repo.Search(ctx, c.search)
		if err != nil || page.Limit != c.wantLimit || page.Total != c.want || len(page.Entries) != min(c.wantLimit, c.want) {
			t.Fatalf("%+v: limit %d, total %d, %d entries, err %v; want limit %d, total %d",
				c.search, page.Limit, page.Total, len(page.Entries), err, c.wantLimit, c.want)
		}
	}
}

// TestCommandHistoryPagesNeedNoSort: one host's history and a
// project's are read newest first straight from an index. Bash keeps no
// timestamps by default, so every entry of a collection has the same
// sort time; without the entry index and id in the index, each page
// sorted the host's whole collection, and a deep page every entry
// before it (#480).
func TestCommandHistoryPagesNeedNoSort(t *testing.T) {
	storage.SkipOnPostgres(t, "EXPLAIN QUERY PLAN is SQLite's")
	db := storage.OpenTestDB(t, ":memory:")
	order := `ORDER BY occurred_at_unix DESC, first_seen_at_unix DESC, entry_index DESC, id DESC LIMIT 200 OFFSET 0`
	for _, c := range []struct{ name, index, q string }{
		{"list", "host_order", `WHERE host_id = 'h' `},
		{"list query", "host_order", `WHERE host_id = 'h' AND LOWER(command) LIKE '%x%' ESCAPE '!' `},
		{"search", "project_order", `WHERE project_id = 'p' `},
		{"search query", "project_order", `WHERE project_id = 'p' AND LOWER(command) LIKE '%x%' ESCAPE '!' `},
	} {
		plan := queryPlan(t, db, "EXPLAIN QUERY PLAN SELECT id FROM host_command_history "+c.q+order)
		if !strings.Contains(plan, "idx_host_command_history_"+c.index) || strings.Contains(plan, "TEMP B-TREE") {
			t.Errorf("%s plan = %q; want a search of idx_host_command_history_%s without a sort", c.name, plan, c.index)
		}
	}
}

// TestEnvSnapshotLargeRoundTrip stores a multi-megabyte snapshot: it
// comes back byte for byte, is stored compressed, an unchanged
// collection only touches the row, and the host keeps one row.
func TestEnvSnapshotLargeRoundTrip(t *testing.T) {
	db := storage.OpenTestDB(t, ":memory:")
	ctx := context.Background()
	f := storagetest.SeedFleet(t, db, 1, 1)
	h := f.Hosts[0][0]
	snap := storagetest.Snapshot(1000, 10, 32, 96) // about 4 MiB
	size := storagetest.SeedSnapshots(t, db, []*storage.Host{h}, snap)
	if size < 3<<20 {
		t.Fatalf("fixture is %d bytes, want a few MiB", size)
	}
	got, err := db.EnvSnapshots().Get(ctx, h.ID)
	if err != nil || len(got.Payload) != size {
		t.Fatalf("get: %d bytes, %v; want %d", len(got.Payload), err, size)
	}
	again := &storage.EnvSnapshot{HostID: h.ID, ProjectID: h.ProjectID, CollectedAtUnix: 9, UpdatedAtUnix: 9, Payload: got.Payload, ContentHash: got.ContentHash}
	if err := db.EnvSnapshots().Save(ctx, again); err != nil || !again.Unchanged {
		t.Fatalf("unchanged save: unchanged=%v err=%v", again.Unchanged, err)
	}
	u, err := db.InventoryUsage(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if u.EnvSnapshots != 1 || u.EnvRawBytes != int64(size) || u.EnvStoredBytes*10 > u.EnvRawBytes {
		t.Fatalf("usage %+v: want one row of %d bytes stored compressed", u, size)
	}
}

// --- benchmarks ---

// benchHistoryHost is one host holding benchHistoryRows entries.
func benchHistoryHost(b *testing.B) (*storage.DB, *storage.Host) {
	db := storagetest.OpenDB(b)
	h := storagetest.SeedFleet(b, db, 1, 1).Hosts[0][0]
	start := time.Now()
	storagetest.SeedHistory(b, db, []*storage.Host{h}, benchHistoryRows, 60, benchBatch)
	b.Logf("%s: seeded %d history rows in %d batches of %d in %s", storagetest.Engine(), benchHistoryRows, benchHistoryRows/benchBatch, benchBatch, time.Since(start))
	return db, h
}

func BenchmarkInventoryHistoryUpsert(b *testing.B) {
	db, h := benchHistoryHost(b)
	ctx := context.Background()
	repo := db.CommandHistory()
	seen := storagetest.History(benchBatch, 60, false)
	// One collection's page: new rows appended to a host that already
	// holds benchHistoryRows, and the same page seen again.
	b.Run(fmt.Sprintf("%s/new/batch=%d", storagetest.Engine(), benchBatch), func(b *testing.B) {
		next := int64(benchHistoryRows)
		for b.Loop() {
			batch := storagetest.History(benchBatch, 60, false)
			for _, e := range batch {
				e.EntryIndex += next
			}
			next += benchBatch
			if _, err := repo.UpsertEntries(ctx, h.ID, h.ProjectID, batch, 1_700_000_001); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run(fmt.Sprintf("%s/reseen/batch=%d", storagetest.Engine(), benchBatch), func(b *testing.B) {
		for b.Loop() {
			if _, err := repo.UpsertEntries(ctx, h.ID, h.ProjectID, seen, 1_700_000_002); err != nil {
				b.Fatal(err)
			}
		}
	})
}

func BenchmarkInventoryHistoryList(b *testing.B) {
	db, h := benchHistoryHost(b)
	ctx := context.Background()
	repo := db.CommandHistory()
	for _, c := range []struct {
		name string
		f    storage.CommandHistoryFilter
	}{
		{"first", storage.CommandHistoryFilter{Limit: 200}},
		{"last", storage.CommandHistoryFilter{Limit: 200, Offset: benchHistoryRows - 200}},
		{"query", storage.CommandHistoryFilter{Limit: 200, Query: "needle"}},
	} {
		b.Run(fmt.Sprintf("%s/rows=%d/%s", storagetest.Engine(), benchHistoryRows, c.name), func(b *testing.B) {
			for b.Loop() {
				page, err := repo.List(ctx, h.ID, c.f)
				if err != nil || len(page.Entries) != 200 {
					b.Fatalf("%d entries, %v", len(page.Entries), err)
				}
			}
		})
	}
	// Every page at the REST maximum, as an export or a UI scroll would.
	b.Run(fmt.Sprintf("%s/rows=%d/walk-1000", storagetest.Engine(), benchHistoryRows), func(b *testing.B) {
		for b.Loop() {
			got := 0
			for off := 0; off < benchHistoryRows; off += 1000 {
				page, err := repo.List(ctx, h.ID, storage.CommandHistoryFilter{Limit: 1000, Offset: off})
				if err != nil {
					b.Fatal(err)
				}
				got += len(page.Entries)
			}
			if got != benchHistoryRows {
				b.Fatalf("walked %d rows", got)
			}
		}
	})
}

func BenchmarkInventoryHistorySearch(b *testing.B) {
	db := storagetest.OpenDB(b)
	ctx := context.Background()
	f := storagetest.SeedFleet(b, db, 1, benchFleetHosts)
	start := time.Now()
	storagetest.SeedHistory(b, db, f.Hosts[0], benchFleetRows, 60, benchBatch)
	b.Logf("%s: seeded %d hosts x %d history rows in %s", storagetest.Engine(), benchFleetHosts, benchFleetRows, time.Since(start))
	total := benchFleetHosts * benchFleetRows
	some := make([]string, 50)
	for i := range some {
		some[i] = f.Hosts[0][i*7].ID
	}
	repo := db.CommandHistory()
	for _, c := range []struct {
		name string
		s    storage.CommandHistorySearch
		want int
	}{
		{"first", storage.CommandHistorySearch{Limit: 200}, 200},
		{"last", storage.CommandHistorySearch{Limit: 200, Offset: total - 200}, 200},
		{"query", storage.CommandHistorySearch{Limit: 200, Query: "needle"}, 200},
		{"hosts=50", storage.CommandHistorySearch{Limit: 200, HostIDs: some}, 200},
		{"export", storage.CommandHistorySearch{Limit: storage.MaxSearchLimit}, storage.MaxSearchLimit},
	} {
		c.s.ProjectID = f.Projects[0].ID
		b.Run(fmt.Sprintf("%s/rows=%d/%s", storagetest.Engine(), total, c.name), func(b *testing.B) {
			for b.Loop() {
				page, err := repo.Search(ctx, c.s)
				if err != nil || len(page.Entries) != c.want {
					b.Fatalf("%d entries, %v", len(page.Entries), err)
				}
			}
		})
	}
	b.Run(fmt.Sprintf("%s/rows=%d/usage", storagetest.Engine(), total), func(b *testing.B) {
		for b.Loop() {
			if u, err := db.InventoryUsage(ctx); err != nil || u.HistoryEntries != int64(total) {
				b.Fatalf("%+v %v", u, err)
			}
		}
	})
}

func BenchmarkInventoryEnvSnapshot(b *testing.B) {
	db := storagetest.OpenDB(b)
	ctx := context.Background()
	hosts := storagetest.SeedFleet(b, db, 1, 2).Hosts[0]
	for i, c := range []struct {
		name                     string
		procs, files, vars, size int
	}{
		{"1MiB", 256, 16, 32, 96},
		{"15MiB", 4096, 32, 32, 96}, // under the 16 MiB collector cap
	} {
		h := hosts[i]
		snap := storagetest.Snapshot(c.procs, c.files, c.vars, c.size)
		size := storagetest.SeedSnapshots(b, db, []*storage.Host{h}, snap)
		b.Logf("%s: %s snapshot is %d bytes", storagetest.Engine(), c.name, size)
		stored, err := db.EnvSnapshots().Get(ctx, h.ID)
		if err != nil {
			b.Fatal(err)
		}
		name := storagetest.Engine() + "/" + c.name
		b.Run(name+"/save", func(b *testing.B) {
			b.SetBytes(int64(size))
			n := 0
			for b.Loop() {
				n++
				s := &storage.EnvSnapshot{HostID: h.ID, ProjectID: h.ProjectID, CollectedAtUnix: 1, UpdatedAtUnix: 1, Payload: stored.Payload, ContentHash: fmt.Sprint(n)}
				if err := db.EnvSnapshots().Save(ctx, s); err != nil || s.Unchanged {
					b.Fatalf("save: unchanged=%v %v", s.Unchanged, err)
				}
			}
		})
		b.Run(name+"/save-unchanged", func(b *testing.B) {
			cur, _ := db.EnvSnapshots().Get(ctx, h.ID)
			for b.Loop() {
				s := &storage.EnvSnapshot{HostID: h.ID, ProjectID: h.ProjectID, CollectedAtUnix: 2, UpdatedAtUnix: 2, Payload: cur.Payload, ContentHash: cur.ContentHash}
				if err := db.EnvSnapshots().Save(ctx, s); err != nil || !s.Unchanged {
					b.Fatalf("touch: unchanged=%v %v", s.Unchanged, err)
				}
			}
		})
		b.Run(name+"/get", func(b *testing.B) {
			b.SetBytes(int64(size))
			for b.Loop() {
				if got, err := db.EnvSnapshots().Get(ctx, h.ID); err != nil || len(got.Payload) != size {
					b.Fatalf("get: %v", err)
				}
			}
		})
	}
}

// TestCommandHistoryUpsertBatches writes a batch over several INSERT
// chunks with a key repeated: one row per key, holding the first
// entry's id and the last entry's values, as one upsert per entry did;
// invalid entries are skipped and every valid one counted.
func TestCommandHistoryUpsertBatches(t *testing.T) {
	db := storage.OpenTestDB(t, ":memory:")
	ctx := context.Background()
	h := storagetest.SeedFleet(t, db, 1, 1).Hosts[0][0]
	repo := db.CommandHistory()
	entries := storagetest.History(250, 20, true)
	first := *entries[3]
	first.ID, first.Username = "dup-first", "alice"
	last := *entries[3]
	last.ID, last.Username, last.LineNo = "dup-last", "bob", 999
	entries = append(entries, &first, &last, nil, &storage.CommandHistoryEntry{SourcePath: "/x"})
	entries[3].ID = "orig"
	n, err := repo.UpsertEntries(ctx, h.ID, h.ProjectID, entries, 100)
	if err != nil || n != 252 {
		t.Fatalf("upsert: %d, %v; want 252 written", n, err)
	}
	page, err := repo.List(ctx, h.ID, storage.CommandHistoryFilter{Limit: 1000})
	if err != nil || page.Total != 250 {
		t.Fatalf("total %d, %v; want 250 rows", page.Total, err)
	}
	for _, e := range page.Entries {
		if e.EntryIndex == 3 && (e.ID != "orig" || e.Username != "bob" || e.LineNo != 999) {
			t.Fatalf("repeated key: %+v; want id orig with the last values", e)
		}
	}
	// Seen again later: only last_seen moves.
	if _, err := repo.UpsertEntries(ctx, h.ID, h.ProjectID, entries[:250], 200); err != nil {
		t.Fatal(err)
	}
	page, _ = repo.List(ctx, h.ID, storage.CommandHistoryFilter{Limit: 1000})
	for _, e := range page.Entries {
		if e.FirstSeenAtUnix != 100 || e.LastSeenAtUnix != 200 || page.Total != 250 {
			t.Fatalf("after re-seeing: %+v (total %d)", e, page.Total)
		}
	}
}

// The total is right on a full page, on the last one, past the end and
// when nothing matches.
func TestCommandHistoryPageTotal(t *testing.T) {
	db := storage.OpenTestDB(t, ":memory:")
	h := storagetest.SeedFleet(t, db, 1, 1).Hosts[0][0]
	repo := db.CommandHistory()
	if _, err := repo.UpsertEntries(t.Context(), h.ID, h.ProjectID, storagetest.History(25, 20, true), 100); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ offset, limit, rows, total int }{{0, 10, 10, 25}, {20, 10, 5, 25}, {15, 10, 10, 25}, {25, 10, 0, 25}, {90, 10, 0, 25}, {0, 30, 25, 25}} {
		page, err := repo.List(t.Context(), h.ID, storage.CommandHistoryFilter{Limit: tc.limit, Offset: tc.offset})
		if err != nil || len(page.Entries) != tc.rows || page.Total != tc.total {
			t.Errorf("offset %d, limit %d: %d rows of %d, %v; want %d of %d", tc.offset, tc.limit, len(page.Entries), page.Total, err, tc.rows, tc.total)
		}
	}
	if page, err := repo.List(t.Context(), h.ID, storage.CommandHistoryFilter{Query: "no-such-command"}); err != nil || page.Total != 0 {
		t.Errorf("no match: %+v, %v", page, err)
	}
}
