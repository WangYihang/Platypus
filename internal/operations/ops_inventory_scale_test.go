package operations

import (
	"context"
	"encoding/json"
	"fmt"
	"runtime"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
)

// Fleet-sized tests and benchmarks of the bounded inventory views
// (#472, #480): every MCP page stays within its cap, paging reaches the
// end exactly once, long values and commands are cut. The benchmarks
// run on the backend PLATYPUS_TEST_DB names (SQLite by default):
//
//	scripts/task bench:inventory

type scaleFixture struct {
	svc   *Service
	fleet *storagetest.Fleet
	mcp   *Caller
}

func newScaleFixture(tb testing.TB, hosts int) *scaleFixture {
	tb.Helper()
	db := storagetest.OpenDB(tb)
	fl := storagetest.SeedFleet(tb, db, 1, hosts)
	return &scaleFixture{
		svc: New(Deps{DB: db}), fleet: fl,
		mcp: &Caller{Principal: authz.Principal{UserID: fl.Admin.ID, Username: fl.Admin.Username, Role: fl.Admin.Role}, Origin: OriginMCP},
	}
}

func (f *scaleFixture) project() string        { return f.fleet.Projects[0].ID }
func (f *scaleFixture) hosts() []*storage.Host { return f.fleet.Hosts[0] }

// walkEnvSearch pages a search to the end and returns the matches and
// the number of pages.
func walkEnvSearch(tb testing.TB, f *scaleFixture, req EnvSearchRequest) (int, int) {
	tb.Helper()
	n, pages := 0, 0
	for {
		res, err := f.svc.SearchEnvironment.Do(context.Background(), f.mcp, &req)
		if err != nil {
			tb.Fatal(err)
		}
		pages++
		n += len(res.Matches)
		if len(res.Matches) > searchPages.max || res.Truncated != (res.NextCursor != "") {
			tb.Fatalf("page %d: %d matches, truncated %v, cursor %q", pages, len(res.Matches), res.Truncated, res.NextCursor)
		}
		if req.Cursor = res.NextCursor; req.Cursor == "" {
			return n, pages
		}
	}
}

// walkHistorySearch pages a fleet history search to the end.
func walkHistorySearch(tb testing.TB, f *scaleFixture, req HistorySearchRequest) (int, int) {
	tb.Helper()
	seen := map[string]bool{}
	pages := 0
	for {
		res, err := f.svc.SearchCommandHistory.Do(context.Background(), f.mcp, &req)
		if err != nil {
			tb.Fatal(err)
		}
		pages++
		if len(res.Entries) > searchPages.max {
			tb.Fatalf("page of %d", len(res.Entries))
		}
		for _, e := range res.Entries {
			if seen[e.ID] {
				tb.Fatalf("entry %s returned twice", e.ID)
			}
			seen[e.ID] = true
			if len(e.Command) > MaxHistoryCommandBytes {
				tb.Fatalf("command of %d bytes", len(e.Command))
			}
		}
		if req.Cursor = res.NextCursor; req.Cursor == "" {
			return len(seen), pages
		}
	}
}

// walkEnvVariables pages one host's variables to the end.
func walkEnvVariables(tb testing.TB, f *scaleFixture, host string, limit int) (int, int) {
	tb.Helper()
	req := HostEnvVariablesRequest{HostTarget: HostTarget{Host: host}, Limit: limit}
	n, pages := 0, 0
	for {
		res, err := f.svc.ListHostEnvVariables.Do(context.Background(), f.mcp, &req)
		if err != nil {
			tb.Fatal(err)
		}
		pages++
		n += len(res.Variables)
		if len(res.Variables) > envVarPages.max {
			tb.Fatalf("page of %d", len(res.Variables))
		}
		if req.Cursor = res.NextCursor; req.Cursor == "" {
			if n != res.Total {
				tb.Fatalf("paged %d variables of %d", n, res.Total)
			}
			return n, pages
		}
	}
}

