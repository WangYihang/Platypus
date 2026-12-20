package storage_test

import (
	"context"
	"errors"
	"testing"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

// TestDeleteKeepProjectAdmins mirrors the project member guard for user
// deletion: a user who is a project's only admin cannot be deleted
// (ErrLastProjectAdmin), but once the project has another admin — or for
// a non-admin member — the delete goes through. Deleting a missing user
// is ErrNotFound.
//
// The project is created by a separate `owner` user (projects.created_by
// references users(id)), so the admin members under test can be deleted
// without tripping that foreign key — the role being exercised here is
// project admin membership, not project ownership.
func TestDeleteKeepProjectAdmins(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	repo := db.Users()

	owner := seedUser(t, db, "owner", user.RoleAdmin)
	a := seedUser(t, db, "alice", user.RoleAdmin)
	b := seedUser(t, db, "bob", user.RoleViewer)
	p := seedProject(t, db, "p", "P", owner)
	if err := db.Projects().AddMember(ctx, p.ID, a.ID, user.RoleAdmin); err != nil {
		t.Fatal(err)
	}
	if err := db.Projects().AddMember(ctx, p.ID, b.ID, user.RoleViewer); err != nil {
		t.Fatal(err)
	}

	// alice is the project's only admin member: the delete is refused and
	// she still exists.
	if err := repo.DeleteKeepProjectAdmins(ctx, a.ID, adminPerm); !errors.Is(err, storage.ErrLastProjectAdmin) {
		t.Fatalf("delete last admin: got %v, want ErrLastProjectAdmin", err)
	}
	if _, err := repo.GetByID(ctx, a.ID); err != nil {
		t.Fatalf("alice should still exist after a refused delete: %v", err)
	}

	// A non-admin member is deletable.
	if err := repo.DeleteKeepProjectAdmins(ctx, b.ID, adminPerm); err != nil {
		t.Fatalf("delete non-admin member: %v", err)
	}

	// Give the project a second admin, then alice can go.
	c := seedUser(t, db, "carol", user.RoleAdmin)
	if err := db.Projects().AddMember(ctx, p.ID, c.ID, user.RoleAdmin); err != nil {
		t.Fatal(err)
	}
	if err := repo.DeleteKeepProjectAdmins(ctx, a.ID, adminPerm); err != nil {
		t.Fatalf("delete one of two admins: %v", err)
	}

	// Deleting a user who was never there is ErrNotFound.
	if err := repo.DeleteKeepProjectAdmins(ctx, "nope", adminPerm); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("delete missing user: got %v, want ErrNotFound", err)
	}
}

// TestDeleteKeepProjectAdmins_AcrossProjects: a user who admins several
// projects is refused while they are the sole admin of any one of them,
// and deletable once every such project has another admin.
func TestDeleteKeepProjectAdmins_AcrossProjects(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	repo := db.Users()

	owner := seedUser(t, db, "owner", user.RoleAdmin)
	a := seedUser(t, db, "alice", user.RoleAdmin)
	b := seedUser(t, db, "bob", user.RoleAdmin)

	shared := seedProject(t, db, "shared", "Shared", owner)
	solo := seedProject(t, db, "solo", "Solo", owner)
	for _, pid := range []string{shared.ID, solo.ID} {
		if err := db.Projects().AddMember(ctx, pid, a.ID, user.RoleAdmin); err != nil {
			t.Fatal(err)
		}
	}
	// bob co-admins only the shared project.
	if err := db.Projects().AddMember(ctx, shared.ID, b.ID, user.RoleAdmin); err != nil {
		t.Fatal(err)
	}

	// alice is still the sole admin of solo: refused.
	if err := repo.DeleteKeepProjectAdmins(ctx, a.ID, adminPerm); !errors.Is(err, storage.ErrLastProjectAdmin) {
		t.Fatalf("sole admin of one project: got %v, want ErrLastProjectAdmin", err)
	}

	// Once solo also has a second admin, alice can go.
	if err := db.Projects().AddMember(ctx, solo.ID, b.ID, user.RoleAdmin); err != nil {
		t.Fatal(err)
	}
	if err := repo.DeleteKeepProjectAdmins(ctx, a.ID, adminPerm); err != nil {
		t.Fatalf("co-admin of every project: %v", err)
	}
}
