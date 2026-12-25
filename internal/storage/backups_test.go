package storage_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
)

// lookedAt stores the state of each check on a host, and what is wrong.
func lookedAt(t *testing.T, db *storage.DB, h *storage.Host, at int64, states map[string]string) {
	t.Helper()
	save := &storage.AuditSave{Snapshot: &storage.HostSnapshot{
		HostID: h.ID, ProjectID: h.ProjectID, CollectedAtUnix: at, UpdatedAtUnix: at, Payload: []byte(`{}`), ContentHash: fmt.Sprint(states),
	}}
	for id, state := range states {
		save.Items = append(save.Items, &storage.AuditItem{Type: state, Name: id, Item: map[string]string{"state": state}})
		if state == "problem" {
			save.Problems = append(save.Problems, &storage.Problem{Item: id, Name: id, Problem: "backup_old", Severity: "high", Title: "Old"})
		}
	}
	if err := db.HostAudits(storage.InventoryKindBackups).Rebuild(context.Background(), h.ID, nil,
		func(*storage.HostSnapshot, []*storage.AuditItem) (*storage.AuditSave, error) { return save, nil }); err != nil {
		t.Fatal(err)
	}
}

func TestBackupChecks(t *testing.T) {
	db := storagetest.OpenDB(t)
	ctx := context.Background()
	fleet := storagetest.SeedFleet(t, db, 2, 3)
	hosts, repo := fleet.Hosts[0], db.Backups()
	project, now := hosts[0].ProjectID, time.Now().Unix()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(db.HostAnnotations().SetTag(ctx, hosts[0].ID, project, "role", "db", "ann", 1))
	must(db.HostAnnotations().SetTag(ctx, hosts[1].ID, project, "role", "web", "ann", 1))
	all := &storage.BackupCheck{ProjectID: project, Name: "etc", Path: "/backup/etc/*", MaxAgeSec: 3600, UpdatedAtUnix: 10, UpdatedBy: "ann"}
	tagged := &storage.BackupCheck{ProjectID: project, Name: "dump", Unit: "dump.timer", Tag: "role=db", MaxAgeSec: 5_000_000_000, MinSize: 5_000_000_000, AgeOnly: true, UpdatedAtUnix: 20}
	must(repo.Save(ctx, all))
	must(repo.Save(ctx, tagged))
	if got, err := repo.Checks(ctx, project); err != nil || len(got) != 2 || *got[0] != *tagged || *got[1] != *all {
		t.Fatalf("checks = %+v, %v", got, err)
	}
	if _, err := repo.Check(ctx, fleet.Hosts[1][0].ProjectID, all.ID); !errors.Is(err, storage.ErrNotFound) {
		t.Errorf("the check of another project: %v", err)
	}
	if got, err := repo.Hosts(ctx, ""); err != nil || len(got) != 3 || got[hosts[0].ID] != 20 || got[hosts[1].ID] != 10 {
		t.Errorf("hosts = %v, %v", got, err)
	}

	lookedAt(t, db, hosts[0], now, map[string]string{all.ID: "problem", tagged.ID: "problem"})
	lookedAt(t, db, hosts[1], now-2*86400, map[string]string{all.ID: "good"})
	counts, err := repo.Counts(ctx, storage.AllHosts(), project)
	if err != nil || fmt.Sprint(counts[all.ID]) != "map[:1 problem:1 stale:1]" || fmt.Sprint(counts[tagged.ID]) != "map[problem:1]" {
		t.Errorf("counts = %v, %v", counts, err)
	}
	of := func(only *string) (out []string) {
		t.Helper()
		for cursor := ""; ; {
			page, next, err := repo.OfCheck(ctx, storage.AllHosts(), all.ID, []string{"problem", "stale", "", "good"}, only, storage.PageOpts{Limit: 1, Cursor: cursor})
			must(err)
			for _, r := range page {
				out = append(out, r.State+" "+r.HostID)
				if (r.State == "") != (r.CheckedAtUnix == 0) || (r.State == "") != (r.Details == nil) || r.Hostname == "" {
					t.Errorf("result = %+v", r)
				}
			}
			if cursor = next; next == "" {
				return out
			}
		}
	}
	if got := of(nil); !slices.Equal(got, []string{"problem " + hosts[0].ID, "stale " + hosts[1].ID, " " + hosts[2].ID}) {
		t.Errorf("hosts of the check = %q", got)
	}
	none := ""
	if got := of(&none); !slices.Equal(got, []string{" " + hosts[2].ID}) {
		t.Errorf("not looked at = %q", got)
	}
	if got, err := repo.OfHost(ctx, hosts[0].ID); err != nil || len(got) != 2 || got[0].Check.Name != "dump" || got[0].State != "problem" {
		t.Errorf("of host = %+v, %v", got, err)
	}

	problems := func() (n int) {
		t.Helper()
		must(db.QueryRowContext(ctx, `SELECT COUNT(*) FROM host_problems WHERE kind = 'backups'`).Scan(&n))
		return n
	}
	// Another age keeps what is known. Where it does not apply any more it is no
	// problem any more, also of a host that is offline.
	all.MaxAgeSec, all.Tag = 7200, "role"
	must(repo.Save(ctx, all))
	if problems() != 2 {
		t.Errorf("%d problems after another age", problems())
	}
	tagged.Tag = "role=web"
	must(repo.Save(ctx, tagged))
	if problems() != 1 {
		t.Errorf("%d problems after another tag", problems())
	}
	// Another path is another backup.
	all.Path = "/srv/etc/*"
	must(repo.Save(ctx, all))
	if got, err := repo.OfHost(ctx, hosts[0].ID); err != nil || len(got) != 1 || got[0].State != "" || problems() != 0 {
		t.Errorf("after another path: %+v, %d problems, %v", got, problems(), err)
	}

	must(repo.Delete(ctx, project, all.ID))
	if err := repo.Delete(ctx, project, all.ID); !errors.Is(err, storage.ErrNotFound) {
		t.Errorf("deleted twice: %v", err)
	}
	if err := repo.Save(ctx, all); !errors.Is(err, storage.ErrNotFound) {
		t.Errorf("saved after it was deleted: %v", err)
	}
	for i := range storage.MaxBackupChecks {
		err := repo.Save(ctx, &storage.BackupCheck{ProjectID: project, Name: fmt.Sprint(i), Path: "/x", MaxAgeSec: 3600})
		if last := i == storage.MaxBackupChecks-1; errors.Is(err, storage.ErrTooManyBackupChecks) != last || err != nil && !last {
			t.Fatalf("check %d: %v", i+2, err)
		}
	}
}

