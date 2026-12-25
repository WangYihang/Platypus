package storage_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
)

// TestActivities_RecordAndList covers the happy path: every inserted row
// comes back on a broad list, newest first.
func TestActivities_RecordAndList(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	pid := "proj-1"

	now := time.Now().UTC()
	rows := []*storage.Activity{
		{At: now.Add(-3 * time.Second), ProjectID: &pid, Category: storage.CategoryFile, Action: "file.read", ActorUser: "alice", Outcome: storage.OutcomeSuccess, TargetLabel: "/etc/passwd"},
		{At: now.Add(-2 * time.Second), ProjectID: &pid, Category: storage.CategoryCommand, Action: "command.exec", ActorUser: "alice", Outcome: storage.OutcomeSuccess, TargetLabel: "ls -la"},
		{At: now.Add(-1 * time.Second), ProjectID: &pid, Category: storage.CategoryTunnel, Action: "tunnel.create", ActorUser: "bob", Outcome: storage.OutcomeError, Error: "boom"},
	}
	for _, r := range rows {
		if err := db.Activities().Record(ctx, r); err != nil {
			t.Fatalf("Record: %v", err)
		}
	}

	got, cursor, err := db.Activities().List(ctx, storage.AllHosts(), storage.ActivityFilter{ProjectID: &pid})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if cursor != "" {
		t.Fatalf("cursor should be empty on single page, got %q", cursor)
	}
	if len(got) != len(rows) {
		t.Fatalf("rows = %d; want %d", len(got), len(rows))
	}
	// Newest-first: tunnel.create was last inserted, so it comes first.
	if got[0].Action != "tunnel.create" {
		t.Fatalf("first = %q; want tunnel.create", got[0].Action)
	}
}

// Keyset pagination should neither double-return rows nor drop any.
func TestActivities_Cursor_ConsistencyAcrossPages(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	pid := "proj-1"

	now := time.Now().UTC()
	const total = 25
	for i := range total {
		if err := db.Activities().Record(ctx, &storage.Activity{
			At:        now.Add(time.Duration(i) * time.Millisecond),
			ProjectID: &pid,
			Category:  storage.CategoryCommand,
			Action:    "command.exec",
			Outcome:   storage.OutcomeSuccess,
		}); err != nil {
			t.Fatalf("Record: %v", err)
		}
	}

	seen := map[int64]bool{}
	f := storage.ActivityFilter{ProjectID: &pid, Limit: 7}
	pages := 0
	for {
		page, cursor, err := db.Activities().List(ctx, storage.AllHosts(), f)
		if err != nil {
			t.Fatalf("List page %d: %v", pages, err)
		}
		for _, a := range page {
			if seen[a.ID] {
				t.Fatalf("duplicate id %d across pages", a.ID)
			}
			seen[a.ID] = true
		}
		pages++
		if cursor == "" {
			break
		}
		f.Cursor = cursor
		if pages > 10 {
			t.Fatalf("too many pages; bailing")
		}
	}
	if len(seen) != total {
		t.Fatalf("saw %d unique rows; want %d", len(seen), total)
	}
}

