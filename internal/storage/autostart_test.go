package storage_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
)

func saveAutostart(t *testing.T, db *storage.DB, h *storage.Host, hash string, entries []*storage.AutostartEntry, findings ...*storage.AuditFinding) *storage.HostSnapshot {
	t.Helper()
	snap := &storage.HostSnapshot{HostID: h.ID, ProjectID: h.ProjectID, CollectedAtUnix: 5, UpdatedAtUnix: 5, Payload: []byte("{}"), ContentHash: hash}
	if err := db.Autostart().Save(context.Background(), snap, entries, findings); err != nil {
		t.Fatal(err)
	}
	return snap
}

func autostartFinding(rule, severity string) *storage.AuditFinding {
	return &storage.AuditFinding{Confidence: "high", SecurityFinding: storage.SecurityFinding{
		FindingID: "autostart." + rule, CheckID: "autostart." + rule, Category: "autostart", Severity: severity, Title: rule, Evidence: "/etc/crontab:1",
	}}
}

func TestAutostartEntries(t *testing.T) {
	db := storagetest.OpenDB(t)
	ctx := context.Background()
	h := storagetest.SeedFleet(t, db, 1, 1).Hosts[0][0]
	uid := uint32(0)
	entries := []*storage.AutostartEntry{
		{Kind: "cron", Scope: "system", User: "root", Name: "crontab", Path: "/etc/crontab", Line: 1, Trigger: "schedule", Schedule: "@daily", Enabled: true,
			Commands:         []storage.AutostartCommand{{Command: "backup --TOKEN=x\ty\nz"}, {Directive: "a", Command: ""}},
			AutostartDetails: storage.AutostartDetails{Mode: 0o600, UID: &uid, Flags: []storage.AutostartFlag{{Flag: "preload", Severity: "high", Lines: []int64{1}, Count: 1}, {Flag: "hidden_path", Severity: "medium"}}}},
		{Kind: "shell", Scope: "user", User: "ann", Name: ".bashrc", Path: "/home/ann/.bashrc", Trigger: "login"},
		{Kind: "sudo", Scope: "system", User: "%wh_eel", Name: "ALL", Path: "/etc/sudoers", Line: 3, Trigger: "sudo", Enabled: true},
	}
	saveAutostart(t, db, h, "1", entries)

	list := func(f storage.AutostartFilter) []string {
		t.Helper()
		f.HostID = h.ID
		var out []string
		cursor := ""
		for {
			page, next, total, err := db.Autostart().Entries(ctx, f, storage.PageOpts{Limit: 1, Cursor: cursor})
			if err != nil {
				t.Fatal(err)
			}
			for _, e := range page {
				out = append(out, e.Kind)
			}
			if next == "" {
				if total != len(out) {
					t.Errorf("%+v: total %d, %d rows", f, total, len(out))
				}
				return out
			}
			cursor = next
		}
	}
	for name, c := range map[string]struct {
		f    storage.AutostartFilter
		want []string
	}{
		"all":                   {storage.AutostartFilter{}, []string{"cron", "shell", "sudo"}},
		"kinds":                 {storage.AutostartFilter{Kinds: []string{"cron", "shell"}}, []string{"cron", "shell"}},
		"scope":                 {storage.AutostartFilter{Scope: "user"}, []string{"shell"}},
		"user":                  {storage.AutostartFilter{User: "root"}, []string{"cron"}},
		"flagged":               {storage.AutostartFilter{Flagged: true}, []string{"cron"}},
		"flag":                  {storage.AutostartFilter{Flag: "hidden_path"}, []string{"cron"}},
		"part of a flag":        {storage.AutostartFilter{Flag: "hidden"}, nil},
		"path":                  {storage.AutostartFilter{Query: "BASHRC"}, []string{"shell"}},
		"schedule":              {storage.AutostartFilter{Query: "@daily"}, []string{"cron"}},
		"a wildcard is a text":  {storage.AutostartFilter{Query: "%wh_"}, []string{"sudo"}},
		"commands not searched": {storage.AutostartFilter{Query: "token"}, nil},
		"commands":              {storage.AutostartFilter{Query: "token", QueryCommands: true}, []string{"cron"}},
	} {
		if got := list(c.f); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v; want %v", name, got, c.want)
		}
	}

	page, _, _, err := db.Autostart().Entries(ctx, storage.AutostartFilter{HostID: h.ID}, storage.PageOpts{})
	if err != nil {
		t.Fatal(err)
	}
	e := page[0]
	if !slices.Equal(e.Commands, []storage.AutostartCommand{{Command: "backup --TOKEN=x y z"}, {Directive: "a"}}) ||
		e.Mode != 0o600 || *e.UID != 0 || len(e.Flags) != 2 || !e.Enabled || page[1].Enabled || page[1].Commands == nil {
		t.Errorf("entries = %+v, %+v", e, page[1])
	}
	for _, cursor := range []string{"nope", "MQ"} {
		if _, _, _, err := db.Autostart().Entries(ctx, storage.AutostartFilter{HostID: h.ID}, storage.PageOpts{Cursor: cursor}); err != nil && !errors.Is(err, storage.ErrInvalidCursor) {
			t.Errorf("cursor %q: %v", cursor, err)
		}
	}

	// The same content keeps the rows, another one replaces them.
	if snap := saveAutostart(t, db, h, "1", nil); !snap.Unchanged || len(list(storage.AutostartFilter{})) != 3 {
		t.Error("unchanged: entries rewritten")
	}
	if saveAutostart(t, db, h, "2", entries[:1]); len(list(storage.AutostartFilter{})) != 1 {
		t.Error("changed: entries kept")
	}
	if u, err := db.InventoryUsage(ctx); err != nil || u.AutostartEntries != 1 || u.AutostartEntryBytes == 0 {
		t.Errorf("usage = %+v, %v", u, err)
	}
}

