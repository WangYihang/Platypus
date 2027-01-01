package storage_test

import (
	"context"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
)

// readEvent is a coalescible /fs/list call by alice on host agent-1.
func readEvent(at time.Time) *storage.Activity {
	pid := "proj-1"
	return &storage.Activity{
		At:         at,
		ProjectID:  &pid,
		ActorType:  storage.ActorTypeUser,
		ActorUser:  "alice",
		ActorIP:    "10.0.0.1",
		Category:   storage.CategoryFile,
		Action:     "file.list",
		TargetType: "agent",
		TargetID:   "agent-1",
		Outcome:    storage.OutcomeSuccess,
		Meta:       `{"path":"/etc"}`,
	}
}

func listAll(t *testing.T, db *storage.DB) []*storage.Activity {
	t.Helper()
	got, _, err := db.Activities().List(context.Background(), storage.AllHosts(), storage.ActivityFilter{Limit: storage.MaxActivityListLimit})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	return got
}

func record(t *testing.T, db *storage.DB, e *storage.Activity) {
	t.Helper()
	if err := db.Activities().Record(context.Background(), e); err != nil {
		t.Fatalf("Record %s: %v", e.Action, err)
	}
}

// The allow-list is the security boundary of coalescing: changing it
// must be a deliberate, reviewed edit to this test.
func TestCoalescibleActions_AllowList(t *testing.T) {
	want := []string{"agent.sysinfo", "file.list", "file.stat", "inventory.auth.summary", "inventory.auth.view", "inventory.autostart.list", "inventory.autostart.view", "inventory.backups.list", "inventory.backups.view", "inventory.changes.view", "inventory.containers.images", "inventory.containers.list", "inventory.containers.view", "inventory.credential_files.list", "inventory.credential_files.view", "inventory.developer_tools.list", "inventory.developer_tools.view", "inventory.env.view", "inventory.file_integrity.changes", "inventory.file_integrity.list", "inventory.file_integrity.view", "inventory.git_repositories.list", "inventory.git_repositories.view", "inventory.hardware.list", "inventory.hardware.view", "inventory.history.view", "inventory.neighbours.list", "inventory.neighbours.view", "inventory.network_security.list", "inventory.network_security.view", "inventory.package_audit.list", "inventory.package_audit.view", "inventory.services.list", "inventory.services.view", "inventory.ssh.keys", "inventory.ssh.view", "timeline.view"}
	if got := storage.CoalescibleActions(); !reflect.DeepEqual(got, want) {
		t.Fatalf("CoalescibleActions = %v; want %v", got, want)
	}
}

func TestActivities_CoalesceWithinWindow(t *testing.T) {
	db := newTestDB(t)
	base := time.Date(2026, 3, 1, 10, 1, 0, 0, time.UTC)
	for i := range 12 {
		record(t, db, readEvent(base.Add(time.Duration(i)*20*time.Second)))
	}
	got := listAll(t, db)
	if len(got) != 1 {
		t.Fatalf("rows = %d; want 1 coalesced row", len(got))
	}
	row := got[0]
	if row.Count != 12 {
		t.Errorf("Count = %d; want 12", row.Count)
	}
	if !row.At.Equal(base) {
		t.Errorf("At (first) = %v; want %v", row.At, base)
	}
	if want := base.Add(220 * time.Second); !row.LastAt.Equal(want) {
		t.Errorf("LastAt = %v; want %v", row.LastAt, want)
	}
}

func TestActivities_CoalesceNewRowAfterWindow(t *testing.T) {
	db := newTestDB(t)
	base := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	record(t, db, readEvent(base))
	record(t, db, readEvent(base.Add(4*time.Minute)))
	// The window is measured from the row's first call, so a call
	// 5m+ after it opens a new row even though the previous call was
	// only a minute ago.
	record(t, db, readEvent(base.Add(storage.DefaultCoalesceWindow+time.Second)))
	got := listAll(t, db)
	if len(got) != 2 {
		t.Fatalf("rows = %d; want 2", len(got))
	}
	if got[0].Count != 1 || got[1].Count != 2 {
		t.Fatalf("counts newest-first = %d, %d; want 1, 2", got[0].Count, got[1].Count)
	}
}

