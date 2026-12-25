package storage_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
)

func TestHostAudits(t *testing.T) {
	db := storagetest.OpenDB(t)
	ctx := context.Background()
	h := storagetest.SeedFleet(t, db, 1, 1).Hosts[0][0]
	repo, other := db.HostAudits(storage.InventoryKindCredentialFiles), db.HostAudits("another_kind")
	items := []*storage.AuditItem{
		{Type: "cloud", User: "ann", Name: "/home/ann/.aws/credentials", Item: map[string]int{"mode": 420},
			Flags: []storage.AuditFlag{{Flag: "readable_by_everyone", Severity: "high"}, {Flag: "owned_by_other", Severity: "high"}}},
		{Type: "git", User: "bob", Name: "/home/bob/.netrc", Item: struct{}{}},
		{Type: "tls_key", Name: "/etc/ssl/private/a_b.key", Item: struct{}{}},
	}
	finding := func(id string) []*storage.AuditFinding {
		return []*storage.AuditFinding{{Confidence: "high",
			FindingID: id, CheckID: id, Category: "c", Severity: "high", Title: "t", Evidence: "e"}}
	}
	save := func(r *storage.HostAuditsRepo, hash string, at int64, items []*storage.AuditItem, findings []*storage.AuditFinding) *storage.HostSnapshot {
		t.Helper()
		snap := &storage.HostSnapshot{HostID: h.ID, ProjectID: h.ProjectID, CollectedAtUnix: at, UpdatedAtUnix: at, Payload: []byte(`{"at":` + hash + `}`), ContentHash: hash}
		if err := r.Save(ctx, snap, items, findings); err != nil {
			t.Fatal(err)
		}
		return snap
	}
	if _, err := repo.Get(ctx, h.ID); !errors.Is(err, storage.ErrNotFound) {
		t.Errorf("before the first collection: %v", err)
	}
	// The same hash in both: one kind is not taken for the other.
	save(repo, "1", 5, items, finding("credential_files.x"))
	if snap := save(other, "1", 6, items[:1], finding("another.x")); snap.Unchanged {
		t.Error("the snapshot of another kind was taken for this one")
	}

	list := func(f storage.AuditItemFilter) (out []string) {
		t.Helper()
		f.HostID = h.ID
		for cursor := ""; ; {
			page, next, total, err := repo.List(ctx, f, storage.PageOpts{Limit: 1, Cursor: cursor})
			if err != nil {
				t.Fatal(err)
			}
			for _, it := range page {
				out = append(out, it.Type)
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
		f    storage.AuditItemFilter
		want []string
	}{
		"all":            {storage.AuditItemFilter{}, []string{"cloud", "git", "tls_key"}},
		"types":          {storage.AuditItemFilter{Types: []string{"git", "cloud"}}, []string{"cloud", "git"}},
		"user":           {storage.AuditItemFilter{User: "bob"}, []string{"git"}},
		"flagged":        {storage.AuditItemFilter{Flagged: true}, []string{"cloud"}},
		"flag":           {storage.AuditItemFilter{Flag: "owned_by_other"}, []string{"cloud"}},
		"part of a flag": {storage.AuditItemFilter{Flag: "owned"}, nil},
		"name":           {storage.AuditItemFilter{Query: "A_B.KEY"}, []string{"tls_key"}},
		"user by text":   {storage.AuditItemFilter{Query: "ann"}, []string{"cloud"}},
	} {
		if got := list(c.f); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v; want %v", name, got, c.want)
		}
	}
	page, _, _, err := repo.List(ctx, storage.AuditItemFilter{HostID: h.ID}, storage.PageOpts{})
	if err != nil || string(page[0].Item.(json.RawMessage)) != `{"mode":420}` || page[0].User != "ann" || page[1].Seq != 1 {
		t.Errorf("page = %+v, %v", page, err)
	}

	if u, err := db.InventoryUsage(ctx); err != nil || u.AuditItems[storage.InventoryKindCredentialFiles].Rows != 3 || u.AuditItems[storage.InventoryKindCredentialFiles].Bytes == 0 {
		t.Errorf("usage = %+v, %v", u, err)
	}
	if times, err := db.InventoryTimes(ctx, h.ID); err != nil || times[storage.InventoryKindCredentialFiles] != 5 || times["another_kind"] != 6 {
		t.Errorf("times = %v, %v", times, err)
	}
	if snap := save(repo, "1", 7, nil, nil); !snap.Unchanged || len(list(storage.AuditItemFilter{})) != 3 {
		t.Error("unchanged: rows rewritten")
	}
	if snap, err := repo.Get(ctx, h.ID); err != nil || snap.CollectedAtUnix != 7 || string(snap.Payload) != `{"at":1}` {
		t.Errorf("snapshot = %+v, %v", snap, err)
	}
	if save(repo, "2", 8, items[:1], finding("credential_files.x")); len(list(storage.AuditItemFilter{})) != 1 {
		t.Error("changed: rows kept")
	}
	// The other kind keeps what it has.
	if _, _, total, err := other.List(ctx, storage.AuditItemFilter{HostID: h.ID}, storage.PageOpts{}); err != nil || total != 1 {
		t.Errorf("other kind: %d, %v", total, err)
	}
	if found, err := other.Findings(ctx, h.ID); err != nil || len(found) != 1 || found[0].CheckID != "another.x" {
		t.Errorf("other kind: %v, %v", found, err)
	}

	// The findings are among the project's while the policy collects the
	// kind; a kind without a switch has none there.
	for _, skip := range []bool{false, true} {
		if err := db.InventoryPolicies().Put(ctx, &storage.InventoryPolicy{ProjectID: h.ProjectID, UpdatedAtUnix: 1, Mode: storage.InventoryModeFull, Skip: map[string]bool{storage.InventoryKindCredentialFiles: skip}}); err != nil {
			t.Fatal(err)
		}
		found, _, err := db.SecurityScans().ListFindings(ctx, storage.AllHosts(), h.ProjectID, storage.ListFindingsFilter{})
		if err != nil || (len(found) == 1) == skip {
			t.Errorf("switched off %v: %d findings, %v", skip, len(found), err)
		}
	}
	// Those about health are not, nor in any count of them.
	health := db.HostAudits(storage.InventoryKindHardware)
	save(health, "1", 9, nil, finding("hardware.x"))
	if err := db.InventoryPolicies().Delete(ctx, h.ProjectID, ""); err != nil {
		t.Fatal(err)
	}
	scans := db.SecurityScans()
	found, _, err := scans.ListFindings(ctx, storage.AllHosts(), h.ProjectID, storage.ListFindingsFilter{})
	if err != nil || len(found) != 1 || found[0].CheckID != "credential_files.x" {
		t.Errorf("project: %+v, %v", found, err)
	}
	if n, _, err := scans.CountFindings(ctx, storage.AllHosts(), h.ProjectID, storage.ListFindingsFilter{}); err != nil || n != 1 {
		t.Errorf("count = %d, %v", n, err)
	}
	if sums, err := scans.LatestSummariesForProject(ctx, h.ProjectID); err != nil || sums[h.ID].Counts.High != 1 {
		t.Errorf("host counts = %+v, %v", sums, err)
	}
	if sum, err := scans.Summary(ctx, storage.AllHosts(), h.ProjectID); err != nil || len(sum.Categories) != 1 {
		t.Errorf("summary = %+v, %v", sum, err)
	}
	if own, err := scans.InventoryForHost(ctx, storage.AllHosts(), h.ID); err != nil || len(own.Findings) != 1 {
		t.Errorf("host: %+v, %v", own, err)
	}
	if found, err := health.Findings(ctx, h.ID); err != nil || len(found) != 1 {
		t.Errorf("its own: %v, %v", found, err)
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM hosts WHERE id = ?`, h.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Get(ctx, h.ID); !errors.Is(err, storage.ErrNotFound) {
		t.Errorf("host deleted: %v", err)
	}
}

// Many at once that each add to what is stored: none works from a state that
// another one replaces. On PostgreSQL the lock is taken as BEGIN runs
// (pgdriver.go), so before the read, also when there is no row yet.
func TestHostAuditsRebuildAtOnce(t *testing.T) {
	db := storagetest.OpenDB(t)
	h := storagetest.SeedFleet(t, db, 1, 1).Hosts[0][0]
	repo := db.HostAudits(storage.InventoryKindPackageAudit)
	const writers = 8
	errs := make(chan error, writers)
	start := make(chan struct{})
	for i := range writers {
		go func() {
			<-start
			errs <- repo.Rebuild(context.Background(), h.ID, []string{"a"}, func(old *storage.HostSnapshot, items []*storage.AuditItem) (*storage.AuditSave, error) {
				if (old == nil) != (len(items) == 0) {
					t.Errorf("%d items, snapshot %v", len(items), old)
				}
				time.Sleep(20 * time.Millisecond) // time for another to read
				items = append(items, &storage.AuditItem{Type: "a", Name: strconv.Itoa(i), Item: struct{}{}})
				return &storage.AuditSave{Items: items, Snapshot: &storage.HostSnapshot{
					HostID: h.ID, ProjectID: h.ProjectID, CollectedAtUnix: 1, UpdatedAtUnix: 1, Payload: []byte(`{}`), ContentHash: strconv.Itoa(len(items)),
				}}, nil
			})
		}()
	}
	close(start)
	for range writers {
		if err := <-errs; err != nil {
			t.Error(err)
		}
	}
	if _, _, n, err := repo.List(context.Background(), storage.AuditItemFilter{HostID: h.ID}, storage.PageOpts{Limit: 1}); err != nil || n != writers {
		t.Errorf("%d of %d are left, %v", n, writers, err)
	}
}