// TestInventoryViewsPageAcrossFleet pages every bounded view to the end
// over several hosts and checks the caps.
func TestInventoryViewsPageAcrossFleet(t *testing.T) {
	const hosts, procs, vars = 12, 3, 40
	f := newScaleFixture(t, hosts)
	ctx := context.Background()
	// Values of 300 bytes are cut at 256; 250 processes are listed 200
	// at most.
	big := f.hosts()[hosts-1]
	storagetest.SeedSnapshots(t, f.svc.db, f.hosts()[:hosts-1], storagetest.Snapshot(procs, 1, vars, 300))
	storagetest.SeedSnapshots(t, f.svc.db, []*storage.Host{big}, storagetest.Snapshot(250, 0, 2, 10))
	storagetest.SeedHistory(t, f.svc.db, f.hosts(), 150, MaxHistoryCommandBytes+100, 500)

	perHost := (procs + 1) * vars
	matches, pages := walkEnvSearch(t, f, EnvSearchRequest{Project: f.project(), Limit: 1 << 20})
	if want := (hosts-1)*perHost + 250*2; matches != want || pages != (want+199)/200 {
		t.Fatalf("env search: %d matches in %d pages, want %d", matches, pages, want)
	}
	res, err := f.svc.SearchEnvironment.Do(ctx, f.mcp, &EnvSearchRequest{Project: f.project(), Name: "secret_token"})
	if err != nil || len(res.Matches) != searchPages.def || !res.Matches[0].ValueTruncated || len(res.Matches[0].Value) != MaxInventoryValueBytes {
		t.Fatalf("name search: %d matches, %+v, %v", len(res.Matches), res.Matches[0], err)
	}
	if n, _ := walkEnvVariables(t, f, f.hosts()[0].ID, 1<<20); n != perHost {
		t.Fatalf("variables: %d, want %d", n, perHost)
	}
	if n, pages := walkHistorySearch(t, f, HistorySearchRequest{Project: f.project(), Limit: 1 << 20}); n != hosts*150 || pages != (hosts*150+199)/200 {
		t.Fatalf("history search: %d entries in %d pages", n, pages)
	}
	sum, err := f.svc.GetHostEnvironmentSummary.Do(ctx, f.mcp, &HostEnvironmentSummaryRequest{HostTarget: HostTarget{Host: big.ID}, Limit: 1 << 20})
	if err != nil || len(sum.Processes) != summaryRowPages.max || !sum.ProcessesTruncated || sum.ProcessCount != 250 {
		t.Fatalf("summary: %d processes, truncated %v, %v", len(sum.Processes), sum.ProcessesTruncated, err)
	}
}

// maxMCPPageBytes bounds the JSON of one MCP inventory page at its
// largest: what the caps above allow, with room for metadata.
const maxMCPPageBytes = 512 << 10

// TestInventoryViewsPageSize: a full MCP page of long values or long
// commands stays under maxMCPPageBytes, however large the stored data.
func TestInventoryViewsPageSize(t *testing.T) {
	f := newScaleFixture(t, 1)
	ctx := context.Background()
	h := f.hosts()[0]
	storagetest.SeedSnapshots(t, f.svc.db, f.hosts(), storagetest.Snapshot(250, 0, 4, 4096))
	storagetest.SeedHistory(t, f.svc.db, f.hosts(), 250, 4096, 500)
	sizeOf := func(name string, v any, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(v)
		t.Logf("%s: %d bytes", name, len(raw))
		if len(raw) > maxMCPPageBytes {
			t.Errorf("%s: %d bytes, want at most %d", name, len(raw), maxMCPPageBytes)
		}
	}
	vars, err := f.svc.ListHostEnvVariables.Do(ctx, f.mcp, &HostEnvVariablesRequest{HostTarget: HostTarget{Host: h.ID}, Limit: 1 << 20})
	if err == nil && (len(vars.Variables) != envVarPages.max || !vars.Variables[0].ValueTruncated) {
		t.Fatalf("variables: %d, truncated %v", len(vars.Variables), vars.Variables[0].ValueTruncated)
	}
	sizeOf("list_host_env_variables", vars, err)
	env, err := f.svc.SearchEnvironment.Do(ctx, f.mcp, &EnvSearchRequest{Project: f.project(), Limit: 1 << 20})
	sizeOf("search_environment", env, err)
	hist, err := f.svc.ListCommandHistory.Do(ctx, f.mcp, &CommandHistoryRequest{HostTarget: HostTarget{Host: h.ID}, Limit: 1 << 20})
	if err == nil && (len(hist.Entries) != historyPages.max || !hist.Entries[0].Truncated) {
		t.Fatalf("history: %d, truncated %v", len(hist.Entries), hist.Entries[0].Truncated)
	}
	sizeOf("list_command_history", hist, err)
	hs, err := f.svc.SearchCommandHistory.Do(ctx, f.mcp, &HistorySearchRequest{Project: f.project(), Limit: 1 << 20})
	sizeOf("search_command_history", hs, err)
	sum, err := f.svc.GetHostEnvironmentSummary.Do(ctx, f.mcp, &HostEnvironmentSummaryRequest{HostTarget: HostTarget{Host: h.ID}, Limit: 1 << 20})
	sizeOf("get_host_environment_summary", sum, err)
}

