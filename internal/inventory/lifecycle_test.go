package inventory

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
)

func TestContentHashIgnoresCollectionTime(t *testing.T) {
	a := &Snapshot{CollectedAtUnix: 1, Processes: []EnvProcess{{PID: 1}}}
	b := &Snapshot{CollectedAtUnix: 2, Processes: []EnvProcess{{PID: 1}}}
	c := &Snapshot{CollectedAtUnix: 1, Processes: []EnvProcess{{PID: 2}}}
	if ContentHash(a) == "" || ContentHash(a) != ContentHash(b) {
		t.Fatal("same content, different time: hashes differ")
	}
	if ContentHash(a) == ContentHash(c) {
		t.Fatal("different content: same hash")
	}
	if a.CollectedAtUnix != 1 {
		t.Fatal("ContentHash mutated its input")
	}
}

func TestPayloadAt(t *testing.T) {
	for _, tc := range []struct {
		in   string
		at   int64
		want string
	}{
		{`{"collected_at_unix":10,"x":1}`, 20, `{"collected_at_unix":20,"x":1}`},
		{`{"collected_at_unix":10}`, 10, `{"collected_at_unix":10}`},
		{`{"x":1}`, 0, `{"x":1}`},
		{`null`, 5, `null`},
		{`[1]`, 5, `[1]`},
		{`not json`, 5, `null`},
	} {
		if got := string(PayloadAt([]byte(tc.in), tc.at)); got != tc.want {
			t.Errorf("PayloadAt(%s, %d) = %s; want %s", tc.in, tc.at, got, tc.want)
		}
	}
}

type fakeGCSettings struct{ days, max, authDays, authMax int }

func (f fakeGCSettings) InventoryHistoryRetentionDays() int     { return f.days }
func (f fakeGCSettings) InventoryHistoryMaxEntriesPerHost() int { return f.max }
func (f fakeGCSettings) InventoryAuthEventsRetentionDays() int  { return f.authDays }
func (f fakeGCSettings) InventoryAuthEventsMaxPerHost() int     { return f.authMax }

func TestGCSweep(t *testing.T) {
	db, host := newInventoryTestDB(t)
	ctx := context.Background()
	now := time.Unix(1_800_000_000, 0)
	old := now.Add(-40 * 24 * time.Hour).Unix()
	recent := now.Add(-time.Hour).Unix()
	add := func(n, offset int, seen int64) {
		entries := make([]*storage.CommandHistoryEntry, 0, n)
		for i := range n {
			entries = append(entries, &storage.CommandHistoryEntry{
				Username: "root", Shell: "bash", SourcePath: "/root/.bash_history",
				EntryIndex: int64(offset + i), Command: fmt.Sprintf("echo %d", offset+i),
			})
		}
		if _, err := db.CommandHistory().UpsertEntries(ctx, host.ID, "p1", entries, seen); err != nil {
			t.Fatal(err)
		}
	}
	add(6, 0, old)
	add(9, 100, recent)

	gc := NewGC(db, fakeGCSettings{days: 30, max: 5}, nil)
	gc.now = func() time.Time { return now }
	res := gc.Sweep(ctx)
	if res.Expired != 6 || res.Trimmed != 4 {
		t.Fatalf("sweep = %+v; want 6 expired, 4 trimmed", res)
	}
	// Disabled limits delete nothing.
	gc.settings = fakeGCSettings{}
	if res := gc.Sweep(ctx); res.Expired != 0 || res.Trimmed != 0 {
		t.Fatalf("disabled sweep = %+v", res)
	}
	page, err := db.CommandHistory().List(ctx, host.ID, storage.CommandHistoryFilter{Limit: 10})
	if err != nil || page.Total != 5 {
		t.Fatalf("left %v err=%v", page, err)
	}
}
