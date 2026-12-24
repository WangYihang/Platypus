package operations

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/hostaudit"
	"github.com/WangYihang/Platypus/internal/hostfacts/autostart"
	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/storage"
)

const autostartSecret = "hunter2-autostart"

// seedAutostart stores n cron entries, each with a command that holds a
// secret, the first one flagged.
func seedAutostart(t *testing.T, f *fixture, h *storage.Host, n int) {
	t.Helper()
	audit := &autostart.Audit{EntriesTotal: n, Kinds: map[string]int{"cron": n}, Users: []string{"root"}, Counts: map[string]int64{}}
	audit.Missing("why")
	for i := range 150 {
		audit.Warnings = append(audit.Warnings, hostaudit.Warning{Code: "x", Message: fmt.Sprint(i)})
	}
	var entries []*storage.AutostartEntry
	for i := range n {
		e := &storage.AutostartEntry{Kind: "cron", Scope: "system", User: "root", Name: fmt.Sprintf("job%03d", i), Path: "/etc/crontab", Line: int64(i + 1), Trigger: "schedule", Enabled: true}
		for range 12 {
			e.Commands = append(e.Commands, storage.AutostartCommand{Command: "backup --token=" + autostartSecret})
		}
		if i == 0 {
			e.Flags = []storage.AutostartFlag{{Flag: "reverse_shell"}}
		}
		autostart.Judge(e)
		entries = append(entries, e)
	}
	payload, err := json.Marshal(audit)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.db.Autostart().Save(context.Background(), &storage.HostSnapshot{
		HostID: h.ID, ProjectID: h.ProjectID, CollectedAtUnix: 5, UpdatedAtUnix: 5, ContentHash: "h", Payload: payload,
	}, entries, autostart.Evaluate(entries)); err != nil {
		t.Fatal(err)
	}
}

func TestAutostartMasksCommands(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	seedAutostart(t, f, f.dbA, 2)
	list := func(c *Caller, query string) (*HostAutostartEntries, string) {
		t.Helper()
		res, err := f.svc.ListHostAutostart.Do(ctx, c, &AutostartListRequest{HostTarget: HostTarget{Host: f.dbA.ID}, Query: query})
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(res)
		return res, string(raw)
	}
	res, raw := list(f.callers["operator"], "HUNTER2")
	if res.Total != 2 || !res.CommandsSearched || res.Redaction != inventory.RedactNone || strings.Count(raw, autostartSecret) != 20 {
		t.Errorf("operator: %s", raw)
	}
	for name, c := range map[string]*Caller{"viewer": f.callers["viewer"], "MCP without the flag": masking(f.callers["operator"])} {
		if res, raw := list(c, ""); res.Total != 2 || strings.Contains(raw, "backup") || res.Redaction != inventory.RedactAll || res.CommandsSearched {
			t.Errorf("%s: %s", name, raw)
		}
		// A search does not tell what a masked command holds.
		if res, _ := list(c, "hunter2"); res.Total != 0 {
			t.Errorf("%s: the search matched %d masked commands", name, res.Total)
		}
	}
	if err := f.db.InventoryPolicies().Put(ctx, &storage.InventoryPolicy{ProjectID: "A", Mode: storage.InventoryModeMasked, UpdatedAtUnix: 1}); err != nil {
		t.Fatal(err)
	}
	if res, raw := list(f.callers["operator"], ""); strings.Contains(raw, autostartSecret) || strings.Count(raw, "backup") != 20 || res.Redaction != inventory.RedactPolicy {
		t.Errorf("masked policy: %s", raw)
	}
	if res, _ := list(f.callers["operator"], "hunter2"); res.Total != 0 || res.CommandsSearched {
		t.Errorf("masked policy: the search matched %d", res.Total)
	}
}

func TestAutostartViews(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	target := HostTarget{Host: f.dbA.ID}
	rest, mcp := *f.callers["operator"], *f.callers["operator"]
	rest.Origin, mcp.Origin = OriginREST, OriginMCP

	head, err := f.svc.GetHostAutostart.Do(ctx, &rest, &HostAutostartRequest{HostTarget: target})
	if err != nil || head.Collected || head.Findings == nil || head.Warnings == nil || head.Kinds == nil {
		t.Fatalf("never collected: %+v, %v", head, err)
	}
	seedAutostart(t, f, f.dbA, 60)
	if head, err = f.svc.GetHostAutostart.Do(ctx, &rest, &HostAutostartRequest{HostTarget: target}); err != nil {
		t.Fatal(err)
	}
	if !head.Collected || head.CollectedAtUnix != 5 || head.EntriesTotal != 60 || len(head.Findings) != 1 || len(head.Warnings) != 150 ||
		!head.Incomplete || head.Cut != nil || strings.Contains(head.Findings[0].Evidence, autostartSecret) {
		t.Errorf("head = %+v", head)
	}
	if head, err = f.svc.GetHostAutostart.Do(ctx, &mcp, &HostAutostartRequest{HostTarget: target}); err != nil || len(head.Warnings) != MaxAutostartRows || head.Cut.Rows["warnings"] != 50 {
		t.Errorf("MCP head = %+v, %v", head.Cut, err)
	}

	page, err := f.svc.ListHostAutostart.Do(ctx, &rest, &AutostartListRequest{HostTarget: target})
	if err != nil || len(page.Entries) != 50 || page.Total != 60 || page.Cut != nil || len(page.Entries[0].Commands) != 12 {
		t.Fatalf("page = %+v, %v", page, err)
	}
	if page, err = f.svc.ListHostAutostart.Do(ctx, &rest, &AutostartListRequest{HostTarget: target, ListPage: ListPage{Cursor: page.NextCursor}}); err != nil || len(page.Entries) != 10 || page.NextCursor != "" {
		t.Errorf("page 2 = %+v, %v", page, err)
	}
	if page, err = f.svc.ListHostAutostart.Do(ctx, &mcp, &AutostartListRequest{HostTarget: target, Flagged: true}); err != nil || page.Total != 1 || page.Cut.Rows["entries.commands"] != 2 {
		t.Errorf("MCP page = %+v, %v", page, err)
	}
	for name, req := range map[string]AutostartListRequest{
		"kind": {Kinds: []string{"cron", "nope"}}, "scope": {Scope: "nope"}, "cursor": {ListPage: ListPage{Cursor: "nope"}},
	} {
		req.HostTarget = target
		if _, err := f.svc.ListHostAutostart.Do(ctx, &rest, &req); KindOf(err) != apierror.CodeInvalidArgument {
			t.Errorf("bad %s: %v", name, err)
		}
	}
}
