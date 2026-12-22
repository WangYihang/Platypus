package storage_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

func TestHostReports(t *testing.T) {
	db := newTestDB(t)
	admin := seedUser(t, db, "admin", user.RoleAdmin)
	project := seedProject(t, db, "prod", "Production", admin)
	host := seedHostForInventoryTest(t, db, project, "alpha")
	ctx, repo := context.Background(), db.HostReports()
	payload := []byte(`{"text":"` + strings.Repeat("the same again ", 1000) + `"}`)
	var made []*storage.HostReport
	for i := range 3 {
		r := &storage.HostReport{
			ID: fmt.Sprintf("r%d", i), ProjectID: project.ID, HostID: host.ID, CreatedAtMs: 1_800_000_000_000 + int64(i/2), CreatedBy: "u", CreatedByName: "Ann",
			Commands: i == 0, Values: i == 1, Sections: []string{"ssh", "alerts"}, Format: 1, Payload: payload,
		}
		if err := repo.Create(ctx, r); err != nil {
			t.Fatal(err)
		}
		if r.SizeBytes == 0 || r.SizeBytes > 1000 {
			t.Errorf("%d bytes for %d", r.SizeBytes, len(payload))
		}
		got, err := repo.Get(ctx, host.ID, r.ID)
		if err != nil || !reflect.DeepEqual(got, r) {
			t.Errorf("got %+v, %v", got, err)
		}
		made = append(made, r)
	}
	if _, err := repo.Get(ctx, "other", "r0"); !errors.Is(err, storage.ErrNotFound) {
		t.Errorf("another host's report: %v", err)
	}

	var ids []string
	page := storage.PageOpts{Limit: 1}
	for {
		rows, next, total, err := repo.List(ctx, host.ID, page)
		if err != nil || total != 3 {
			t.Fatalf("list: %d %v", total, err)
		}
		for _, r := range rows {
			ids = append(ids, r.ID)
			if r.Payload != nil {
				t.Error("the list has payloads")
			}
		}
		if next == "" {
			break
		}
		page.Cursor = next
	}
	if want := []string{"r2", "r1", "r0"}; !reflect.DeepEqual(ids, want) {
		t.Errorf("order %v, want %v", ids, want)
	}

	if n, err := repo.DeleteOlderThan(ctx, time.UnixMilli(made[2].CreatedAtMs)); n != 2 || err != nil {
		t.Errorf("deleted %d old ones, %v", n, err)
	}
	if err := repo.Delete(ctx, "other", "r2"); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Get(ctx, host.ID, "r2"); err != nil {
		t.Errorf("deleted through another host: %v", err)
	}
	// Archiving keeps them; deleting the host does not.
	if err := db.Hosts().Archive(ctx, host.ID, admin.ID, "", time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Get(ctx, host.ID, "r2"); err != nil {
		t.Errorf("gone with archiving: %v", err)
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM hosts WHERE id = ?`, host.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Get(ctx, host.ID, "r2"); !errors.Is(err, storage.ErrNotFound) {
		t.Errorf("left after its host: %v", err)
	}
}
