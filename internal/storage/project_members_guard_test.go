package storage_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

const adminPerm = "projects:settings"

// TestKeepAdmin_LastAdmin: the last admin is neither removed nor
// demoted; once a second admin exists, either change goes through.
func TestKeepAdmin_LastAdmin(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	a := seedUser(t, db, "alice", user.RoleAdmin)
	b := seedUser(t, db, "bob", user.RoleViewer)
	p := seedProject(t, db, "p", "P", a)
	repo := db.Projects()
	if err := repo.AddMember(ctx, p.ID, a.ID, user.RoleAdmin); err != nil {
		t.Fatal(err)
	}
	if err := repo.AddMember(ctx, p.ID, b.ID, user.RoleViewer); err != nil {
		t.Fatal(err)
	}
	if err := repo.RemoveMemberKeepAdmin(ctx, p.ID, a.ID, adminPerm); !errors.Is(err, storage.ErrLastProjectAdmin) {
		t.Fatalf("remove last admin: %v", err)
	}
	if err := repo.SetMemberKeepAdmin(ctx, a.ID, storage.Membership{ProjectID: p.ID, Role: user.RoleOperator}, adminPerm); !errors.Is(err, storage.ErrLastProjectAdmin) {
		t.Fatalf("demote last admin: %v", err)
	}
	if err := repo.RemoveMemberKeepAdmin(ctx, p.ID, b.ID, adminPerm); err != nil {
		t.Fatalf("remove non-admin: %v", err)
	}
	if err := repo.RemoveMemberKeepAdmin(ctx, p.ID, b.ID, adminPerm); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("remove non-member: %v", err)
	}
	if err := repo.SetMemberKeepAdmin(ctx, b.ID, storage.Membership{ProjectID: p.ID, Role: user.RoleAdmin}, adminPerm); err != nil {
		t.Fatalf("add second admin: %v", err)
	}
	if err := repo.SetMemberKeepAdmin(ctx, a.ID, storage.Membership{ProjectID: p.ID, Role: user.RoleViewer}, adminPerm); err != nil {
		t.Fatalf("demote one of two admins: %v", err)
	}
}

// TestKeepAdmin_ConcurrentRemovals: two admins removing each other at
// once leave one admin. Runs on SQLite and PostgreSQL.
func TestKeepAdmin_ConcurrentRemovals(t *testing.T) {
	db := newTestDBFile(t)
	ctx := context.Background()
	a := seedUser(t, db, "alice", user.RoleAdmin)
	b := seedUser(t, db, "bob", user.RoleAdmin)
	p := seedProject(t, db, "p", "P", a)
	for _, u := range []*user.User{a, b} {
		if err := db.Projects().AddMember(ctx, p.ID, u.ID, user.RoleAdmin); err != nil {
			t.Fatal(err)
		}
	}
	for range 20 {
		var wg sync.WaitGroup
		errs := make([]error, 2)
		start := make(chan struct{})
		for i, u := range []*user.User{a, b} {
			wg.Go(func() {
				<-start
				errs[i] = db.Projects().RemoveMemberKeepAdmin(ctx, p.ID, u.ID, adminPerm)
			})
		}
		close(start)
		wg.Wait()
		members, err := db.Projects().ListMembers(ctx, p.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(members) != 1 {
			t.Fatalf("%d members left (errs %v), want 1", len(members), errs)
		}
		// Put the removed one back for the next round.
		for _, u := range []*user.User{a, b} {
			if err := db.Projects().AddMember(ctx, p.ID, u.ID, user.RoleAdmin); err != nil {
				t.Fatal(err)
			}
		}
	}
}