// The findings count wherever the host's security results do, as long as
// the policy collects the kind.
func TestAutostartFindingsInSecurity(t *testing.T) {
	db := storagetest.OpenDB(t)
	ctx := context.Background()
	h := storagetest.SeedFleet(t, db, 1, 1).Hosts[0][0]
	rev := func() (n int64) {
		t.Helper()
		if err := db.QueryRowContext(ctx, `SELECT rev FROM host_list_revs WHERE project_id = ?`, h.ProjectID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	before := rev()
	saveAutostart(t, db, h, "1", nil, autostartFinding("reverse_shell", "critical"), autostartFinding("sudo_negated_command", "low"))
	if rev() <= before {
		t.Error("the host list's revision did not move")
	}
	saveSSHAudit(t, db, h, "1", nil, sshFinding("permit_tunnel", "low"))

	check := func(when string, want int) {
		t.Helper()
		repo := db.SecurityScans()
		var ids []string
		cursor := ""
		for {
			found, next, err := repo.ListFindings(ctx, h.ProjectID, storage.ListFindingsFilter{Limit: 1, Cursor: cursor})
			if err != nil {
				t.Fatal(err)
			}
			for _, f := range found {
				ids = append(ids, f.CheckID)
			}
			if next == "" {
				break
			}
			cursor = next
		}
		n, _, err := repo.CountFindings(ctx, h.ProjectID, storage.ListFindingsFilter{})
		if err != nil {
			t.Fatal(err)
		}
		sum, err := repo.Summary(ctx, h.ProjectID)
		if err != nil {
			t.Fatal(err)
		}
		sums, err := repo.LatestSummariesForProject(ctx, h.ProjectID)
		if err != nil {
			t.Fatal(err)
		}
		inv, err := repo.InventoryForHost(ctx, h.ID)
		if err != nil {
			t.Fatal(err)
		}
		crit := min(want-1, 1)
		if len(ids) != want || n != want || len(inv.Findings) != want || sum.Critical != crit || sums[h.ID].Counts.Critical != crit || sums[h.ID].Counts.Low != want-crit {
			t.Errorf("%s: %v, count %d, summary %+v, host %+v, inventory %d; want %d", when, ids, n, sum, sums[h.ID].Counts, len(inv.Findings), want)
		}
	}
	check("collected", 3)
	put := func(p *storage.InventoryPolicy) {
		t.Helper()
		p.ProjectID, p.UpdatedAtUnix = h.ProjectID, 1
		if err := db.InventoryPolicies().Put(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	put(&storage.InventoryPolicy{Mode: storage.InventoryModeFull, Skip: map[string]bool{storage.InventoryKindAutostart: true}})
	check("switched off", 1)
	put(&storage.InventoryPolicy{HostID: h.ID, Mode: storage.InventoryModeFull})
	check("on for the host", 3)
	// Both kinds keep their own findings.
	saveAutostart(t, db, h, "1", nil)
	check("nothing found", 1)
}
