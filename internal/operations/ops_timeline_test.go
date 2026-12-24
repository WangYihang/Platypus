package operations

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/changes"
	"github.com/WangYihang/Platypus/internal/storage"
)

const timelineSecret = "hunter2"

// seedTimeline gives the host rows of every source at base and later, but for
// the change, which was seen in 1970.
func seedTimeline(t *testing.T, f *fixture, h *storage.Host, base int64) {
	t.Helper()
	ctx := context.Background()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := f.db.ExecContext(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	seedChanges(t, f, h, storage.InventoryChange{
		Item: "entry", Change: "changed", ItemKey: "k", Title: "Cron job", User: "ada", Place: "/etc/cron.d/x", Severity: "high", AfterAt: 40,
		Details: []storage.ChangeDetail{{Field: "command", Before: "backup --password=" + timelineSecret, After: "sync", Private: true}},
	})
	if _, err := f.db.AuthEvents().Insert(ctx, h.ID, h.ProjectID, []*storage.AuthEvent{
		{EventKey: "1", Source: storage.AuthSourceJournal, Kind: "login", User: "ada", TsUs: base * 1_000_000},
		{EventKey: "2", Source: storage.AuthSourceJournal, Kind: "login_failed", User: timelineSecret, NamePrivate: true, TsUs: base*1_000_000 + 1},
		{EventKey: "3", Source: storage.AuthSourceJournal, Kind: "sudo", User: "ada", TsUs: base*1_000_000 + 2, AuthEventDetails: storage.AuthEventDetails{Command: "mysql --password=" + timelineSecret}},
		{EventKey: "4", Source: storage.AuthSourceJournal, Kind: "login", User: "ada", TsUs: time.Now().Add(48*time.Hour).Unix() * 1_000_000},
	}, 1); err != nil {
		t.Fatal(err)
	}
	for i, e := range []struct{ occurred, seen int64 }{{0, base - 100}, {base, base + 9}, {0, base + 10}} {
		exec(`INSERT INTO host_command_history(id,host_id,project_id,username,shell,source_path,entry_index,line_no,occurred_at_unix,command,command_hash,first_seen_at_unix,last_seen_at_unix)
			VALUES (?,?,?,'ada','bash','/h',?,0,?,?,'x',?,?)`, fmt.Sprintf("%s-%d", h.ID, i), h.ID, h.ProjectID, i, e.occurred, "curl --password="+timelineSecret, e.seen, e.seen)
	}
	at := time.Unix(base, 0).UTC()
	if err := f.db.Sessions().Insert(ctx, &storage.Session{ID: "s-" + h.ID, ProjectID: h.ProjectID, HostID: h.ID, IngressAddr: "x", RemoteAddr: "192.0.2.1:1", ConnectedAt: at}); err != nil {
		t.Fatal(err)
	}
	for i, kind := range []string{storage.AlertHostOffline, storage.AlertLoginFailures, storage.AlertSSHKeyAdded} {
		exec(`INSERT INTO alerts(id,project_id,rule_id,rule_name,kind,host_id,subject,state,severity,title,count,opened_at,last_seen_at)
			VALUES (?,?,?,'r',?,?,'s','open','high',?,1,?,?)`, fmt.Sprintf("a%d-%s", i, h.ID), h.ProjectID, fmt.Sprint("r", i, h.ID), kind, h.ID, kind, base*1000, base*1000)
	}
	for _, a := range []storage.Activity{
		{Action: "command.exec", TargetType: "agent", TargetID: h.AgentID, Meta: `{"command":"x --password=` + timelineSecret + `"}`},
		{Action: "download.file", TargetType: "agent", TargetID: h.ID},
		{Action: "session.start", TargetType: "agent", TargetID: h.AgentID},
		{Action: "host.report.view", TargetType: "host", TargetID: h.ID},
		{Action: "inventory.env.summary", TargetType: "host", TargetID: h.ID},
	} {
		a.At, a.ProjectID, a.ActorType, a.ActorUser, a.Category, a.Outcome = at, &h.ProjectID, storage.ActorTypeUser, "u-a-operator", "agent", storage.OutcomeSuccess
		if err := f.db.Activities().Record(ctx, &a); err != nil {
			t.Fatal(err)
		}
	}
}

// timelineSummary names each row by its source and what it is.
func timelineSummary(rows []TimelineRow) string {
	var out []string
	for _, r := range rows {
		what := ""
		switch {
		case r.Change != nil:
			what = r.Change.Change
		case r.Login != nil:
			what = r.Login.Kind
		case r.Command != nil:
			what = r.Time
		case r.Connection != nil:
			what = map[bool]string{true: "online", false: "offline"}[r.Connection.Online]
		case r.Alert != nil:
			what = r.Alert.Kind
		case r.Activity != nil:
			what = r.Activity.Action
		}
		out = append(out, r.Source+":"+what)
	}
	slices.Sort(out)
	return strings.Join(out, " ")
}

func TestHostTimelinePermissions(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	base := time.Now().Add(-time.Hour).Unix()
	seedTimeline(t, f, f.dbA, base)
	seedTimeline(t, f, f.dbB, base)
	all := strings.Join([]string{
		"alerts:host_offline alerts:login_failures alerts:ssh_key_added changes:changed commands:occurred commands:seen",
		"connections:online logins:login logins:sudo platypus:command.exec platypus:download.file",
	}, " ")
	// What a viewer lacks is inventory:history.
	viewer := "alerts:host_offline alerts:ssh_key_added changes:changed connections:online platypus:command.exec platypus:download.file"
	for role, want := range map[string]string{"operator": all, "admin": all, "global-admin": all, "viewer": viewer} {
		c := *f.callers[role]
		c.Origin = OriginREST
		res, err := f.svc.ListHostTimeline.Do(ctx, &c, &HostTimelineRequest{HostTarget: HostTarget{Host: f.dbA.ID}})
		if err != nil {
			t.Fatalf("%s: %v", role, err)
		}
		if got := timelineSummary(res.Events); got != want {
			t.Errorf("%s:\n%s\nwant\n%s", role, got, want)
		}
		for _, src := range res.Sources {
			history := src.Needs == string(authz.InventoryHistory)
			if src.Allowed != (role != "viewer" || !history) || src.Shown != (src.Allowed && src.Source != storage.TimelineFailedLogins) {
				t.Errorf("%s: %+v", role, src)
			}
			if !src.Allowed && src.SinceUs != 0 {
				t.Errorf("%s learns since when there are %s", role, src.Source)
			}
			if src.Source == storage.TimelineAlerts && slices.Contains(src.AlsoNeeds, string(authz.InventoryHistory)) != (role == "viewer") {
				t.Errorf("%s: alerts also need %v", role, src.AlsoNeeds)
			}
		}
		if ahead := map[bool]int{true: 0, false: 1}[role == "viewer"]; res.Ahead != ahead {
			t.Errorf("%s: %d ahead, want %d", role, res.Ahead, ahead)
		}
		if role == "viewer" && res.UndatedUntilUnix != 0 {
			t.Error("a viewer learns when commands were collected")
		}
	}
	for _, tc := range []struct {
		role   string
		source string
		want   apierror.Code
	}{
		{"viewer", storage.TimelineLogins, apierror.CodeForbidden}, {"viewer", storage.TimelineFailedLogins, apierror.CodeForbidden},
		{"viewer", storage.TimelineCommands, apierror.CodeForbidden}, {"operator", "nope", apierror.CodeInvalidArgument},
	} {
		_, err := f.svc.ListHostTimeline.Do(ctx, f.callers[tc.role], &HostTimelineRequest{HostTarget: HostTarget{Host: f.dbA.ID}, Sources: []string{storage.TimelineChanges, tc.source}})
		if KindOf(err) != tc.want {
			t.Errorf("%s asks for %s: %v", tc.role, tc.source, err)
		}
	}
	if _, err := f.svc.ListHostTimeline.Do(ctx, f.callers["non-member"], &HostTimelineRequest{HostTarget: HostTarget{Host: f.dbA.ID}}); err == nil {
		t.Error("someone outside of the project reads the timeline")
	}
	// A token that is limited to hosts:read, of someone who may read all.
	c := *f.callers["admin"]
	c.Token, c.EnforceScopes, c.TokenID, c.Scopes = true, true, "tok-1", []string{string(authz.HostsRead)}
	c.Limits = &storage.TokenProjects{All: true}
	res, err := f.svc.ListHostTimeline.Do(ctx, &c, &HostTimelineRequest{HostTarget: HostTarget{Host: f.dbA.ID}})
	if err != nil || timelineSummary(res.Events) != "alerts:host_offline connections:online" {
		t.Errorf("token: %v, %v", res, err)
	}
}

func TestHostTimelineRows(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	base := time.Now().Add(-time.Hour).Unix()
	seedTimeline(t, f, f.dbA, base)
	if err := f.db.InventoryPolicies().Put(ctx, &storage.InventoryPolicy{ProjectID: "A", Mode: storage.InventoryModeMasked, UpdatedAtUnix: 1}); err != nil {
		t.Fatal(err)
	}
	list := func(c Caller, change func(*HostTimelineRequest)) *HostTimeline {
		t.Helper()
		req := &HostTimelineRequest{HostTarget: HostTarget{Host: f.dbA.ID}, Sources: []string{"changes", "logins", "failed_logins", "commands", "connections", "alerts", "platypus"}}
		if change != nil {
			change(req)
		}
		res, err := f.svc.ListHostTimeline.Do(ctx, &c, req)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	rest, mcp := *f.callers["operator"], *f.callers["operator"]
	rest.Origin, mcp.MaskInventoryValues = OriginREST, true

	// The policy masks the commands for all; the name typed as a password
	// depends on the caller.
	res := list(rest, nil)
	for _, r := range res.Events {
		raw, _ := json.Marshal(r)
		shows := r.Activity != nil && r.Activity.Meta != nil || r.Login != nil && r.Login.Kind == "login_failed"
		if strings.Contains(string(raw), timelineSecret) != shows {
			t.Errorf("rest: %s", raw)
		}
		time, clock := "occurred", "server"
		switch {
		case r.Change != nil:
			time = "seen"
			if r.AfterUs != 40_000_000 || r.Change.Hostname != "db-a" {
				t.Errorf("change: %s", raw)
			}
		case r.Login != nil:
			clock = "host"
		case r.Command != nil && r.Command.OccurredAtUnix > 0:
			clock = "host"
		case r.Command != nil:
			time = "seen"
		}
		if r.Time != time || r.Clock != clock {
			t.Errorf("%s by the clock of the %s: %s", r.Time, r.Clock, raw)
		}
		if a := r.Activity; a != nil && a.ActorName != "a-operator" {
			t.Errorf("activity by %q", a.ActorName)
		}
	}
	if res.Redaction != "policy" || res.NamesHidden || res.UndatedUntilUnix != base-100 || res.Cut != nil {
		t.Errorf("rest: %+v", res)
	}
	res = list(mcp, nil)
	if raw, _ := json.Marshal(res); strings.Contains(string(raw), timelineSecret) || !res.NamesHidden || !res.ValuesHiddenByMCP || res.Cut == nil {
		t.Errorf("mcp: %s", raw)
	}

	for name, tc := range map[string]struct {
		change func(*HostTimelineRequest)
		want   string
	}{
		"severity":    {func(r *HostTimelineRequest) { r.Severities = []string{"high"}; r.Sources = nil }, "alerts:host_offline alerts:login_failures alerts:ssh_key_added changes:changed"},
		"user":        {func(r *HostTimelineRequest) { r.User = "a-operator" }, "platypus:command.exec platypus:download.file"},
		"query":       {func(r *HostTimelineRequest) { r.Query = "curl" }, "commands:occurred commands:seen"},
		"query name":  {func(r *HostTimelineRequest) { r.User = timelineSecret }, "failed_logins:login_failed"},
		"since":       {func(r *HostTimelineRequest) { r.SinceUnix = base + 1; r.Sources = nil }, "commands:seen"},
		"until":       {func(r *HostTimelineRequest) { r.UntilUnix = base; r.Sources = nil }, "changes:changed"},
		"ahead":       {func(r *HostTimelineRequest) { r.SinceUnix = time.Now().Unix() + 60; r.UntilUnix = maxAuthUnix }, "logins:login"},
		"since query": {func(r *HostTimelineRequest) { r.Query = "curl"; r.UntilUnix = base + 31*24*3600 + 100 }, ""},
	} {
		res := list(rest, tc.change)
		if got := timelineSummary(res.Events); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
	if res := list(rest, func(r *HostTimelineRequest) { r.Query = "curl" }); res.SinceUnix < base-31*24*3600 || res.SinceUnix > base-28*24*3600 {
		t.Errorf("a search goes back to %d", res.SinceUnix)
	}

	// Pages: what comes with the first only, and all rows once.
	var got []TimelineRow
	for cursor := ""; ; {
		res := list(rest, func(r *HostTimelineRequest) { r.Limit, r.Cursor = "3", cursor })
		if (res.Ahead > 0) != (cursor == "") || (res.Sources[0].SinceUs > 0) != (cursor == "") {
			t.Errorf("page after %q: %+v", cursor, res)
		}
		got = append(got, res.Events...)
		if cursor = res.NextCursor; cursor == "" {
			break
		}
	}
	if whole := list(rest, nil).Events; timelineSummary(got) != timelineSummary(whole) {
		t.Errorf("pages: %s\nwant   %s", timelineSummary(got), timelineSummary(whole))
	}

	for name, change := range map[string]func(*HostTimelineRequest){
		"severity": func(r *HostTimelineRequest) { r.Severities = []string{"bad"} },
		"since":    func(r *HostTimelineRequest) { r.SinceUnix = -1 },
		"until":    func(r *HostTimelineRequest) { r.UntilUnix = maxAuthUnix + 1 },
		"limit":    func(r *HostTimelineRequest) { r.Limit = "x" },
		"cursor":   func(r *HostTimelineRequest) { r.Cursor = "junk" },
	} {
		req := &HostTimelineRequest{HostTarget: HostTarget{Host: f.dbA.ID}}
		change(req)
		if _, err := f.svc.ListHostTimeline.Do(ctx, &rest, req); KindOf(err) != apierror.CodeInvalidArgument {
			t.Errorf("bad %s: %v", name, err)
		}
	}
}

// What was searched for may be a password: the activity log has none of it.
func TestHostTimelineAudit(t *testing.T) {
	f := newFixture(t)
	rec := activity.New(f.db)
	activity.SetRecorder(rec)
	t.Cleanup(func() { activity.SetRecorder(nil) })
	c := *f.callers["operator"]
	if _, err := f.svc.ListHostTimeline.Do(context.Background(), &c, &HostTimelineRequest{HostTarget: HostTarget{Host: f.dbA.ID}, User: timelineSecret, Query: timelineSecret}); err != nil {
		t.Fatal(err)
	}
	rec.Close()
	rows, _, err := f.db.Activities().List(context.Background(), storage.ActivityFilter{Actions: []string{"timeline.view"}})
	if err != nil || len(rows) != 1 {
		t.Fatalf("%v, %v", rows, err)
	}
	if r := rows[0]; r.TargetType != "host" || r.TargetID != f.dbA.ID || strings.Contains(r.Meta, timelineSecret) || !strings.Contains(r.Meta, "searched") || !strings.Contains(r.Meta, "changes,logins,commands") {
		t.Errorf("%+v", r)
	}
}

// Before the first change nothing had changed: the timeline says since when
// that is known.
func TestHostTimelineKnowsSinceWhenNothingChanged(t *testing.T) {
	f := newFixture(t)
	seedChanges(t, f, f.dbA)
	res, err := f.svc.ListHostTimeline.Do(context.Background(), f.callers["viewer"], &HostTimelineRequest{HostTarget: HostTarget{Host: f.dbA.ID}})
	if err != nil || len(res.Events) != 0 || res.Sources[0].Source != storage.TimelineChanges || res.Sources[0].SinceUs != 100_000_000 ||
		!slices.Equal(res.Sources[0].NotCollected, slices.DeleteFunc(changes.Kinds(), func(k string) bool { return k == storage.InventoryKindAutostart })) ||
		len(res.Sources[0].Limited) != 0 {
		t.Errorf("%+v, %v", res, err)
	}
	if _, err := f.db.ExecContext(context.Background(), `UPDATE alert_sources SET items_tag = ? WHERE host_id = ?`, "t"+storage.ItemsFull, f.dbA.ID); err != nil {
		t.Fatal(err)
	}
	res, err = f.svc.ListHostTimeline.Do(context.Background(), f.callers["viewer"], &HostTimelineRequest{HostTarget: HostTarget{Host: f.dbA.ID}})
	if err != nil || !slices.Equal(res.Sources[0].Limited, []string{storage.InventoryKindAutostart}) {
		t.Errorf("limited: %+v, %v", res, err)
	}
}

func TestHostTimelineChangeFilters(t *testing.T) {
	f := newFixture(t)
	seedTimeline(t, f, f.dbA, time.Now().Add(-time.Hour).Unix())
	for _, tc := range []struct {
		kinds, changes []string
		want           string
	}{
		{[]string{"autostart"}, nil, "changes:changed"},
		{[]string{"containers"}, nil, ""},
		{nil, []string{"changed", "added"}, "changes:changed"},
		{nil, []string{"added"}, ""},
	} {
		req := &HostTimelineRequest{HostTarget: HostTarget{Host: f.dbA.ID}, Kinds: tc.kinds, Changes: tc.changes}
		res, err := f.svc.ListHostTimeline.Do(context.Background(), f.callers["operator"], req)
		if err != nil || timelineSummary(res.Events) != tc.want || res.Ahead != 0 {
			t.Errorf("%v %v: %+v, %v; want %q", tc.kinds, tc.changes, res, err, tc.want)
		}
	}
	for _, req := range []*HostTimelineRequest{{Kinds: []string{"x"}}, {Changes: []string{"x"}}} {
		req.Host = f.dbA.ID
		if _, err := f.svc.ListHostTimeline.Do(context.Background(), f.callers["operator"], req); KindOf(err) != apierror.CodeInvalidArgument {
			t.Errorf("%+v: %v", req, err)
		}
	}
}
