package operations

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/storage"
)

const typedPassword = "hunter2-typed"

// seedAuthEvents stores a login of alice with a key, her sudo with a
// secret, a failed login of root, and one with a password as the name.
func seedAuthEvents(t *testing.T, f *fixture, h *storage.Host) {
	t.Helper()
	ctx := context.Background()
	yes, no := true, false
	now := time.Now()
	event := func(source, kind, user string, ago time.Duration, d storage.AuthEventDetails) *storage.AuthEvent {
		return &storage.AuthEvent{
			EventKey: h.ID + source + kind + user, Source: source, Kind: kind, User: user, TsUs: now.Add(-ago).UnixMicro(),
			RemoteIP: "192.0.2.1", AuthEventDetails: d,
		}
	}
	login := event("journal", "login", "alice", 4*time.Minute, storage.AuthEventDetails{UserKnown: &yes})
	login.KeyFingerprint = "SHA256:u000"
	events := []*storage.AuthEvent{
		login,
		event("journal", "sudo", "alice", 3*time.Minute, storage.AuthEventDetails{Command: "/bin/curl -H API_TOKEN=raw-secret " + strings.Repeat("y", 2000)}),
		event("btmp", "login_failed", "root", 2*time.Minute, storage.AuthEventDetails{UserKnown: &yes}),
		event("btmp", "login_failed", typedPassword, time.Minute, storage.AuthEventDetails{UserKnown: &no}),
		event("btmp", "login_failed", "root"+strings.Repeat("r", 100), 30*time.Second, storage.AuthEventDetails{UserKnown: &yes}),
	}
	if _, err := f.db.AuthEvents().Insert(ctx, h.ID, h.ProjectID, events, 1); err != nil {
		t.Fatal(err)
	}
	from := now.Add(-time.Hour).Unix()
	for _, s := range []*storage.AuthSourceState{
		{Source: "log", ReadAtUnix: now.Unix(), CompleteFromUnix: &from, Statuses: []storage.AuthSourceStatus{{Source: "journal", Path: "/usr/bin/journalctl", Available: true}},
			Gaps: []storage.AuthGap{{FromUnix: from, ToUnix: from + 60, Cursor: "c", Reason: "stopped"}}},
		{Source: "utmp", ReadAtUnix: now.Unix(), Sessions: []*storage.AuthEvent{{User: "alice", TsUs: 1, TTY: "pts/0"}}},
	} {
		if err := f.db.AuthEvents().SaveSource(ctx, h.ID, h.ProjectID, s); err != nil {
			t.Fatal(err)
		}
	}
}

// historyReader may read the history but no inventory values.
func historyReader(t *testing.T, f *fixture) *Caller {
	t.Helper()
	ctx := context.Background()
	now := time.Now().UTC()
	if err := f.db.Roles().Create(ctx, &storage.Role{Slug: "historian", Name: "historian", IsProject: true, CreatedAt: now, UpdatedAt: now},
		[]string{string(authz.HostsRead), string(authz.InventoryHistory), string(authz.InventoryRead)}); err != nil {
		t.Fatal(err)
	}
	if err := f.db.Projects().AddMember(ctx, "A", f.callers["non-member"].UserID, "historian"); err != nil {
		t.Fatal(err)
	}
	c := *f.callers["non-member"]
	c.Origin = OriginREST
	return &c
}

