package storage_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

func seedHostForInventoryTest(t *testing.T, db *storage.DB, proj *storage.Project, name string) *storage.Host {
	t.Helper()
	host, err := db.Hosts().Upsert(context.Background(), &storage.HostIdentity{
		ProjectID:   proj.ID,
		MachineID:   "m-" + name,
		Fingerprint: "fp-" + name,
		Hostname:    name,
		OS:          "linux",
		SeenAt:      time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("seed host %s: %v", name, err)
	}
	return host
}

func TestEnvSnapshots_SaveGetAndReplace(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	admin := seedUser(t, db, "admin", user.RoleAdmin)
	proj := seedProject(t, db, "prod", "Production", admin)
	host := seedHostForInventoryTest(t, db, proj, "alpha")

	if _, err := db.EnvSnapshots().Get(ctx, host.ID); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("Get before save: err=%v; want ErrNotFound", err)
	}

	if err := db.EnvSnapshots().Save(ctx, &storage.EnvSnapshot{
		HostID: host.ID, ProjectID: proj.ID,
		CollectedAtUnix: 100, UpdatedAtUnix: 100,
		Payload: []byte(`{"processes":[{"pid":1}]}`),
	}); err != nil {
		t.Fatalf("Save#1: %v", err)
	}
	// Replace the same host: still one row, latest payload wins.
	if err := db.EnvSnapshots().Save(ctx, &storage.EnvSnapshot{
		HostID: host.ID, ProjectID: proj.ID,
		CollectedAtUnix: 200, UpdatedAtUnix: 210,
		Payload: []byte(`{"processes":[{"pid":2}]}`),
	}); err != nil {
		t.Fatalf("Save#2: %v", err)
	}
	got, err := db.EnvSnapshots().Get(ctx, host.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.CollectedAtUnix != 200 || got.UpdatedAtUnix != 210 {
		t.Fatalf("timestamps = %d/%d; want 200/210", got.CollectedAtUnix, got.UpdatedAtUnix)
	}
	if string(got.Payload) != `{"processes":[{"pid":2}]}` {
		t.Fatalf("payload = %s; want replaced snapshot", got.Payload)
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM host_env_snapshots WHERE host_id = ?`, host.ID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("rows = %d; want 1", count)
	}
}

func TestEnvSnapshots_CascadeOnHostDelete(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	admin := seedUser(t, db, "admin", user.RoleAdmin)
	proj := seedProject(t, db, "prod", "Production", admin)
	host := seedHostForInventoryTest(t, db, proj, "alpha")
	if err := db.EnvSnapshots().Save(ctx, &storage.EnvSnapshot{
		HostID: host.ID, ProjectID: proj.ID,
		CollectedAtUnix: 1, UpdatedAtUnix: 1, Payload: []byte(`{}`),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`DELETE FROM hosts WHERE id = ?`, host.ID); err != nil {
		t.Fatalf("delete host: %v", err)
	}
	if _, err := db.EnvSnapshots().Get(ctx, host.ID); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("snapshot survived host delete: err=%v", err)
	}
}

func TestCommandHistory_UpsertDedupesAndRecordsNewEntries(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	admin := seedUser(t, db, "admin", user.RoleAdmin)
	proj := seedProject(t, db, "prod", "Production", admin)
	host := seedHostForInventoryTest(t, db, proj, "alpha")

	entries := []*storage.CommandHistoryEntry{
		{Username: "alice", Shell: "zsh", SourcePath: "/home/alice/.zsh_history",
			EntryIndex: 0, LineNo: 1, OccurredAtUnix: 1700000000, Command: "ls -la"},
		{Username: "alice", Shell: "zsh", SourcePath: "/home/alice/.zsh_history",
			EntryIndex: 1, LineNo: 2, OccurredAtUnix: 1700000010, Command: "export TOKEN=secret"},
	}
	n, err := db.CommandHistory().UpsertEntries(ctx, host.ID, proj.ID, entries, 500)
	if err != nil || n != 2 {
		t.Fatalf("Upsert#1: n=%d err=%v", n, err)
	}
	// Re-scanning the same entries must not duplicate them, only advance
	// last_seen_at_unix.
	if _, err := db.CommandHistory().UpsertEntries(ctx, host.ID, proj.ID, entries, 600); err != nil {
		t.Fatalf("Upsert#2: %v", err)
	}
	// A new line appended to the history file becomes a new row.
	entries = append(entries, &storage.CommandHistoryEntry{
		Username: "alice", Shell: "zsh", SourcePath: "/home/alice/.zsh_history",
		EntryIndex: 2, LineNo: 3, OccurredAtUnix: 1700000020, Command: "pwd",
	})
	if _, err := db.CommandHistory().UpsertEntries(ctx, host.ID, proj.ID, entries, 700); err != nil {
		t.Fatalf("Upsert#3: %v", err)
	}
	page, err := db.CommandHistory().List(ctx, host.ID, storage.CommandHistoryFilter{Limit: 50})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if page.Total != 3 || len(page.Entries) != 3 {
		t.Fatalf("total=%d entries=%d; want 3", page.Total, len(page.Entries))
	}
	// Newest timestamp first.
	if page.Entries[0].Command != "pwd" || page.Entries[0].LastSeenAtUnix != 700 {
		t.Fatalf("first entry = %+v; want pwd seen at 700", page.Entries[0])
	}
	// The earlier entries keep first_seen 500 and got last_seen 700.
	last := page.Entries[2]
	if last.FirstSeenAtUnix != 500 || last.LastSeenAtUnix != 700 {
		t.Fatalf("first_seen/last_seen = %d/%d; want 500/700", last.FirstSeenAtUnix, last.LastSeenAtUnix)
	}
}

func TestCommandHistory_ListFiltersAndPaging(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	admin := seedUser(t, db, "admin", user.RoleAdmin)
	proj := seedProject(t, db, "prod", "Production", admin)
	host := seedHostForInventoryTest(t, db, proj, "alpha")
	other := seedHostForInventoryTest(t, db, proj, "beta")

	entries := []*storage.CommandHistoryEntry{
		{Username: "alice", Shell: "bash", SourcePath: "/home/alice/.bash_history",
			EntryIndex: 0, Command: "curl https://example.com/100%_done"},
		{Username: "alice", Shell: "zsh", SourcePath: "/home/alice/.zsh_history",
			EntryIndex: 0, Command: "kubectl get pods"},
		{Username: "root", Shell: "bash", SourcePath: "/root/.bash_history",
			EntryIndex: 0, Command: "systemctl status nginx"},
	}
	if _, err := db.CommandHistory().UpsertEntries(ctx, host.ID, proj.ID, entries, 100); err != nil {
		t.Fatal(err)
	}
	if _, err := db.CommandHistory().UpsertEntries(ctx, other.ID, proj.ID, []*storage.CommandHistoryEntry{{
		Username: "alice", Shell: "bash", SourcePath: "/home/alice/.bash_history",
		EntryIndex: 0, Command: "other-host-command",
	}}, 100); err != nil {
		t.Fatal(err)
	}

	byUser, err := db.CommandHistory().List(ctx, host.ID, storage.CommandHistoryFilter{User: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	if byUser.Total != 2 {
		t.Fatalf("user=alice total = %d; want 2", byUser.Total)
	}
	byShell, err := db.CommandHistory().List(ctx, host.ID, storage.CommandHistoryFilter{Shell: "bash"})
	if err != nil {
		t.Fatal(err)
	}
	if byShell.Total != 2 {
		t.Fatalf("shell=bash total = %d; want 2", byShell.Total)
	}
	// LIKE wildcards in the search string are treated literally.
	q, err := db.CommandHistory().List(ctx, host.ID, storage.CommandHistoryFilter{Query: "100%_"})
	if err != nil {
		t.Fatal(err)
	}
	if q.Total != 1 || q.Entries[0].Command != "curl https://example.com/100%_done" {
		t.Fatalf("literal wildcard search = %+v", q.Entries)
	}
	page1, err := db.CommandHistory().List(ctx, host.ID, storage.CommandHistoryFilter{Limit: 2})
	if err != nil {
		t.Fatal(err)
	}
	page2, err := db.CommandHistory().List(ctx, host.ID, storage.CommandHistoryFilter{Limit: 2, Offset: 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(page1.Entries) != 2 || len(page2.Entries) != 1 || page1.Total != 3 {
		t.Fatalf("paging = %d + %d total %d; want 2 + 1 total 3",
			len(page1.Entries), len(page2.Entries), page1.Total)
	}
}
