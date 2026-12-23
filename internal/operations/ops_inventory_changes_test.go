package operations

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/storage"
)

// seedChanges records changes of the host, as the alerts engine does.
func seedChanges(t *testing.T, f *fixture, h *storage.Host, rows ...storage.InventoryChange) {
	t.Helper()
	ctx := context.Background()
	if err := f.db.InventoryStatuses().Record(ctx, h.ID, h.ProjectID, storage.InventoryKindAutostart, storage.InventoryTriggerSchedule, 100, "", nil); err != nil {
		t.Fatal(err)
	}
	pending, err := f.db.Alerts().PendingSources(ctx, nil, 10)
	if err != nil || len(pending) != 1 {
		t.Fatalf("%v, %v", pending, err)
	}
	if err := f.db.Alerts().CommitSource(ctx, pending[0], nil, storage.AlertChanges{
		Items: &storage.SourceItems{Tag: "t", At: 100, State: []byte("{}")}, Changed: rows,
	}, time.Now()); err != nil {
		t.Fatal(err)
	}
}

func TestInventoryChanges(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	const secret = "hunter2"
	row := func(change, title, severity string) storage.InventoryChange {
		return storage.InventoryChange{
			Item: "entry", Change: change, ItemKey: title, Title: title, User: "ada", Place: "/etc/cron.d/x", Severity: severity, AfterAt: 40,
			Details: []storage.ChangeDetail{
				{Field: "command", Before: "backup --password=" + secret, After: "sync", Private: true}, {Field: "schedule", After: "@daily"},
			},
		}
	}
	seedChanges(t, f, f.dbA, row("changed", "Cron job", "high"), row("added", "Unit", "info"))
	seedChanges(t, f, f.dbB, row("added", "Of another project", "info"))

	// REST-like callers see what the role allows; commands are private.
	for role, want := range map[string]struct {
		level          inventory.Redaction
		secret, backup bool
	}{"operator": {inventory.RedactNone, true, true}, "viewer": {inventory.RedactAll, false, false}} {
		c := *f.callers[role]
		page, err := f.svc.ListHostChanges.Do(ctx, &c, &HostChangesRequest{HostTarget: HostTarget{Host: f.dbA.ID}})
		if err != nil || len(page.Changes) != 2 || page.SinceUnix["autostart"] != 100 {
			t.Fatalf("%s: %+v, %v", role, page, err)
		}
		raw, _ := json.Marshal(page)
		if page.Redaction != want.level || strings.Contains(string(raw), secret) != want.secret || strings.Contains(string(raw), "backup") != want.backup || !strings.Contains(string(raw), "@daily") {
			t.Errorf("%s: %s", role, raw)
		}
	}
	// A masked policy hides the secret, not the command.
	if err := f.db.InventoryPolicies().Put(ctx, &storage.InventoryPolicy{ProjectID: "A", Mode: storage.InventoryModeMasked, UpdatedAtUnix: 1}); err != nil {
		t.Fatal(err)
	}
	all, err := f.svc.ListInventoryChanges.Do(ctx, f.callers["operator"], &ProjectChangesRequest{Project: "A"})
	if err != nil {
		t.Fatal(err)
	}
	if raw, _ := json.Marshal(all); len(all.Changes) != 2 || strings.Contains(string(raw), secret) || !strings.Contains(string(raw), "backup") || all.Changes[0].Hostname != "db-a" {
		t.Errorf("masked policy: %s", raw)
	}

	for name, tc := range map[string]struct {
		filter InventoryChangeFilter
		want   int
	}{
		"change":    {InventoryChangeFilter{Changes: []string{"added"}}, 1},
		"severity":  {InventoryChangeFilter{Severities: []string{"high", "critical"}}, 1},
		"kind":      {InventoryChangeFilter{Kinds: []string{"containers"}}, 0},
		"user":      {InventoryChangeFilter{User: "ada"}, 2},
		"query":     {InventoryChangeFilter{Query: "CRON JOB"}, 1},
		"no peek":   {InventoryChangeFilter{Query: secret}, 0},
		"since":     {InventoryChangeFilter{SinceUnix: 101}, 0},
		"until":     {InventoryChangeFilter{SinceUnix: 100, UntilUnix: 101}, 2},
		"bad kind":  {InventoryChangeFilter{Kinds: []string{"nope"}}, -1},
		"bad since": {InventoryChangeFilter{SinceUnix: -1}, -1},
	} {
		page, err := f.svc.ListInventoryChanges.Do(ctx, f.callers["viewer"], &ProjectChangesRequest{Project: "A", InventoryChangeFilter: tc.filter})
		if (err != nil) != (tc.want < 0) || err == nil && len(page.Changes) != tc.want {
			t.Errorf("%s: %+v, %v; want %d", name, page, err, tc.want)
		}
	}
	first, err := f.svc.ListInventoryChanges.Do(ctx, f.callers["viewer"], &ProjectChangesRequest{Project: "A", ListPage: ListPage{Limit: "1"}})
	if err != nil || len(first.Changes) != 1 || first.NextCursor == "" {
		t.Fatalf("%+v, %v", first, err)
	}
	second, err := f.svc.ListInventoryChanges.Do(ctx, f.callers["viewer"], &ProjectChangesRequest{Project: "A", ListPage: ListPage{Limit: "1", Cursor: first.NextCursor}})
	if err != nil || len(second.Changes) != 1 || second.NextCursor != "" || second.Changes[0].ID == first.Changes[0].ID {
		t.Fatalf("%+v, %v", second, err)
	}
}