// authAnswers is everything the read operations tell c, as JSON.
func authAnswers(t *testing.T, f *fixture, c *Caller, filter AuthEventFilter) string {
	t.Helper()
	ctx := context.Background()
	target := HostTarget{Host: f.dbA.ID}
	var all []any
	add := func(v any, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, v)
	}
	list, err := f.svc.ListAuthEvents.Do(ctx, c, &HostAuthEventsRequest{HostTarget: target, AuthEventFilter: filter})
	add(list, err)
	found, err := f.svc.SearchAuthEvents.Do(ctx, c, &AuthEventSearchRequest{Project: "A", AuthEventFilter: filter})
	add(found, err)
	export, err := f.svc.ExportAuthEvents.Do(ctx, c, &AuthEventSearchRequest{Project: "A", AuthEventFilter: filter})
	add(export, err)
	summary, err := f.svc.GetAuthEventsSummary.Do(ctx, c, &AuthEventsSummaryRequest{HostTarget: target})
	add(summary, err)
	raw, err := json.Marshal(all)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestAuthEventsHideTypedPasswords(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	seedAuthEvents(t, f, f.dbA)
	rec := activity.New(f.db)
	activity.SetRecorder(rec)
	t.Cleanup(func() { activity.SetRecorder(nil) })
	rest := *f.callers["operator"]
	rest.Origin = OriginREST

	if raw := authAnswers(t, f, &rest, AuthEventFilter{}); strings.Count(raw, typedPassword) != 4 || !strings.Contains(raw, `"names_hidden":false`) {
		t.Errorf("with inventory:secrets: %s", raw)
	}
	historian := historyReader(t, f)
	for name, c := range map[string]*Caller{"without inventory:secrets": historian, "MCP without the flag": masking(f.callers["operator"])} {
		raw := authAnswers(t, f, c, AuthEventFilter{})
		if strings.Contains(raw, typedPassword) || strings.Count(raw, `"user_hidden":true`) != 3 || strings.Count(raw, `"names_hidden":true`) != 4 ||
			!strings.Contains(raw, `"hidden_name_failures":1`) || !strings.Contains(raw, `"user":"alice"`) {
			t.Errorf("%s: %s", name, raw)
		}
		// Asking for the name finds nothing, as for one that is not there.
		for _, user := range []string{typedPassword, inventory.Mask, "nobody"} {
			res, err := f.svc.SearchAuthEvents.Do(ctx, c, &AuthEventSearchRequest{Project: "A", AuthEventFilter: AuthEventFilter{User: user}})
			if err != nil || len(res.Events) != 0 || res.MaskedValues != 0 {
				t.Errorf("%s: %q found %+v, %v", name, user, res, err)
			}
		}
	}
	res, err := f.svc.SearchAuthEvents.Do(ctx, &rest, &AuthEventSearchRequest{Project: "A", AuthEventFilter: AuthEventFilter{User: typedPassword}})
	if err != nil || len(res.Events) != 1 {
		t.Errorf("with inventory:secrets: %+v, %v", res, err)
	}
	// Nor do errors and activity rows have the name.
	_, err = f.svc.SearchAuthEvents.Do(ctx, &rest, &AuthEventSearchRequest{Project: "A", AuthEventFilter: AuthEventFilter{User: typedPassword, Result: "maybe"}})
	if KindOf(err) != apierror.CodeInvalidArgument || strings.Contains(err.Error(), typedPassword) {
		t.Errorf("err = %v", err)
	}
	rec.Close()
	rows, _, err := f.db.Activities().List(ctx, storage.ActivityFilter{})
	if err != nil {
		t.Fatal(err)
	}
	queries, actions := 0, map[string]bool{}
	for _, a := range rows {
		raw, _ := json.Marshal(a)
		if strings.Contains(string(raw), typedPassword) {
			t.Errorf("activity row: %s", raw)
		}
		queries += strings.Count(a.Meta, `"user_query":true`)
		actions[a.Action] = true
	}
	if queries != 8 {
		t.Errorf("%d rows say that a user was asked for, want 8", queries)
	}
	for _, want := range []string{"view", "summary", "search", "export"} {
		if !actions["inventory.auth."+want] {
			t.Errorf("no row for %s: %v", want, actions)
		}
	}
}