// Category + actor + outcome filters combine with AND semantics.
func TestActivities_Filter_Combinations(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	pid := "proj-1"
	pid2 := "proj-2"

	type row struct {
		project  string
		actor    string
		action   string
		category string
		outcome  string
	}
	inserts := []row{
		{pid, "alice", "command.exec", storage.CategoryCommand, storage.OutcomeSuccess},
		{pid, "alice", "file.read", storage.CategoryFile, storage.OutcomeSuccess},
		{pid, "bob", "command.exec", storage.CategoryCommand, storage.OutcomeError},
		{pid, "bob", "tunnel.create", storage.CategoryTunnel, storage.OutcomeDenied},
		{pid2, "alice", "command.exec", storage.CategoryCommand, storage.OutcomeSuccess},
	}
	for _, r := range inserts {
		proj := r.project
		if err := db.Activities().Record(ctx, &storage.Activity{
			ProjectID: &proj,
			Category:  r.category,
			Action:    r.action,
			ActorUser: r.actor,
			Outcome:   r.outcome,
		}); err != nil {
			t.Fatalf("Record: %v", err)
		}
	}

	// Project + actor filter.
	got, _, _ := db.Activities().List(ctx, storage.AllHosts(), storage.ActivityFilter{
		ProjectID: &pid,
		ActorUser: "alice",
	})
	if len(got) != 2 {
		t.Fatalf("alice in proj-1: got %d; want 2", len(got))
	}

	// Category filter.
	got, _, _ = db.Activities().List(ctx, storage.AllHosts(), storage.ActivityFilter{
		ProjectID:  &pid,
		Categories: []string{storage.CategoryCommand},
	})
	if len(got) != 2 {
		t.Fatalf("commands in proj-1: got %d; want 2", len(got))
	}

	// Outcome filter.
	got, _, _ = db.Activities().List(ctx, storage.AllHosts(), storage.ActivityFilter{
		ProjectID: &pid,
		Outcome:   storage.OutcomeError,
	})
	if len(got) != 1 || got[0].ActorUser != "bob" {
		t.Fatalf("errors in proj-1: got %+v", got)
	}

	// Token filter.
	if err := db.Activities().Record(ctx, &storage.Activity{
		ProjectID: &pid2, Category: storage.CategoryFile, Action: "file.read", ActorUser: "alice", ActorTokenID: "pat_1",
	}); err != nil {
		t.Fatalf("Record with token: %v", err)
	}
	got, _, _ = db.Activities().List(ctx, storage.AllHosts(), storage.ActivityFilter{ProjectID: &pid2, ActorTokenID: "pat_1"})
	if len(got) != 1 || got[0].ActorTokenID != "pat_1" {
		t.Fatalf("rows of pat_1: got %+v", got)
	}

	// include_global=false does not leak proj-2 rows.
	got, _, _ = db.Activities().List(ctx, storage.AllHosts(), storage.ActivityFilter{ProjectID: &pid})
	if len(got) != 4 {
		t.Fatalf("project-1 rows: got %d; want 4", len(got))
	}

	// Global-only (ProjectID=&""): only rows with NULL project_id match.
	empty := ""
	got, _, _ = db.Activities().List(ctx, storage.AllHosts(), storage.ActivityFilter{ProjectID: &empty})
	if len(got) != 0 {
		t.Fatalf("global rows: got %d; want 0", len(got))
	}

	// IncludeGlobal=true merges NULL rows with project rows. Insert a
	// true global event and confirm it surfaces when requested, stays
	// hidden otherwise.
	if err := db.Activities().Record(ctx, &storage.Activity{
		ProjectID: nil,
		Category:  storage.CategoryAuth,
		Action:    "user.login",
		ActorUser: "alice",
	}); err != nil {
		t.Fatalf("Record global: %v", err)
	}
	got, _, _ = db.Activities().List(ctx, storage.AllHosts(), storage.ActivityFilter{ProjectID: &pid, IncludeGlobal: true})
	if len(got) != 5 {
		t.Fatalf("proj-1+global rows: got %d; want 5", len(got))
	}
	got, _, _ = db.Activities().List(ctx, storage.AllHosts(), storage.ActivityFilter{ProjectID: &pid})
	if len(got) != 4 {
		t.Fatalf("proj-1 alone (after adding a global): got %d; want 4", len(got))
	}

	// GlobalActor narrows the merged NULL rows to one actor's; the
	// project's rows are all kept. Count agrees with List.
	for actor, want := range map[string]int{"alice": 5, "bob": 4} {
		f := storage.ActivityFilter{ProjectID: &pid, IncludeGlobal: true, GlobalActor: actor}
		got, _, _ = db.Activities().List(ctx, storage.AllHosts(), f)
		n, _, err := db.Activities().Count(ctx, storage.AllHosts(), f)
		if err != nil || len(got) != want || n != int64(want) {
			t.Fatalf("proj-1 + %s's global rows: got %d (count %d, %v); want %d", actor, len(got), n, err, want)
		}
	}
}

