package inventory

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/hostfacts/autostart"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

func autostartItem(kind, scope, user, path string, line int, flags ...string) item {
	list := []item{}
	for _, f := range flags {
		list = append(list, item{"flag": f, "lines": []int{2}, "count": 1})
	}
	return item{"item": "entry", "kind": kind, "scope": scope, "user": user, "path": path, "line": line, "name": "n", "trigger": "schedule",
		"schedule": "* * * * *", "commands": []item{{"directive": "", "command": "run --token=hunter2"}}, "enabled": true,
		"mtime_unix": 5, "size": 9, "mode": 0o644, "uid": 0, "gid": 0, "flags": list, "truncated": false}
}

// autostartAgent serves pages in order; the cursor is the page's number.
func autostartAgent(calls *int, pages ...item) func(*v2pb.PluginCallRequest) *v2pb.PluginCallResponse {
	return func(pc *v2pb.PluginCallRequest) *v2pb.PluginCallResponse {
		*calls++
		if pc.GetPluginId() != AutostartPluginID || pc.GetMethod() != autostartMethod {
			return &v2pb.PluginCallResponse{Error: "unexpected call"}
		}
		var req struct {
			Cursor string `json:"cursor"`
		}
		_ = json.Unmarshal(pc.GetPayload(), &req)
		n := 0
		_, _ = fmt.Sscanf(req.Cursor, "p%d", &n)
		if pages[n] == nil {
			return &v2pb.PluginCallResponse{Error: "plugin timed out"}
		}
		page := item{"next_cursor": fmt.Sprintf("p%d", n+1), "done": n == len(pages)-1}
		for k, v := range pages[n] {
			page[k] = v
		}
		return pluginResp(page)
	}
}

func collectAutostartFrom(t *testing.T, limits func(*autostartLimits), pages ...item) (*storage.DB, *storage.Host, *autostart.Audit, []*storage.AutostartEntry, error) {
	t.Helper()
	db, host := newInventoryTestDB(t)
	host.AgentID = "agent-autostart"
	l := defaultAutostartLimits
	if limits != nil {
		limits(&l)
	}
	calls := 0
	audit, err := collectAutostart(context.Background(), fakePluginAgent(t, host.AgentID, autostartAgent(&calls, pages...)), db, host, l)
	entries, _, _, listErr := db.Autostart().Entries(context.Background(), storage.AutostartFilter{HostID: host.ID}, storage.PageOpts{Limit: 200})
	if listErr != nil {
		t.Fatal(listErr)
	}
	return db, host, audit, entries, err
}

func TestCollectAutostart_Pages(t *testing.T) {
	first := autostartItem("cron", "system", "root", "/etc/crontab", 3)
	db, host, audit, entries, err := collectAutostartFrom(t, nil,
		item{"items": []item{
			first,
			{"item": "warning", "code": "malformed_lines", "path": "/etc/crontab", "line": 9, "message": "1 line not understood"},
			{"item": "count", "name": "systemd_units_masked", "value": 2},
		}},
		item{"items": []item{}},
		// The file changed: its entries come again.
		item{"owner_missing": true, "items": []item{
			{"item": "warning", "code": "file_changed", "path": "/etc/crontab", "line": 0, "message": "changed"},
			first, autostartItem("cron", "system", "ann", "/etc/crontab", 4, "reverse_shell"), autostartItem("shell", "user", "ann", "/home/ann/.bashrc", 0, "preload"),
		}})
	if err != nil {
		t.Fatal(err)
	}
	if audit.Incomplete || audit.EntriesTotal != 3 || audit.Kinds["cron"] != 2 || audit.Counts["systemd_units_masked"] != 2 ||
		!audit.OwnersMissing || len(audit.Warnings) != 2 || !slices.Equal(audit.Users, []string{"ann", "root"}) {
		t.Fatalf("audit = %+v", audit)
	}
	if len(entries) != 3 {
		t.Fatalf("%d entries stored", len(entries))
	}
	e := entries[1]
	if e.User != "ann" || e.Line != 4 || e.Commands[0].Command != "run --token=hunter2" || e.Mode != 0o644 || *e.UID != 0 || e.Size != 9 ||
		len(e.Flags) != 1 || e.Flags[0].Severity != "critical" || e.Flags[0].Lines[0] != 2 {
		t.Errorf("entry = %+v", e)
	}
	findings, err := db.Autostart().Findings(context.Background(), host.ID)
	if err != nil || len(findings) != 2 || findings[0].CheckID != "autostart.reverse_shell" {
		t.Fatalf("findings = %v, %v", findings, err)
	}
	for _, f := range findings {
		if strings.Contains(f.Evidence, "hunter2") {
			t.Errorf("a command in the evidence: %s", f.Evidence)
		}
	}
	if w := autostartStatusWarnings(audit); len(w) != 2 || w[0] != "/etc/crontab:9: 1 line not understood" {
		t.Errorf("status = %q", w)
	}
}

