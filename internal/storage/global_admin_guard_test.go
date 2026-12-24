package storage_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

// The last global admin is neither demoted nor deleted. The system user,
// whose role is admin too, is nobody who could sign in.
func TestKeepGlobalAdmin(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	repo := db.Users()
	if _, err := storage.EnsureSystemUser(ctx, db); err != nil {
		t.Fatal(err)
	}
	a := seedUser(t, db, "alice", user.RoleAdmin)
	b := seedUser(t, db, "bob", user.RoleViewer)

	if err := repo.UpdateRole(ctx, a.ID, user.RoleViewer, nil); !errors.Is(err, storage.ErrLastGlobalAdmin) {
		t.Errorf("demote the last: %v", err)
	}
	if err := repo.DeleteKeepAdmins(ctx, a.ID, adminPerm, nil); !errors.Is(err, storage.ErrLastGlobalAdmin) {
		t.Errorf("delete the last: %v", err)
	}
	if u, err := repo.GetByID(ctx, a.ID); err != nil || u.Role != user.RoleAdmin {
		t.Errorf("alice after two refusals: %+v, %v", u, err)
	}
	if err := repo.UpdateRole(ctx, a.ID, user.RoleAdmin, nil); err != nil {
		t.Errorf("admin to admin: %v", err)
	}
	if err := repo.UpdateRole(ctx, "nope", user.RoleViewer, nil); !errors.Is(err, storage.ErrNotFound) {
		t.Errorf("demote nobody: %v", err)
	}
	if err := repo.UpdateRole(ctx, b.ID, user.RoleAdmin, nil); err != nil {
		t.Fatal(err)
	}
	if err := repo.UpdateRole(ctx, a.ID, user.RoleViewer, nil); err != nil {
		t.Errorf("demote one of two: %v", err)
	}
	if err := repo.DeleteKeepAdmins(ctx, a.ID, adminPerm, nil); err != nil {
		t.Errorf("delete a viewer: %v", err)
	}
}

// Two admins who lose the role at the same time, by a demotion or a
// deletion, leave one.
func TestKeepGlobalAdmin_AtTheSameTime(t *testing.T) {
	db := newTestDBFile(t)
	ctx := context.Background()
	repo := db.Users()
	for round := range 20 {
		names := []string{"a" + string(rune('a'+round)), "b" + string(rune('a'+round))}
		var wg sync.WaitGroup
		errs := make([]error, len(names))
		start := make(chan struct{})
		for i, name := range names {
			u := seedUser(t, db, name, user.RoleAdmin)
			wg.Go(func() {
				<-start
				if i == 1 && round%2 == 1 {
					errs[i] = repo.DeleteKeepAdmins(ctx, u.ID, adminPerm, nil)
					return
				}
				errs[i] = repo.UpdateRole(ctx, u.ID, user.RoleViewer, nil)
			})
		}
		close(start)
		wg.Wait()
		left := 0
		users, err := repo.List(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, u := range users {
			if u.Role == user.RoleAdmin {
				left++
			}
		}
		refused := 0
		for _, err := range errs {
			if errors.Is(err, storage.ErrLastGlobalAdmin) {
				refused++
			} else if err != nil {
				t.Fatal(err)
			}
		}
		if left != 1 || refused != 1 {
			t.Fatalf("round %d: %d admins left, %d refused (%v), want 1 and 1", round, left, refused, errs)
		}
		// The one who is left goes when the next round has its own two.
		for _, u := range users {
			if u.Role == user.RoleAdmin {
				if err := repo.Delete(ctx, u.ID); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
}

// A role keeps the admin permission while a project has its admins through
// this role alone.
func TestRoleUpdateKeepsProjectAdmins(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	now := time.Now().UTC()
	boss := &storage.Role{Slug: "boss", Name: "boss", IsProject: true, CreatedAt: now, UpdatedAt: now}
	if err := db.Roles().Create(ctx, boss, []string{adminPerm, "projects:read"}); err != nil {
		t.Fatal(err)
	}
	lose := func() error {
		return db.Roles().Edit(ctx, storage.RoleEdit{Slug: "boss", AdminPerm: adminPerm, Change: func(r *storage.Role) error {
			r.Permissions = []string{"projects:read"}
			return nil
		}})
	}
	owner := seedUser(t, db, "owner", user.RoleAdmin)
	a, b := seedUser(t, db, "alice", user.RoleViewer), seedUser(t, db, "bob", user.RoleViewer)
	p, q := seedProject(t, db, "p", "P", owner), seedProject(t, db, "q", "Q", owner)
	for _, m := range []struct {
		project, user string
		role          user.Role
	}{{p.ID, a.ID, "boss"}, {p.ID, b.ID, "boss"}, {q.ID, a.ID, "boss"}, {q.ID, b.ID, user.RoleAdmin}} {
		if err := db.Projects().AddMember(ctx, m.project, m.user, m.role); err != nil {
			t.Fatal(err)
		}
	}
	// Both admins of p have the role; q has another one.
	if err := lose(); !errors.Is(err, storage.ErrLastProjectAdmin) {
		t.Fatalf("take it from p's only admins: %v", err)
	}
	if ok, err := db.Roles().HasPermission(ctx, "boss", adminPerm); err != nil || !ok {
		t.Fatalf("the refused change was applied: %v, %v", ok, err)
	}
	if err := db.Projects().AddMember(ctx, p.ID, b.ID, user.RoleAdmin); err != nil {
		t.Fatal(err)
	}
	if err := lose(); err != nil {
		t.Fatalf("p has another admin: %v", err)
	}
	// The role does not hold it any more, so nothing is lost.
	if err := lose(); err != nil {
		t.Fatalf("again: %v", err)
	}
}