func TestActivities_CoalesceKeyedByActorHostTarget(t *testing.T) {
	base := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	otherProject := "proj-2"
	cases := map[string]func(e *storage.Activity){
		"actor":      func(e *storage.Activity) { e.ActorUser = "bob" },
		"actor type": func(e *storage.Activity) { e.ActorType = storage.ActorTypeAPIToken },
		"token":      func(e *storage.Activity) { e.ActorTokenID = "tok-1" },
		"ip":         func(e *storage.Activity) { e.ActorIP = "10.0.0.2" },
		"host":       func(e *storage.Activity) { e.TargetID = "agent-2" },
		"target":     func(e *storage.Activity) { e.Meta = `{"path":"/var"}` },
		"label":      func(e *storage.Activity) { e.TargetLabel = "/var" },
		"project":    func(e *storage.Activity) { e.ProjectID = &otherProject },
		"action":     func(e *storage.Activity) { e.Action = "file.stat" },
		"session":    func(e *storage.Activity) { e.SessionID = "s-1" },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			db := newTestDB(t)
			record(t, db, readEvent(base))
			e := readEvent(base.Add(time.Second))
			mutate(e)
			record(t, db, e)
			if got := listAll(t, db); len(got) != 2 {
				t.Fatalf("rows = %d; want 2 separate rows", len(got))
			}
		})
	}
}

// nonCoalescibleActions is every action the server records outside the
// allow-list (grep of the Go sources at the time of #427), plus a few
// hypothetical ones to prove the default is deny.
var nonCoalescibleActions = []string{
	"activities.export",
	"agent.upgrade.bulk", "agent.upgrade.end", "agent.upgrade.start",
	"ca.init",
	"command.dispatch", "command.exec",
	"download.archive", "download.file",
	"enrollment_preset.create", "enrollment_preset.delete",
	"enrollment_preset.seed", "enrollment_preset.update",
	"file.chmod", "file.delete", "file.mkdir", "file.read", "file.rename",
	"host.approve", "host.archive", "host.reject", "host.restore",
	"install.issue", "install.revoke",
	"join_key.create", "join_key.revoke",
	"new_version.hide",
	"pat.issue", "pat.redeem", "pat.redeem_failed", "pat.revoke",
	"project.ai_summaries.disable", "project.ai_summaries.enable",
	"project.create", "project.delete", "project.log_forward_level.set",
	"project.member_add", "project.member_remove",
	"project_secret.create", "project_secret.revoke",
	"recording.delete", "recording.update",
	"resumable_job.cancel", "resumable_job.start",
	"resumable_schedule.create", "resumable_schedule.delete",
	"role.create", "role.delete", "role.update",
	"server.start", "server.stop",
	"session.end", "session.start",
	"settings.reset", "settings.set",
	"shell.close", "shell.open",
	"tunnel.create",
	"upload.file", "usage_statistics.set",
	"user.bootstrap", "user.create", "user.delete", "user.login",
	"user.login_blocked", "user.login_failed", "user.logout", "user.update",
	// Not real actions: unknown names must not coalesce either.
	"file.write", "file.list.recursive", "FILE.LIST", "",
}

func TestActivities_NonAllowListedNeverCoalesce(t *testing.T) {
	base := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	for _, action := range nonCoalescibleActions {
		if action == "" {
			continue // Record rejects an empty action outright.
		}
		t.Run(action, func(t *testing.T) {
			if storage.IsCoalescibleAction(action) {
				t.Fatalf("%q is on the allow-list", action)
			}
			db := newTestDB(t)
			for i := range 3 {
				e := readEvent(base.Add(time.Duration(i) * time.Second))
				e.Action = action
				record(t, db, e)
			}
			got := listAll(t, db)
			if len(got) != 3 {
				t.Fatalf("rows = %d; want 3 (one per call)", len(got))
			}
			for _, row := range got {
				if row.Count != 1 {
					t.Fatalf("row count = %d; want 1", row.Count)
				}
			}
		})
	}
}

// Denied and failed reads are security signal: never folded.
func TestActivities_FailedReadsNeverCoalesce(t *testing.T) {
	base := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	for _, outcome := range []string{storage.OutcomeDenied, storage.OutcomeError} {
		t.Run(outcome, func(t *testing.T) {
			db := newTestDB(t)
			for i := range 3 {
				e := readEvent(base.Add(time.Duration(i) * time.Second))
				e.Outcome = outcome
				record(t, db, e)
			}
			if got := listAll(t, db); len(got) != 3 {
				t.Fatalf("rows = %d; want 3", len(got))
			}
		})
	}
}

