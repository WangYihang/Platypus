package storage_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

func TestInventoryPolicies_PutGetEffectiveDelete(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	admin := seedUser(t, db, "admin", user.RoleAdmin)
	proj := seedProject(t, db, "prod", "Production", admin)
	host := seedHostForInventoryTest(t, db, proj, "alpha")
	repo := db.InventoryPolicies()

	if p, err := repo.Effective(ctx, proj.ID, host.ID); err != nil || p != nil {
		t.Fatalf("Effective with no rows = %+v, %v; want nil, nil", p, err)
	}
	if _, err := repo.Get(ctx, proj.ID, ""); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("Get missing: %v", err)
	}
	if err := repo.Put(ctx, &storage.InventoryPolicy{ProjectID: proj.ID, Mode: "bogus", UpdatedAtUnix: 1}); err == nil {
		t.Fatal("Put accepted an invalid mode")
	}
	if err := repo.Put(ctx, &storage.InventoryPolicy{
		ProjectID: proj.ID, Mode: storage.InventoryModeMasked,
		RedactPatterns: []string{"*TOKEN*", "DB_*"}, UpdatedAtUnix: 10, UpdatedBy: "admin",
	}); err != nil {
		t.Fatal(err)
	}
	p, err := repo.Effective(ctx, proj.ID, host.ID)
	if err != nil || p == nil || p.Mode != storage.InventoryModeMasked || p.HostID != "" ||
		!slices.Equal(p.RedactPatterns, []string{"*TOKEN*", "DB_*"}) || p.UpdatedBy != "admin" {
		t.Fatalf("project policy = %+v, %v", p, err)
	}

	// A host row overrides the project's; replacing it updates in place.
	for _, mode := range []string{storage.InventoryModeFull, storage.InventoryModeDisabled} {
		if err := repo.Put(ctx, &storage.InventoryPolicy{ProjectID: proj.ID, HostID: host.ID, Mode: mode, UpdatedAtUnix: 20}); err != nil {
			t.Fatal(err)
		}
	}
	if p, err = repo.Effective(ctx, proj.ID, host.ID); err != nil || p.Mode != storage.InventoryModeDisabled || p.HostID != host.ID || len(p.RedactPatterns) != 0 {
		t.Fatalf("host policy = %+v, %v", p, err)
	}

	if err := repo.Delete(ctx, proj.ID, host.ID); err != nil {
		t.Fatal(err)
	}
	if p, err = repo.Effective(ctx, proj.ID, host.ID); err != nil || p.Mode != storage.InventoryModeMasked {
		t.Fatalf("after host delete = %+v, %v; want project policy", p, err)
	}
	if err := repo.Delete(ctx, proj.ID, "missing"); err != nil {
		t.Fatalf("Delete missing row: %v", err)
	}
}