// Filter by one type of actor and by several, over rows of users, agents and
// the server.
func TestActivities_Filter_ActorTypes(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	pid := "proj-1"

	rows := []struct {
		actor     string
		actorType string
		action    string
	}{
		{"alice", storage.ActorTypeUser, "file.delete"},
		{"alice", storage.ActorTypeUser, "command.exec"},
		{"agent-1", storage.ActorTypeAgent, "session.start"},
		{"agent-1", storage.ActorTypeAgent, "session.end"},
		{"", storage.ActorTypeSystem, "server.start"},
		{"token-1", storage.ActorTypeAPIToken, "command.exec"},
	}
	for _, r := range rows {
		proj := pid
		if err := db.Activities().Record(ctx, &storage.Activity{
			ProjectID: &proj,
			ActorUser: r.actor,
			ActorType: r.actorType,
			Category:  storage.CategoryCommand,
			Action:    r.action,
		}); err != nil {
			t.Fatalf("Record: %v", err)
		}
	}

	got, _, _ := db.Activities().List(ctx, storage.AllHosts(), storage.ActivityFilter{
		ProjectID:  &pid,
		ActorTypes: []string{storage.ActorTypeAgent},
	})
	if len(got) != 2 {
		t.Fatalf("agent-only: got %d; want 2", len(got))
	}

	// "Human" union: user + api_token. Lets the UI's source=human
	// alias map cleanly to one query.
	got, _, _ = db.Activities().List(ctx, storage.AllHosts(), storage.ActivityFilter{
		ProjectID:  &pid,
		ActorTypes: []string{storage.ActorTypeUser, storage.ActorTypeAPIToken},
	})
	if len(got) != 3 {
		t.Fatalf("human union: got %d; want 3", len(got))
	}

	// Count must apply the same predicate so include_total matches
	// the listing.
	n, _, err := db.Activities().Count(ctx, storage.AllHosts(), storage.ActivityFilter{
		ProjectID:  &pid,
		ActorTypes: []string{storage.ActorTypeSystem},
	})
	if err != nil {
		t.Fatalf("Count: %v", err)
	}
	if n != 1 {
		t.Fatalf("system count: got %d; want 1", n)
	}
}

// Time range filter enforces [From, To] inclusively.
func TestActivities_TimeRange(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	pid := "proj-1"

	base := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	for i := range 5 {
		if err := db.Activities().Record(ctx, &storage.Activity{
			At:        base.Add(time.Duration(i) * time.Hour),
			ProjectID: &pid,
			Category:  storage.CategoryCommand,
			Action:    "command.exec",
			Outcome:   storage.OutcomeSuccess,
		}); err != nil {
			t.Fatalf("Record: %v", err)
		}
	}

	got, _, _ := db.Activities().List(ctx, storage.AllHosts(), storage.ActivityFilter{
		ProjectID: &pid,
		From:      base.Add(1 * time.Hour),
		To:        base.Add(3 * time.Hour),
	})
	if len(got) != 3 {
		t.Fatalf("time-bounded: got %d; want 3", len(got))
	}
}

// Outcome validation lives in the schema's CHECK constraint — inserting a
// bogus value must fail.
func TestActivities_RejectsInvalidOutcome(t *testing.T) {
	db := newTestDB(t)
	err := db.Activities().Record(context.Background(), &storage.Activity{
		Category: storage.CategoryCommand,
		Action:   "command.exec",
		Outcome:  "maybe",
	})
	if err == nil {
		t.Fatal("expected CHECK constraint error on outcome=maybe; got nil")
	}
}

// Count mirrors the List filter logic without pagination.
func TestActivities_Count(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	pid := "proj-1"

	for range 7 {
		_ = db.Activities().Record(ctx, &storage.Activity{
			ProjectID: &pid,
			Category:  storage.CategoryFile,
			Action:    "file.read",
			Outcome:   storage.OutcomeSuccess,
		})
	}
	n, _, err := db.Activities().Count(ctx, storage.AllHosts(), storage.ActivityFilter{ProjectID: &pid})
	if err != nil {
		t.Fatalf("Count: %v", err)
	}
	if n != 7 {
		t.Fatalf("Count = %d; want 7", n)
	}
}

