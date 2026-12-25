package storage_test

import (
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
)

// Rows written together are what they are one by one: reads share a row,
// channels are told, and the order stays. One that is refused leaves none.
func TestActivities_RecordAll(t *testing.T) {
	t.Setenv("PLATYPUS_CA_KEK", "abababababababababababababababababababababababababababababababab") // what a channel has is sealed
	db := newTestDB(t)
	fleet := storagetest.SeedFleet(t, db, 1, 1)
	ctx, project, at := t.Context(), fleet.Projects[0].ID, time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	if err := db.Alerts().CreateChannel(ctx, &storage.AlertChannel{
		ID: "c", ProjectID: project, Name: "c", Kind: "json", Enabled: true, Events: []string{storage.EventTerminalOpened},
	}, nil, 10, fleet.Admin.ID, at); err != nil {
		t.Fatal(err)
	}
	rows := func(last string) []*storage.Activity {
		read, again := readEvent(at), readEvent(at.Add(time.Second))
		read.ProjectID, again.ProjectID = &project, &project
		return []*storage.Activity{
			read, again,
			{At: at.Add(2 * time.Second), ProjectID: &project, Category: storage.CategorySession, Action: "shell.open"},
			{At: at.Add(3 * time.Second), Category: storage.CategoryAgent, Action: last},
		}
	}
	if err := db.Activities().RecordAll(ctx, rows("")); !storage.IsRefused(err) {
		t.Errorf("a row without an action: %v", err)
	}
	if got := listAll(t, db); len(got) != 0 {
		t.Errorf("%d rows of a refused write", len(got))
	}
	if err := db.Activities().RecordAll(ctx, rows("last")); err != nil {
		t.Fatal(err)
	}
	got := listAll(t, db)
	if len(got) != 3 || got[0].Action != "last" || got[1].Action != "shell.open" || got[2].Action != "file.list" || got[2].Count != 2 {
		t.Errorf("rows: %+v", got)
	}
	plain := func(action string) *storage.Activity {
		return &storage.Activity{At: at.Add(time.Minute), Category: storage.CategoryAgent, Action: action, ActorUser: action, Outcome: storage.OutcomeError}
	}
	if err := db.Activities().RecordAll(ctx, []*storage.Activity{plain("p1"), plain("p2"), plain("p3")}); err != nil {
		t.Fatal(err)
	}
	if got := listAll(t, db); len(got) != 6 || got[0].Action != "p3" || got[1].Action != "p2" || got[2].Action != "p1" || got[2].ActorUser != "p1" || got[2].Count != 1 {
		t.Errorf("rows without more: %+v", got)
	}
	var told int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM event_notices WHERE event = ?`, storage.EventTerminalOpened).Scan(&told); err != nil || told != 1 {
		t.Errorf("channels are told %d times, %v", told, err)
	}
}