func TestAuthEventsCommandsAndBounds(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	seedAuthEvents(t, f, f.dbA)
	rest, mcp := *f.callers["operator"], *f.callers["operator"]
	rest.Origin = OriginREST
	sudo := func(c *Caller) (AuthEventView, inventory.Redaction) {
		t.Helper()
		res, err := f.svc.ListAuthEvents.Do(ctx, c, &HostAuthEventsRequest{HostTarget: HostTarget{Host: f.dbA.ID}, AuthEventFilter: AuthEventFilter{Kind: "sudo"}})
		if err != nil || len(res.Events) != 1 {
			t.Fatalf("%+v, %v", res, err)
		}
		return res.Events[0], res.Redaction
	}
	if e, red := sudo(&rest); len(e.Command) < 2000 || !strings.Contains(e.Command, "raw-secret") || e.Truncated || red != inventory.RedactNone {
		t.Errorf("REST: %d bytes, %s", len(e.Command), red)
	}
	if e, _ := sudo(&mcp); len(e.Command) > MaxAuthTextBytes || !e.Truncated {
		t.Errorf("MCP: %d bytes, truncated %v", len(e.Command), e.Truncated)
	}
	if err := f.db.InventoryPolicies().Put(ctx, &storage.InventoryPolicy{ProjectID: "A", Mode: storage.InventoryModeMasked, UpdatedAtUnix: 1}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []*Caller{&rest, &mcp} {
		if e, red := sudo(c); strings.Contains(e.Command, "raw-secret") || !strings.Contains(e.Command, "/bin/curl") || red != inventory.RedactPolicy {
			t.Errorf("masked policy, %s: %.80s", red, e.Command)
		}
	}
	// A name of 104 bytes.
	for _, c := range []*Caller{&rest, &mcp} {
		bounded := c == &mcp
		list, err := f.svc.ListAuthEvents.Do(ctx, c, &HostAuthEventsRequest{HostTarget: HostTarget{Host: f.dbA.ID}, ListPage: ListPage{Limit: "1"}})
		if err != nil || list.NextCursor == "" || list.Coverage == nil {
			t.Fatalf("%+v, %v", list, err)
		}
		sum, err := f.svc.GetAuthEventsSummary.Do(ctx, c, &AuthEventsSummaryRequest{HostTarget: HostTarget{Host: f.dbA.ID}})
		if err != nil {
			t.Fatal(err)
		}
		longest := slices.MaxFunc(sum.TopFailedUsers, func(a, b AuthTally) int { return len(a.Value) - len(b.Value) })
		want := 104
		if bounded {
			want = MaxAuthNameBytes
		}
		if len(list.Events[0].User) != want || len(longest.Value) != want || list.Events[0].Truncated != bounded || sum.Truncated != bounded {
			t.Errorf("bounded=%v: names of %d and %d bytes", bounded, len(list.Events[0].User), len(longest.Value))
		}
	}
}

func TestAuthEventsSummaryAndCoverage(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	op := f.callers["operator"]
	target := HostTarget{Host: f.dbA.ID}
	sum, err := f.svc.GetAuthEventsSummary.Do(ctx, op, &AuthEventsSummaryRequest{HostTarget: target})
	if err != nil || sum.Sessions != nil || sum.Days == nil || sum.Coverage.CompleteFromUnix != nil || sum.Coverage.CompleteToUnix != 0 {
		t.Fatalf("never collected: %+v, %v", sum, err)
	}
	seedAuthEvents(t, f, f.dbA)
	sum, err = f.svc.GetAuthEventsSummary.Do(ctx, op, &AuthEventsSummaryRequest{HostTarget: target, Days: 2})
	if err != nil {
		t.Fatal(err)
	}
	if sum.Counts["login_failed"] != 3 || sum.Counts["login"] != 1 || sum.Counts["sudo"] != 1 || len(sum.Days) == 0 ||
		len(sum.TopFailedRemotes) != 1 || sum.TopFailedRemotes[0].Failures != 3 || len(sum.TopFailedUsers) != 3 ||
		len(sum.Sessions) != 1 || sum.Sessions[0].User != "alice" || len(sum.LastLogins) != 1 || sum.LastLogins[0].User != "alice" {
		t.Errorf("summary = %+v", sum)
	}
	cov := sum.Coverage
	if len(cov.Gaps) != 1 || !cov.Gaps[0].Open || cov.Gaps[0].Log != "log" || cov.CompleteFromUnix == nil || *cov.CompleteFromUnix != cov.Gaps[0].ToUnix ||
		len(cov.Sources) != 1 || cov.Sources[0].Source != "journal" {
		t.Errorf("coverage = %+v", cov)
	}
	for _, days := range []int{-1, 366} {
		if _, err := f.svc.GetAuthEventsSummary.Do(ctx, op, &AuthEventsSummaryRequest{HostTarget: target, Days: days}); KindOf(err) != apierror.CodeInvalidArgument {
			t.Errorf("%d days: %v", days, err)
		}
	}
	for name, bad := range map[string]AuthEventFilter{
		"kind": {Kind: "x"}, "result": {Result: "x"}, "source": {Source: "utmp"}, "negative": {Since: -1}, "huge": {Until: 1 << 60}, "order": {Since: 5, Until: 4},
	} {
		if _, err := f.svc.ListAuthEvents.Do(ctx, op, &HostAuthEventsRequest{HostTarget: target, AuthEventFilter: bad}); KindOf(err) != apierror.CodeInvalidArgument {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// The export goes on where a limit stopped it, and refuses a larger one.
func TestExportAuthEventsPages(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	var events []*storage.AuthEvent
	for i := range 450 {
		events = append(events, &storage.AuthEvent{EventKey: fmt.Sprint(i), Source: "wtmp", Kind: "login", User: "u", TsUs: int64(i) * 10_000_000})
	}
	if _, err := f.db.AuthEvents().Insert(ctx, f.dbA.ID, "A", events, 1); err != nil {
		t.Fatal(err)
	}
	op := f.callers["operator"]
	seen := 0
	for cursor := ""; ; {
		res, err := f.svc.ExportAuthEvents.Do(ctx, op, &AuthEventSearchRequest{Project: "A", ListPage: ListPage{Limit: "400", Cursor: cursor}})
		if err != nil {
			t.Fatal(err)
		}
		seen += len(res.Events)
		if cursor = res.NextCursor; cursor == "" {
			break
		}
	}
	if seen != 450 {
		t.Errorf("exported %d", seen)
	}

	// In pages it has the same events, and ends at the same place, also when
	// others come and go meanwhile.
	for _, limit := range []string{"1", "200", "201", "400", "450", ""} {
		req := AuthEventSearchRequest{Project: "A", ListPage: ListPage{Limit: limit}}
		whole, err := f.svc.ExportAuthEvents.Do(ctx, op, &req)
		if err != nil {
			t.Fatal(err)
		}
		var got []AuthEventView
		req.Each = func(page []AuthEventView) error {
			if len(page) > storage.MaxPageLimit {
				t.Errorf("a page of %d", len(page))
			}
			got = append(got, page...)
			newer := &storage.AuthEvent{EventKey: fmt.Sprint(limit, "-", len(got)), Source: "wtmp", Kind: "login", User: "u", TsUs: 1_700_000_000_000_000}
			_, err := f.db.AuthEvents().Insert(ctx, f.dbA.ID, "A", []*storage.AuthEvent{newer}, 1)
			return err
		}
		res, err := f.svc.ExportAuthEvents.Do(ctx, op, &req)
		if err != nil || len(res.Events) != 0 {
			t.Fatalf("limit %q: %d events, %v", limit, len(res.Events), err)
		}
		if !reflect.DeepEqual(got, whole.Events) || res.NextCursor != whole.NextCursor {
			t.Errorf("limit %q: %d events up to %q; want %d up to %q", limit, len(got), res.NextCursor, len(whole.Events), whole.NextCursor)
		}
	}
	failed := errors.New("disk full")
	if _, err := f.svc.ExportAuthEvents.Do(ctx, op, &AuthEventSearchRequest{Project: "A", Each: func([]AuthEventView) error { return failed }}); !errors.Is(err, failed) {
		t.Errorf("a failure of the reader: %v", err)
	}
	if _, err := f.svc.ExportAuthEvents.Do(ctx, op, &AuthEventSearchRequest{Project: "A", ListPage: ListPage{Limit: "10001"}}); KindOf(err) != apierror.CodeInvalidArgument {
		t.Errorf("a limit over the maximum: %v", err)
	}
}

func TestSSHKeysLastLogin(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	seedSSHAudit(t, f, f.dbA, 2)
	seedSSHAudit(t, f, f.hostA, 2)
	seedAuthEvents(t, f, f.dbA)
	keys := func(c *Caller, h *storage.Host) []SSHKeyView {
		t.Helper()
		res, err := f.svc.ListHostSSHKeys.Do(ctx, c, &HostSSHKeysRequest{HostTarget: HostTarget{Host: h.ID}})
		if err != nil || len(res.Keys) != 2 {
			t.Fatalf("%+v, %v", res, err)
		}
		return res.Keys
	}
	here := keys(f.callers["operator"], f.dbA)
	if u := here[0].LastLogin; u == nil || u.HostUs == 0 || u.ProjectUs != u.HostUs {
		t.Errorf("used here: %+v", u)
	}
	if u := here[1].LastLogin; u == nil || *u != (SSHKeyLastLogin{}) {
		t.Errorf("never used: %+v", u)
	}
	if u := keys(f.callers["operator"], f.hostA)[0].LastLogin; u == nil || u.HostUs != 0 || u.ProjectUs == 0 {
		t.Errorf("used elsewhere: %+v", u)
	}
	// Who may not read the login events is not told.
	if u := keys(f.callers["viewer"], f.dbA)[0].LastLogin; u != nil {
		t.Errorf("viewer: %+v", u)
	}
	found, err := f.svc.SearchSSHKeys.Do(ctx, f.callers["operator"], &SSHKeySearchRequest{Project: "A", Fingerprint: "u000"})
	if err != nil || len(found.Keys) != 2 || found.Keys[0].LastLogin == nil || found.Keys[1].LastLogin == nil {
		t.Errorf("search: %+v, %v", found, err)
	}
}