// Text from outside can hold what PostgreSQL refuses. The row is kept, the same
// on both databases.
func TestActivities_KeepAnyText(t *testing.T) {
	db := newTestDB(t)
	ctx := t.Context()
	const odd, want = "a\x00b\xffc", "a\uFFFDb\uFFFDc"
	pid := odd
	a := &storage.Activity{
		ProjectID: &pid, ActorUser: odd, ActorIP: odd, ActorUA: odd, ActorTokenID: odd, Category: storage.CategoryAuth, Action: "x.y",
		TargetType: odd, TargetID: odd, TargetLabel: odd, Error: odd, RequestID: odd, SessionID: odd, Meta: odd,
	}
	if err := db.Activities().Record(ctx, a); err != nil {
		t.Fatal(err)
	}
	check := func() {
		t.Helper()
		rows, _, err := db.Activities().List(ctx, storage.AllHosts(), storage.ActivityFilter{})
		if err != nil || len(rows) != 1 {
			t.Fatalf("%d rows, %v", len(rows), err)
		}
		r := rows[0]
		for i, got := range []string{
			*r.ProjectID, r.ActorUser, r.ActorIP, r.ActorUA, r.ActorTokenID, r.TargetType, r.TargetID, r.TargetLabel,
			r.Error, r.RequestID, r.SessionID, r.Meta,
		} {
			if got != want {
				t.Errorf("text %d is %q, want %q", i, got, want)
			}
		}
	}
	check()
	if pid != odd {
		t.Error("changed the project id of the caller")
	}
	if err := db.Activities().Complete(ctx, a.ID, storage.OutcomeSuccess, odd, time.Second); err != nil {
		t.Fatal(err)
	}
	check()
}

// An id from outside can be longer than an index of PostgreSQL takes. The row is
// kept with its start. So is one with a long header.
func TestActivities_KeepLongIDs(t *testing.T) {
	db := newTestDB(t)
	raw := make([]byte, 4000) // random: PostgreSQL compresses other text
	_, _ = rand.Read(raw)
	long := hex.EncodeToString(raw)
	pid := long
	if err := db.Activities().Record(t.Context(), &storage.Activity{
		ProjectID: &pid, ActorUser: long, Category: storage.CategoryAuth, Action: "x.y", TargetType: long, TargetID: long, SessionID: long,
		ActorUA: long, RequestID: long,
	}); err != nil {
		t.Fatal(err)
	}
	rows, _, err := db.Activities().List(t.Context(), storage.AllHosts(), storage.ActivityFilter{})
	if err != nil || len(rows) != 1 {
		t.Fatalf("%d rows, %v", len(rows), err)
	}
	r := rows[0]
	for i, got := range []string{*r.ProjectID, r.ActorUser, r.TargetType, r.TargetID, r.SessionID, r.ActorUA, r.RequestID} {
		if got == "" || len(got) > 1024 || !strings.HasPrefix(long, got) {
			t.Errorf("id %d is %q", i, got)
		}
	}
}

// A row is kept whole however long its texts are. The search finds the start.
func TestActivities_KeepLongTexts(t *testing.T) {
	db := newTestDB(t)
	raw := make([]byte, 1<<19)
	_, _ = rand.Read(raw)
	var words strings.Builder
	words.WriteString("needle")
	for i := 0; i+4 <= len(raw); i += 4 {
		words.WriteString(" " + hex.EncodeToString(raw[i:i+4]))
	}
	long := words.String()
	if err := db.Activities().Record(t.Context(), &storage.Activity{Category: storage.CategoryAuth, Action: "x.y", TargetLabel: long, Meta: long}); err != nil {
		t.Fatal(err)
	}
	rows, _, err := db.Activities().List(t.Context(), storage.AllHosts(), storage.ActivityFilter{Search: "needle"})
	if err != nil || len(rows) != 1 || rows[0].TargetLabel != long || rows[0].Meta != long {
		t.Fatalf("%d rows, %v", len(rows), err)
	}
}
