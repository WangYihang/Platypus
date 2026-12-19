package storage_test

import (
	"context"
	"errors"
	"testing"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

func TestHostControlProofs_SaveGetRotateAndUpdate(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	admin := seedUser(t, db, "admin", user.RoleAdmin)
	proj := seedProject(t, db, "prod", "Production", admin)
	host := seedHostForInventoryTest(t, db, proj, "alpha")

	if _, err := db.HostControlProofs().Get(ctx, host.ID); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("Get before save: err=%v; want ErrNotFound", err)
	}
	if err := db.HostControlProofs().UpdateWriteResult(ctx, host.ID, "", "", "", 1); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("UpdateWriteResult before save: err=%v; want ErrNotFound", err)
	}

	proof := &storage.HostControlProof{
		HostID: host.ID, ProjectID: proj.ID,
		Token: "token-one", IssuedAt: "2026-01-02T03:04:05Z",
		CreatedAtUnix: 100, UpdatedAtUnix: 100,
	}
	if err := db.HostControlProofs().Upsert(ctx, proof); err != nil {
		t.Fatalf("Upsert: %v", err)
	}
	if err := db.HostControlProofs().UpdateWriteResult(ctx, host.ID,
		"/home/alice/.platypus/proof.json", "2026-01-02T03:05:06Z", "", 110); err != nil {
		t.Fatalf("UpdateWriteResult: %v", err)
	}
	got, err := db.HostControlProofs().Get(ctx, host.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.Token != "token-one" || got.Path != "/home/alice/.platypus/proof.json" ||
		got.WrittenAt != "2026-01-02T03:05:06Z" || got.LastError != "" ||
		got.UpdatedAtUnix != 110 || got.CreatedAtUnix != 100 {
		t.Fatalf("got = %+v", got)
	}

	// Rotation replaces the token and issue time in place (still one row).
	proof.Token = "token-two"
	proof.IssuedAt = "2026-01-03T00:00:00Z"
	proof.Path = ""
	proof.WrittenAt = ""
	proof.LastError = ""
	proof.UpdatedAtUnix = 200
	if err := db.HostControlProofs().Upsert(ctx, proof); err != nil {
		t.Fatalf("rotate upsert: %v", err)
	}
	got, err = db.HostControlProofs().Get(ctx, host.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Token != "token-two" || got.IssuedAt != "2026-01-03T00:00:00Z" || got.WrittenAt != "" {
		t.Fatalf("after rotate = %+v", got)
	}
	if err := db.HostControlProofs().UpdateWriteResult(ctx, host.ID, "", "", "plugin_not_installed", 210); err != nil {
		t.Fatalf("record error: %v", err)
	}
	got, _ = db.HostControlProofs().Get(ctx, host.ID)
	if got.LastError != "plugin_not_installed" || got.Token != "token-two" {
		t.Fatalf("error state = %+v", got)
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM host_control_proofs WHERE host_id = ?`, host.ID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("rows = %d; want 1", count)
	}
}

func TestHostControlProofs_CreateIfAbsentKeepsFirstToken(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	admin := seedUser(t, db, "admin", user.RoleAdmin)
	proj := seedProject(t, db, "prod", "Production", admin)
	host := seedHostForInventoryTest(t, db, proj, "alpha")

	first := &storage.HostControlProof{
		HostID: host.ID, ProjectID: proj.ID, Token: "first",
		IssuedAt: "2026-01-02T03:04:05Z", CreatedAtUnix: 1, UpdatedAtUnix: 1,
	}
	if err := db.HostControlProofs().CreateIfAbsent(ctx, first); err != nil {
		t.Fatal(err)
	}
	second := *first
	second.Token = "second"
	if err := db.HostControlProofs().CreateIfAbsent(ctx, &second); err != nil {
		t.Fatal(err)
	}
	got, err := db.HostControlProofs().Get(ctx, host.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Token != "first" {
		t.Fatalf("token = %q; want first (existing row unchanged)", got.Token)
	}
}

func TestHostControlProofs_CascadeOnHostDelete(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	admin := seedUser(t, db, "admin", user.RoleAdmin)
	proj := seedProject(t, db, "prod", "Production", admin)
	host := seedHostForInventoryTest(t, db, proj, "alpha")
	if err := db.HostControlProofs().Upsert(ctx, &storage.HostControlProof{
		HostID: host.ID, ProjectID: proj.ID, Token: "t",
		IssuedAt: "2026-01-02T03:04:05Z", CreatedAtUnix: 1, UpdatedAtUnix: 1,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`DELETE FROM hosts WHERE id = ?`, host.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.HostControlProofs().Get(ctx, host.ID); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("proof survived host delete: %v", err)
	}
}