// --- benchmarks ---

// benchSnapshotFixture is one host with a snapshot of about 15 MiB,
// under the collector's 16 MiB cap.
func benchSnapshotFixture(b *testing.B) (*scaleFixture, string) {
	f := newScaleFixture(b, 1)
	size := storagetest.SeedSnapshots(b, f.svc.db, f.hosts(), storagetest.Snapshot(4096, 32, 32, 96))
	b.Logf("%s: snapshot of %d bytes", storagetest.Engine(), size)
	return f, f.hosts()[0].ID
}

func BenchmarkInventoryViewsLargeSnapshot(b *testing.B) {
	f, host := benchSnapshotFixture(b)
	ctx := context.Background()
	name := storagetest.Engine() + "/15MiB"
	b.Run(name+"/summary", func(b *testing.B) {
		for b.Loop() {
			res, err := f.svc.GetHostEnvironmentSummary.Do(ctx, f.mcp, &HostEnvironmentSummaryRequest{HostTarget: HostTarget{Host: host}})
			if err != nil || len(res.Processes) != DefaultSummaryRows {
				b.Fatalf("%v", err)
			}
		}
	})
	for _, c := range []struct{ name, cursor string }{{"first", ""}, {"last", "131000"}} {
		b.Run(name+"/variables-"+c.name, func(b *testing.B) {
			for b.Loop() {
				res, err := f.svc.ListHostEnvVariables.Do(ctx, f.mcp, &HostEnvVariablesRequest{HostTarget: HostTarget{Host: host}, Cursor: c.cursor, Limit: 500})
				if err != nil || len(res.Variables) == 0 {
					b.Fatalf("%v", err)
				}
			}
		})
	}
	b.Run(name+"/get-full", func(b *testing.B) {
		rest := *f.mcp
		rest.Origin = OriginREST
		for b.Loop() {
			if _, err := f.svc.GetHostEnvironment.Do(ctx, &rest, &HostEnvironmentRequest{HostTarget: HostTarget{Host: host}}); err != nil {
				b.Fatal(err)
			}
		}
	})
}

// BenchmarkInventoryEnvVariablesWalk pages a 4 MiB snapshot (1000
// processes of 32 variables) to the end at the MCP maximum page.
func BenchmarkInventoryEnvVariablesWalk(b *testing.B) {
	f := newScaleFixture(b, 1)
	storagetest.SeedSnapshots(b, f.svc.db, f.hosts(), storagetest.Snapshot(1000, 0, 32, 96))
	b.Run(storagetest.Engine()+"/vars=32000/walk-500", func(b *testing.B) {
		for b.Loop() {
			if n, pages := walkEnvVariables(b, f, f.hosts()[0].ID, 500); n != 32000 || pages != 64 {
				b.Fatalf("%d variables in %d pages", n, pages)
			}
		}
	})
}

// BenchmarkInventoryFleetSearch searches 1000 hosts, each with a 30 KiB
// snapshot and 100 history entries.
func BenchmarkInventoryFleetSearch(b *testing.B) {
	const hosts = 1000
	f := newScaleFixture(b, hosts)
	start := time.Now()
	size := storagetest.SeedSnapshots(b, f.svc.db, f.hosts(), storagetest.Snapshot(10, 2, 20, 96))
	storagetest.SeedHistory(b, f.svc.db, f.hosts(), 100, 60, 500)
	b.Logf("%s: seeded %d hosts (%d-byte snapshots, 100 history rows each) in %s", storagetest.Engine(), hosts, size, time.Since(start))
	ctx := context.Background()
	name := fmt.Sprintf("%s/hosts=%d", storagetest.Engine(), hosts)
	// SECRET_TOKEN: one match per process, 10 per host.
	b.Run(name+"/env-first", func(b *testing.B) {
		for b.Loop() {
			if res, err := f.svc.SearchEnvironment.Do(ctx, f.mcp, &EnvSearchRequest{Project: f.project(), Name: "SECRET_TOKEN", Source: "process"}); err != nil || len(res.Matches) != 100 {
				b.Fatalf("%v", err)
			}
		}
	})
	b.Run(name+"/env-none", func(b *testing.B) {
		for b.Loop() {
			if res, err := f.svc.SearchEnvironment.Do(ctx, f.mcp, &EnvSearchRequest{Project: f.project(), Name: "NO_SUCH_VARIABLE"}); err != nil || len(res.Matches) != 0 || res.HostsScanned != hosts {
				b.Fatalf("%v", err)
			}
		}
	})
	b.Run(name+"/env-walk-200", func(b *testing.B) {
		for b.Loop() {
			if n, pages := walkEnvSearch(b, f, EnvSearchRequest{Project: f.project(), Name: "SECRET_TOKEN", Source: "process", Limit: 200}); n != hosts*10 || pages != 50 {
				b.Fatalf("%d matches in %d pages", n, pages)
			}
		}
	})
	b.Run(name+"/history-first", func(b *testing.B) {
		for b.Loop() {
			if res, err := f.svc.SearchCommandHistory.Do(ctx, f.mcp, &HistorySearchRequest{Project: f.project(), Query: "needle"}); err != nil || len(res.Entries) != 100 {
				b.Fatalf("%v", err)
			}
		}
	})
	b.Run(name+"/history-walk-200", func(b *testing.B) {
		for b.Loop() {
			if n, pages := walkHistorySearch(b, f, HistorySearchRequest{Project: f.project(), Limit: 200}); n != hosts*100 || pages != 500 {
				b.Fatalf("%d entries in %d pages", n, pages)
			}
		}
	})
}

