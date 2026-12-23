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

type fakeGCSettings struct{ days, max, authDays, authMax, changeDays, changeMax, fileDays, neighbourDays, backupDays int }

func (f fakeGCSettings) InventoryHistoryRetentionDays() int       { return f.days }
func (f fakeGCSettings) InventoryHistoryMaxEntriesPerHost() int   { return f.max }
func (f fakeGCSettings) InventoryAuthEventsRetentionDays() int    { return f.authDays }
func (f fakeGCSettings) InventoryAuthEventsMaxPerHost() int       { return f.authMax }
func (f fakeGCSettings) InventoryNeighboursRetentionDays() int    { return f.neighbourDays }
func (f fakeGCSettings) InventoryBackupHistoryRetentionDays() int { return f.backupDays }
func (f fakeGCSettings) InventoryChangesRetentionDays() int       { return f.changeDays }
func (f fakeGCSettings) InventoryChangesMaxPerHost() int          { return f.changeMax }
func (f fakeGCSettings) InventoryFileVersionsRetentionDays() int  { return f.fileDays }

// seedInventoryChanges records n changes that were seen at.
func seedInventoryChanges(t *testing.T, db *storage.DB, host *storage.Host, at int64, n int) {
	t.Helper()
	ctx := context.Background()
	if err := db.InventoryStatuses().Record(ctx, host.ID, host.ProjectID, storage.InventoryKindAutostart, storage.InventoryTriggerSchedule, at, "", nil); err != nil {
		t.Fatal(err)
	}
	pending, err := db.Alerts().PendingSources(ctx, nil, 10)
	if err != nil || len(pending) != 1 {
		t.Fatalf("%v, %v", pending, err)
	}
	rows := make([]storage.InventoryChange, n)
	for i := range rows {
		rows[i] = storage.InventoryChange{Item: "entry", Change: storage.ChangeAdded, ItemKey: fmt.Sprint(i), Title: "x", Severity: storage.SeverityInfo}
	}
	if err := db.Alerts().CommitSource(ctx, pending[0], nil, storage.AlertChanges{Items: &storage.SourceItems{At: at}, Changed: rows}, time.Now()); err != nil {
		t.Fatal(err)
	}
}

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
	seedInventoryChanges(t, db, host, old, 3)
	seedInventoryChanges(t, db, host, recent, 7)
	gc.settings = fakeGCSettings{changeDays: 30, changeMax: 5}
	if res := gc.Sweep(ctx); res.Expired != 3 || res.Trimmed != 2 {
		t.Fatalf("changes: %+v; want 3 expired, 2 trimmed", res)
	}
	for i, seen := range []int64{old, recent} {
		mac := fmt.Sprintf("00:00:5e:00:53:0%d", i)
		if _, err := db.NetworkMachines().Record(ctx, host.ProjectID, host.ID, []storage.SeenMachine{{
			MAC: mac, SeenUnix: seen, Addresses: []storage.MachineAddress{{Address: "192.0.2.1", LastSeenUnix: seen}},
		}}); err != nil {
			t.Fatal(err)
		}
	}
	gc.settings = fakeGCSettings{neighbourDays: 30}
	if res := gc.Sweep(ctx); res.Expired != 2 {
		t.Fatalf("network machines: %+v; want one with its address expired", res)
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