func TestBackupFiles(t *testing.T) {
	db := storagetest.OpenDB(t)
	ctx := context.Background()
	h, repo := storagetest.SeedFleet(t, db, 1, 1).Hosts[0][0], db.Backups()
	check := &storage.BackupCheck{ProjectID: h.ProjectID, Name: "x", Path: "/b/*", MaxAgeSec: 3600}
	if err := repo.Save(ctx, check); err != nil {
		t.Fatal(err)
	}
	for _, at := range []int64{100, 200, 300, 300} {
		if err := repo.AddFiles(ctx, h.ID, map[string]storage.BackupFile{
			check.ID: {Path: "/b/a", Size: 5_000_000_000, MadeAtUnix: at}, "deleted-meanwhile": {Path: "/x", MadeAtUnix: at},
		}); err != nil {
			t.Fatal(err)
		}
	}
	files := func() (out []int64) {
		t.Helper()
		for cursor := ""; ; {
			page, next, err := repo.Files(ctx, h.ID, check.ID, storage.PageOpts{Limit: 2, Cursor: cursor})
			if err != nil {
				t.Fatal(err)
			}
			for _, f := range page {
				out = append(out, f.MadeAtUnix)
			}
			if cursor = next; next == "" {
				return out
			}
		}
	}
	if got := files(); !slices.Equal(got, []int64{300, 200, 100}) {
		t.Errorf("files = %v", got)
	}
	// The last one stays, whatever its age.
	if n, err := repo.DeleteBefore(ctx, 1000, 10); err != nil || n != 2 || !slices.Equal(files(), []int64{300}) {
		t.Errorf("deleted %d, %v; left %v", n, err, files())
	}
	if err := repo.Delete(ctx, h.ProjectID, check.ID); err != nil || len(files()) != 0 {
		t.Errorf("history of a deleted check: %v, %v", files(), err)
	}
}
