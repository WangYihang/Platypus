package storage_test

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

func bigEnvPayload(n int) []byte {
	var b strings.Builder
	b.WriteString(`{"processes":[`)
	for i := range n {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, `{"pid":%d,"env":{"PATH":"/usr/local/bin:/usr/bin:/bin","HOME":"/root"}}`, i)
	}
	b.WriteString(`]}`)
	return []byte(b.String())
}

func TestEnvSnapshots_CompressesLargePayloads(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	admin := seedUser(t, db, "admin", user.RoleAdmin)
	proj := seedProject(t, db, "prod", "Production", admin)
	host := seedHostForInventoryTest(t, db, proj, "alpha")

	payload := bigEnvPayload(500)
	if err := db.EnvSnapshots().Save(ctx, &storage.EnvSnapshot{
		HostID: host.ID, ProjectID: proj.ID, CollectedAtUnix: 1, UpdatedAtUnix: 1, Payload: payload,
	}); err != nil {
		t.Fatal(err)
	}
	var (
		stored, encoding string
		raw              int64
	)
	if err := db.QueryRowContext(ctx, `SELECT payload, payload_encoding, raw_bytes FROM host_env_snapshots WHERE host_id = ?`,
		host.ID).Scan(&stored, &encoding, &raw); err != nil {
		t.Fatal(err)
	}
	if encoding != "gzip+base64" || raw != int64(len(payload)) {
		t.Fatalf("encoding=%q raw=%d", encoding, raw)
	}
	if len(stored) >= len(payload)/4 {
		t.Fatalf("stored %d bytes for a %d byte payload", len(stored), len(payload))
	}
	got, err := db.EnvSnapshots().Get(ctx, host.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got.Payload, payload) {
		t.Fatal("payload did not round-trip")
	}
	u, err := db.InventoryUsage(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if u.EnvSnapshots != 1 || u.EnvRawBytes != int64(len(payload)) || u.EnvStoredBytes != int64(len(stored)) {
		t.Fatalf("usage = %+v", u)
	}
}

func TestEnvSnapshots_SmallAndLegacyRowsReadable(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	admin := seedUser(t, db, "admin", user.RoleAdmin)
	proj := seedProject(t, db, "prod", "Production", admin)
	a := seedHostForInventoryTest(t, db, proj, "alpha")
	b := seedHostForInventoryTest(t, db, proj, "beta")

	// A row written before #465: plain payload, default columns.
	if _, err := db.ExecContext(ctx, `INSERT INTO host_env_snapshots (host_id, project_id, collected_at_unix, updated_at_unix, payload)
		VALUES (?, ?, 5, 5, ?)`, a.ID, proj.ID, `{"legacy":true}`); err != nil {
		t.Fatal(err)
	}
	got, err := db.EnvSnapshots().Get(ctx, a.ID)
	if err != nil || string(got.Payload) != `{"legacy":true}` {
		t.Fatalf("legacy row: %v %q", err, got.Payload)
	}
	// A row an older server rewrote in plain JSON after a newer one
	// had compressed it: the stale encoding must not hide the payload.
	if _, err := db.ExecContext(ctx, `INSERT INTO host_env_snapshots (host_id, project_id, collected_at_unix, updated_at_unix, payload, payload_encoding)
		VALUES (?, ?, 5, 5, ?, 'gzip+base64')`, b.ID, proj.ID, `{"rewritten":true}`); err != nil {
		t.Fatal(err)
	}
	got, err = db.EnvSnapshots().Get(ctx, b.ID)
	if err != nil || string(got.Payload) != `{"rewritten":true}` {
		t.Fatalf("rewritten row: %v %q", err, got.Payload)
	}
}

func TestEnvSnapshots_UnchangedContentOnlyTouches(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	admin := seedUser(t, db, "admin", user.RoleAdmin)
	proj := seedProject(t, db, "prod", "Production", admin)
	host := seedHostForInventoryTest(t, db, proj, "alpha")
	repo := db.EnvSnapshots()

	first := &storage.EnvSnapshot{HostID: host.ID, ProjectID: proj.ID, CollectedAtUnix: 10, UpdatedAtUnix: 10,
		Payload: []byte(`{"collected_at_unix":10,"v":1}`), ContentHash: "h1"}
	if err := repo.Save(ctx, first); err != nil || first.Unchanged {
		t.Fatalf("first save: %v unchanged=%v", err, first.Unchanged)
	}
	same := &storage.EnvSnapshot{HostID: host.ID, ProjectID: proj.ID, CollectedAtUnix: 20, UpdatedAtUnix: 21,
		Payload: []byte(`{"collected_at_unix":20,"v":1}`), ContentHash: "h1"}
	if err := repo.Save(ctx, same); err != nil || !same.Unchanged {
		t.Fatalf("same save: %v unchanged=%v", err, same.Unchanged)
	}
	got, _ := repo.Get(ctx, host.ID)
	if got.CollectedAtUnix != 20 || got.UpdatedAtUnix != 21 || string(got.Payload) != `{"collected_at_unix":10,"v":1}` {
		t.Fatalf("after touch: %+v %s", got, got.Payload)
	}
	changed := &storage.EnvSnapshot{HostID: host.ID, ProjectID: proj.ID, CollectedAtUnix: 30, UpdatedAtUnix: 30,
		Payload: []byte(`{"collected_at_unix":30,"v":2}`), ContentHash: "h2"}
	if err := repo.Save(ctx, changed); err != nil || changed.Unchanged {
		t.Fatalf("changed save: %v unchanged=%v", err, changed.Unchanged)
	}
	got, _ = repo.Get(ctx, host.ID)
	if got.ContentHash != "h2" || string(got.Payload) != `{"collected_at_unix":30,"v":2}` {
		t.Fatalf("after change: %+v %s", got, got.Payload)
	}
}

func seedHistory(t *testing.T, db *storage.DB, host *storage.Host, projectID string, n int, seenAt int64, offset int) {
	t.Helper()
	entries := make([]*storage.CommandHistoryEntry, 0, n)
	for i := range n {
		entries = append(entries, &storage.CommandHistoryEntry{
			Username: "root", Shell: "bash", SourcePath: "/root/.bash_history",
			EntryIndex: int64(offset + i), LineNo: int64(offset + i + 1), Command: fmt.Sprintf("echo %d", offset+i),
		})
	}
	if _, err := db.CommandHistory().UpsertEntries(context.Background(), host.ID, projectID, entries, seenAt); err != nil {
		t.Fatal(err)
	}
}

func historyCount(t *testing.T, db *storage.DB, hostID string) int {
	t.Helper()
	page, err := db.CommandHistory().List(context.Background(), hostID, storage.CommandHistoryFilter{Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	return page.Total
}

func TestCommandHistory_DeleteNotSeenSince(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	admin := seedUser(t, db, "admin", user.RoleAdmin)
	proj := seedProject(t, db, "prod", "Production", admin)
	host := seedHostForInventoryTest(t, db, proj, "alpha")
	seedHistory(t, db, host, proj.ID, 25, 100, 0)
	seedHistory(t, db, host, proj.ID, 5, 300, 100)

	// Batch smaller than the expired set: the loop must drain it.
	n, err := db.CommandHistory().DeleteNotSeenSince(ctx, 200, 7)
	if err != nil || n != 25 {
		t.Fatalf("deleted %d err=%v; want 25", n, err)
	}
	if got := historyCount(t, db, host.ID); got != 5 {
		t.Fatalf("left %d; want 5", got)
	}
	if n, _ := db.CommandHistory().DeleteNotSeenSince(ctx, 200, 7); n != 0 {
		t.Fatalf("second run deleted %d", n)
	}
}

func TestCommandHistory_TrimPerHost(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	admin := seedUser(t, db, "admin", user.RoleAdmin)
	proj := seedProject(t, db, "prod", "Production", admin)
	a := seedHostForInventoryTest(t, db, proj, "alpha")
	b := seedHostForInventoryTest(t, db, proj, "beta")
	seedHistory(t, db, a, proj.ID, 10, 100, 0)
	seedHistory(t, db, a, proj.ID, 10, 200, 10)
	seedHistory(t, db, b, proj.ID, 5, 100, 0)

	n, err := db.CommandHistory().TrimPerHost(ctx, 12)
	if err != nil || n != 8 {
		t.Fatalf("trimmed %d err=%v; want 8", n, err)
	}
	if got := historyCount(t, db, a.ID); got != 12 {
		t.Fatalf("alpha left %d; want 12", got)
	}
	if got := historyCount(t, db, b.ID); got != 5 {
		t.Fatalf("beta left %d; want 5", got)
	}
	// The newest entries survive.
	page, _ := db.CommandHistory().List(ctx, a.ID, storage.CommandHistoryFilter{Limit: 100})
	seen200 := 0
	for _, e := range page.Entries {
		if e.LastSeenAtUnix == 200 {
			seen200++
		}
	}
	if seen200 != 10 {
		t.Fatalf("recent entries kept = %d; want 10", seen200)
	}
}

// Two GC runs (e.g. a leader handover) racing must not fail or delete
// more than the limits say.
func TestCommandHistory_GCConcurrent(t *testing.T) {
	db := newTestDBFile(t)
	ctx := context.Background()
	admin := seedUser(t, db, "admin", user.RoleAdmin)
	proj := seedProject(t, db, "prod", "Production", admin)
	host := seedHostForInventoryTest(t, db, proj, "alpha")
	seedHistory(t, db, host, proj.ID, 40, 100, 0)
	seedHistory(t, db, host, proj.ID, 40, 300, 40)

	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := db.CommandHistory().DeleteNotSeenSince(ctx, 200, 10); err != nil {
				errs <- err
			}
			if _, err := db.CommandHistory().TrimPerHost(ctx, 30); err != nil {
				errs <- err
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Errorf("concurrent gc: %v", err)
	}
	if got := historyCount(t, db, host.ID); got != 30 {
		t.Fatalf("left %d; want 30", got)
	}
}