func TestActivities_CoalesceDisabledWithZeroWindow(t *testing.T) {
	db := newTestDB(t)
	base := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	for range 2 {
		coalesced, err := db.Activities().RecordWithin(context.Background(), readEvent(base), 0)
		if err != nil || coalesced {
			t.Fatalf("RecordWithin(0) = %v, %v; want false, nil", coalesced, err)
		}
	}
	if got := listAll(t, db); len(got) != 2 {
		t.Fatalf("rows = %d; want 2", len(got))
	}
}

// Concurrent identical reads must end as one row whose count is the
// number of calls: no twin rows, no lost increments. Uses a file DB so
// the pool really runs several connections at once.
func TestActivities_CoalesceConcurrent(t *testing.T) {
	db := newTestDBFile(t)
	base := time.Now().UTC()
	const workers, perWorker = 8, 10
	var wg sync.WaitGroup
	errs := make(chan error, workers*perWorker)
	for range workers {
		wg.Go(func() {
			for range perWorker {
				errs <- db.Activities().Record(context.Background(), readEvent(base))
			}
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("Record: %v", err)
		}
	}
	got := listAll(t, db)
	if len(got) != 1 {
		t.Fatalf("rows = %d; want 1", len(got))
	}
	if got[0].Count != workers*perWorker {
		t.Fatalf("Count = %d; want %d", got[0].Count, workers*perWorker)
	}
}

func TestActivities_SearchFTS(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	base := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	rows := []*storage.Activity{
		{At: base, Category: storage.CategoryCommand, Action: "command.exec", Meta: `{"command":"uname -a"}`},
		{At: base.Add(time.Second), Category: storage.CategoryFile, Action: "download.file", TargetLabel: "/etc/passwd"},
		{At: base.Add(2 * time.Second), Category: storage.CategoryAdmin, Action: "user.create", TargetLabel: "carol"},
		{At: base.Add(3 * time.Second), Category: storage.CategoryFile, Action: "upload.file", TargetLabel: "/srv/Café-menü_v2.txt"},
	}
	for _, r := range rows {
		record(t, db, r)
	}
	cases := []struct {
		q    string
		want []string // actions, newest first
	}{
		{"command", []string{"command.exec"}},      // action
		{"command.exec", []string{"command.exec"}}, // dotted action
		{"/etc/pass", []string{"download.file"}},   // target label, prefix
		{"passwd", []string{"download.file"}},      // target label term
		{"uname", []string{"command.exec"}},        // meta
		{"CAROL", []string{"user.create"}},         // case-insensitive
		{"user carol", []string{"user.create"}},    // terms are ANDed
		{"user passwd", nil},                       // ... across the row
		{`"quote" OR`, nil},                        // operators are literal text
		{"nomatch", nil},                           // no hit
		{"///", nil},                               // nothing searchable
		{"cafe", []string{"upload.file"}},          // accents folded (index side)
		{"MENÜ", []string{"upload.file"}},          // accents folded (query side)
		{"menu_v2", []string{"upload.file"}},       // punctuation splits tokens
		{"v2.tx", []string{"upload.file"}},         // phrase, last token a prefix
		{"txt.v2", nil},                            // phrase order matters
		{"caf.menu", nil},                          // only the last token is a prefix
		{"  ", []string{"upload.file", "user.create", "download.file", "command.exec"}}, // blank = no filter
	}
	for _, tc := range cases {
		got, _, err := db.Activities().List(ctx, storage.AllHosts(), storage.ActivityFilter{Search: tc.q})
		if err != nil {
			t.Fatalf("List(q=%q): %v", tc.q, err)
		}
		var actions []string
		for _, a := range got {
			actions = append(actions, a.Action)
		}
		if !reflect.DeepEqual(actions, tc.want) {
			t.Errorf("q=%q: got %v; want %v", tc.q, actions, tc.want)
		}
	}
}

// The FTS index follows inserts, updates and deletes via triggers.
func TestActivities_SearchFTSStaysInSync(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	search := func(q string) int {
		t.Helper()
		got, _, err := db.Activities().List(ctx, storage.AllHosts(), storage.ActivityFilter{Search: q})
		if err != nil {
			t.Fatalf("List(q=%q): %v", q, err)
		}
		return len(got)
	}
	record(t, db, &storage.Activity{Category: storage.CategoryFile, Action: "download.file", TargetLabel: "/srv/alpha.txt"})
	if n := search("alpha"); n != 1 {
		t.Fatalf("after insert: alpha hits = %d; want 1", n)
	}
	if _, err := db.ExecContext(ctx, `UPDATE activities SET target_label = '/srv/beta.txt', meta = '{"note":"gamma"}'`); err != nil {
		t.Fatalf("update: %v", err)
	}
	if n := search("alpha"); n != 0 {
		t.Fatalf("after update: alpha hits = %d; want 0", n)
	}
	if n := search("beta"); n != 1 {
		t.Fatalf("after update: beta hits = %d; want 1", n)
	}
	if n := search("gamma"); n != 1 {
		t.Fatalf("after update: gamma hits = %d; want 1", n)
	}
	// A coalesced read still finds the row once.
	record(t, db, readEvent(time.Now().UTC()))
	record(t, db, readEvent(time.Now().UTC()))
	if n := search("etc"); n != 1 {
		t.Fatalf("coalesced read: etc hits = %d; want 1", n)
	}
	if _, err := db.Activities().DeleteOlderThan(ctx, time.Now().Add(time.Hour)); err != nil {
		t.Fatalf("DeleteOlderThan: %v", err)
	}
	if n := search("beta"); n != 0 {
		t.Fatalf("after delete: beta hits = %d; want 0", n)
	}
	if storage.OnPostgres() {
		return // the search document is a column of the row: no index to leak
	}
	var idx int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM activities_fts WHERE activities_fts MATCH 'etc'`).Scan(&idx); err != nil {
		t.Fatalf("fts count: %v", err)
	}
	if idx != 0 {
		t.Fatalf("fts rows after delete = %d; want 0", idx)
	}
}

func TestActivities_CountCapped(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	// Bulk insert past the cap in one statement; Record would take
	// a while for 10k rows.
	now := `strftime('%Y-%m-%dT%H:%M:%fZ','now')`
	if storage.OnPostgres() {
		now = `now()`
	}
	if _, err := db.ExecContext(ctx, `
		WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < ?)
		INSERT INTO activities (at, actor_type, category, action, outcome, meta)
		SELECT `+now+`, 'system', 'command', 'command.exec', 'success', '{"n":"bulk"}' FROM n`,
		storage.ActivityCountCap+5); err != nil {
		t.Fatalf("bulk insert: %v", err)
	}
	record(t, db, &storage.Activity{Category: storage.CategoryAdmin, Action: "user.create", TargetLabel: "dave"})

	n, capped, err := db.Activities().Count(ctx, storage.AllHosts(), storage.ActivityFilter{})
	if err != nil {
		t.Fatalf("Count: %v", err)
	}
	if !capped || n != storage.ActivityCountCap {
		t.Fatalf("Count = %d, capped=%v; want %d, true", n, capped, storage.ActivityCountCap)
	}
	n, capped, err = db.Activities().Count(ctx, storage.AllHosts(), storage.ActivityFilter{Search: "bulk"})
	if err != nil || !capped || n != storage.ActivityCountCap {
		t.Fatalf("Count(q=bulk) = %d, %v, %v; want cap, true, nil", n, capped, err)
	}
	n, capped, err = db.Activities().Count(ctx, storage.AllHosts(), storage.ActivityFilter{Search: "dave"})
	if err != nil || capped || n != 1 {
		t.Fatalf("Count(q=dave) = %d, %v, %v; want 1, false, nil", n, capped, err)
	}
}

// The "latest open row for this key" lookup must be an index seek on
// the partial coalescing index, not a scan of the log.
func TestActivities_CoalesceLookupUsesIndex(t *testing.T) {
	storage.SkipOnPostgres(t, "EXPLAIN QUERY PLAN is SQLite's")
	db := newTestDB(t)
	rows, err := db.QueryContext(context.Background(), `
		EXPLAIN QUERY PLAN
		SELECT id FROM activities
		 WHERE coalesce_key = ? AND at >= ? AND at <= ?
		 ORDER BY at DESC LIMIT 1`, "k", time.Now(), time.Now())
	if err != nil {
		t.Fatalf("explain: %v", err)
	}
	defer func() { _ = rows.Close() }()
	var plan []string
	for rows.Next() {
		var id, parent, notused int
		var detail string
		if err := rows.Scan(&id, &parent, &notused, &detail); err != nil {
			t.Fatalf("scan: %v", err)
		}
		plan = append(plan, detail)
	}
	joined := strings.Join(plan, "; ")
	if !strings.Contains(joined, "idx_activities_coalesce") || strings.Contains(joined, "TEMP B-TREE") {
		t.Fatalf("plan = %s; want a seek on idx_activities_coalesce without a sort", joined)
	}
}