// BenchmarkInventoryHistoryWalk pages one host's 50 000 entries at the
// MCP maximum (200).
func BenchmarkInventoryHistoryWalk(b *testing.B) {
	f := newScaleFixture(b, 1)
	storagetest.SeedHistory(b, f.svc.db, f.hosts(), 50_000, 60, 500)
	host := f.hosts()[0].ID
	b.Run(storagetest.Engine()+"/rows=50000/walk-200", func(b *testing.B) {
		for b.Loop() {
			req := CommandHistoryRequest{HostTarget: HostTarget{Host: host}, Limit: 200}
			n := 0
			for {
				res, err := f.svc.ListCommandHistory.Do(context.Background(), f.mcp, &req)
				if err != nil {
					b.Fatal(err)
				}
				n += len(res.Entries)
				if req.Cursor = res.NextCursor; req.Cursor == "" {
					break
				}
			}
			if n != 50_000 {
				b.Fatalf("walked %d", n)
			}
		}
	})
}

// BenchmarkInventoryCompare compares 10 hosts with a snapshot of about
// 15 MiB each: all the same, and with no value in common. peak-MiB is how
// much the heap grows during a call.
func BenchmarkInventoryCompare(b *testing.B) {
	f := newScaleFixture(b, MaxCompareHosts)
	storagetest.SeedSnapshots(b, f.svc.db, f.hosts(), storagetest.Snapshot(4096, 32, 32, 96))
	benchCompare(b, f, "same")
	for i, h := range f.hosts() {
		snap := storagetest.Snapshot(4096, 32, 32, 96)
		for _, p := range snap.Processes {
			for name, v := range p.Environment {
				p.Environment[name] = fmt.Sprintf("%02d%s", i, v[2:])
			}
		}
		storagetest.SeedSnapshots(b, f.svc.db, []*storage.Host{h}, snap)
	}
	benchCompare(b, f, "different")
}

func benchCompare(b *testing.B, f *scaleFixture, name string) {
	b.Helper()
	req := CompareHostsRequest{Project: f.project()}
	for _, h := range f.hosts() {
		req.HostIDs = append(req.HostIDs, h.ID)
	}
	rest := *f.mcp
	rest.Origin = OriginREST
	for _, section := range []string{"environment", "processes"} {
		b.Run(storagetest.Engine()+"/hosts=10/15MiB/"+name+"/"+section, func(b *testing.B) {
			req.Section = section
			peak := heapPeak(b)
			for b.Loop() {
				if res, err := f.svc.CompareHosts.Do(context.Background(), &rest, &req); err != nil || len(res.Rows) == 0 {
					b.Fatalf("%v", err)
				}
			}
			b.ReportMetric(peak(), "peak-MiB")
		})
	}
}

// heapPeak watches the heap until the returned function is called, which
// says by how many MiB it grew at most.
func heapPeak(b *testing.B) func() float64 {
	b.Helper()
	heap := func() uint64 {
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		return m.HeapAlloc
	}
	runtime.GC()
	before, most := heap(), uint64(0)
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			case <-time.After(5 * time.Millisecond):
				most = max(most, heap())
			}
		}
	}()
	return func() float64 {
		close(stop)
		<-done
		return float64(max(most, before)-before) / (1 << 20)
	}
}
