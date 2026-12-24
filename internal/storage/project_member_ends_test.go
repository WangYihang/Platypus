package storage_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

// After the end no query knows the member, whether or not the row is there.
func TestEndedMemberIsNoMember(t *testing.T) {
	db := newTestDB(t)
	ctx, repo := context.Background(), db.Projects()
	owner := seedUser(t, db, "owner", user.RoleAdmin)
	u := seedUser(t, db, "zhou", user.RoleViewer)
	p := seedProject(t, db, "p", "P", owner)
	set := func(ends time.Time) {
		t.Helper()
		if err := repo.SetMemberKeepAdmin(ctx, u.ID, storage.Membership{ProjectID: p.ID, Role: user.RoleOperator, EndsAt: ends}, adminPerm); err != nil {
			t.Fatal(err)
		}
	}
	// seen counts the queries that know the member.
	seen := func() (n int) {
		t.Helper()
		_, err := repo.Member(ctx, p.ID, u.ID)
		if err != nil && !errors.Is(err, storage.ErrNotFound) {
			t.Fatal(err)
		}
		of, err1 := repo.MembershipsOf(ctx, u.ID)
		projects, err2 := repo.ListForUser(ctx, u.ID, u.Role)
		all, err3 := repo.Memberships(ctx)
		members, err4 := repo.ListMembers(ctx, p.ID)
		using, err5 := repo.IDsUsingRole(ctx, "operator")
		if err := errors.Join(err1, err2, err3, err4, err5); err != nil {
			t.Fatal(err)
		}
		if err == nil {
			n++
		}
		return n + len(of) + len(projects) + len(all) + len(members) + len(using)
	}
	soon := time.Now().Add(time.Hour).Truncate(time.Millisecond).UTC()
	set(soon)
	if n := seen(); n != 6 {
		t.Errorf("before the end %d of 6 know the member", n)
	}
	if m, err := repo.Member(ctx, p.ID, u.ID); err != nil || !m.EndsAt.Equal(soon) {
		t.Errorf("%+v %v", m, err)
	}
	if ended, err := repo.DeleteEnded(ctx); err != nil || len(ended) != 0 {
		t.Errorf("deleted too early: %v %v", ended, err)
	}
	past := time.Now().Add(-time.Second)
	set(past)
	if n := seen(); n != 0 {
		t.Errorf("after the end %d queries know the member", n)
	}
	// They can be added again before the row is gone.
	if err := repo.InsertMember(ctx, u.ID, storage.Membership{ProjectID: p.ID, Role: user.RoleOperator}); err != nil {
		t.Fatal(err)
	}
	if err := repo.InsertMember(ctx, u.ID, storage.Membership{ProjectID: p.ID, Role: user.RoleViewer}); !storage.IsUniqueViolation(err) {
		t.Errorf("a member was added twice: %v", err)
	}
	set(past)
	ended, err := repo.DeleteEnded(ctx)
	if err != nil || len(ended) != 1 || ended[0].UserID != u.ID || ended[0].Role != user.RoleOperator {
		t.Fatalf("%+v %v", ended, err)
	}
	if ended, err = repo.DeleteEnded(ctx); err != nil || len(ended) != 0 {
		t.Errorf("twice: %v %v", ended, err)
	}
}

// An admin with an end is none for the guards: no change leaves only those.
func TestKeepAdmin_WithoutAnEnd(t *testing.T) {
	db := newTestDB(t)
	ctx, repo := context.Background(), db.Projects()
	owner := seedUser(t, db, "owner", user.RoleAdmin)
	a, b := seedUser(t, db, "alice", user.RoleViewer), seedUser(t, db, "bob", user.RoleViewer)
	p := seedProject(t, db, "p", "P", owner)
	soon := time.Now().Add(time.Hour)
	admin := func(ends time.Time) storage.Membership {
		return storage.Membership{ProjectID: p.ID, Role: user.RoleAdmin, EndsAt: ends}
	}
	if err := errors.Join(repo.InsertMember(ctx, a.ID, admin(time.Time{})), repo.InsertMember(ctx, b.ID, admin(soon))); err != nil {
		t.Fatal(err)
	}
	if err := db.Roles().Create(ctx, &storage.Role{Slug: "lead", Name: "lead", IsProject: true}, []string{adminPerm}); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func() error{
		"removed":      func() error { return repo.RemoveMemberKeepAdmin(ctx, p.ID, a.ID, adminPerm) },
		"given an end": func() error { return repo.SetMemberKeepAdmin(ctx, a.ID, admin(soon), adminPerm) },
		"deleted":      func() error { return db.Users().DeleteKeepAdmins(ctx, a.ID, adminPerm, nil) },
	} {
		if err := change(); !errors.Is(err, storage.ErrLastProjectAdmin) {
			t.Errorf("the last admin without an end was %s: %v", name, err)
		}
	}
	if err := repo.RemoveMemberKeepAdmin(ctx, p.ID, b.ID, adminPerm); err != nil {
		t.Errorf("the one with an end: %v", err)
	}
}