// Every limit keeps what there is and says what is missing.
func TestCollectAutostart_Limits(t *testing.T) {
	var ann, system, notes []item
	for i := range 5 {
		ann = append(ann, autostartItem("cron", "user", "ann", "/var/spool/cron/ann", i+1))
		system = append(system, autostartItem("cron", "system", "root", "/etc/crontab", i+1))
		notes = append(notes, item{"item": "warning", "code": "x", "path": "/p", "line": i, "message": "m"})
	}
	bob := autostartItem("cron", "user", "bob", "/var/spool/cron/bob", 1)
	for name, c := range map[string]struct {
		limit  func(*autostartLimits)
		pages  []item
		stored int
		reason string
	}{
		"one user":  {func(l *autostartLimits) { l.perUser = 2 }, []item{{"items": append(slices.Clone(ann), bob)}}, 3, `3 entries of "ann" left out, over 2 for one user`},
		"entries":   {func(l *autostartLimits) { l.entries = 4 }, []item{{"items": system}}, 4, "1 entries left out, over 4 on the host"},
		"bytes":     {func(l *autostartLimits) { l.bytes = 0 }, []item{{"items": system}}, 0, "5 entries left out, over 0 MiB on the host"},
		"warnings":  {func(l *autostartLimits) { l.warnings = 2 }, []item{{"items": notes}}, 0, "3 warnings left out, over 2"},
		"pages":     {func(l *autostartLimits) { l.pages = 1 }, []item{{"items": system}, {"items": ann}}, 5, "stopped after 1 pages: the entries that come after /etc/crontab are missing"},
		"time":      {func(l *autostartLimits) { l.budget = -time.Second }, []item{{"items": system}}, 0, "stopped after -1s: the entries that come before the first of them are missing"},
		"stuck":     {nil, []item{{"items": system}, {"items": []item{}, "next_cursor": "p1"}, {}}, 5, "the collector's cursor did not move: the entries that come after /etc/crontab are missing"},
		"too large": {nil, []item{{"items": system, "truncated": true}}, 5, "the collector left out entries that do not fit a page, see the warnings"},
		"new kind":  {nil, []item{{"items": []item{{"item": "hologram"}}}}, 0, "the collector returned hologram items, which this server does not know"},
	} {
		_, _, audit, entries, err := collectAutostartFrom(t, c.limit, c.pages...)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if len(entries) != c.stored || !audit.Incomplete || !slices.Equal(audit.IncompleteReasons, []string{c.reason}) {
			t.Errorf("%s: %d stored, incomplete %v %q", name, len(entries), audit.Incomplete, audit.IncompleteReasons)
		}
		if w := autostartStatusWarnings(audit); len(w) == 0 || w[0] != c.reason {
			t.Errorf("%s: status = %q", name, w)
		}
	}
}

// A call that fails keeps the previous collection.
func TestCollectAutostart_FailureKeepsPrevious(t *testing.T) {
	ctx := context.Background()
	db, host, _, _, err := collectAutostartFrom(t, nil, item{"items": []item{autostartItem("cron", "system", "root", "/a", 1)}})
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	svc := fakePluginAgent(t, host.AgentID, autostartAgent(&calls, item{"items": []item{}}, nil))
	if _, _, err := RefreshAutostart(ctx, svc, db, host, storage.InventoryTriggerManual); err == nil || calls != 2 {
		t.Fatalf("%d calls, %v", calls, err)
	}
	if entries, _, total, err := db.Autostart().Entries(ctx, storage.AutostartFilter{HostID: host.ID}, storage.PageOpts{}); err != nil || total != 1 || len(entries) != 1 {
		t.Errorf("entries = %v, %v", entries, err)
	}
	status, err := db.InventoryStatuses().ListByHost(ctx, host.ID)
	if err != nil || len(status) != 1 {
		t.Errorf("status = %v, %v", status, err)
	}
}
