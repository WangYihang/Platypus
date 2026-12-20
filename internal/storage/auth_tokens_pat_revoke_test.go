package storage_test

import (
	"context"
	"slices"
	"testing"
	"time"
)

// TestRevokeAllPATsForUser revokes the user's live PATs only: not
// their sessions, not another user's tokens, and not a token that was
// already revoked.
func TestRevokeAllPATsForUser(t *testing.T) {
	t.Parallel()
	db := newAuthDB(t)
	makeUser(t, db, "alice")
	makeUser(t, db, "bob")
	makeUser(t, db, "admin")
	ctx := context.Background()
	repo := db.AuthTokens()
	for _, p := range [][2]string{{"pat_a1", "alice"}, {"pat_a2", "alice"}, {"pat_a3", "alice"}, {"pat_b1", "bob"}} {
		if err := repo.CreatePAT(ctx, samplePAT(p[0], p[1])); err != nil {
			t.Fatal(err)
		}
	}
	if err := repo.CreateSession(ctx, sampleSession("pst_a1", "alice")); err != nil {
		t.Fatal(err)
	}
	if err := repo.Revoke(ctx, "pat_a3", "alice", "earlier", time.Now().UTC()); err != nil {
		t.Fatal(err)
	}

	ids, err := repo.RevokeAllPATsForUser(ctx, "alice", "admin", "admin password reset", time.Now().UTC())
	if err != nil {
		t.Fatalf("RevokeAllPATsForUser: %v", err)
	}
	slices.Sort(ids)
	if !slices.Equal(ids, []string{"pat_a1", "pat_a2"}) {
		t.Fatalf("revoked = %v, want [pat_a1 pat_a2]", ids)
	}
	if live, _ := repo.ListPATsForUser(ctx, "alice", false); len(live) != 0 {
		t.Errorf("alice still has %d live PATs", len(live))
	}
	if live, _ := repo.ListPATsForUser(ctx, "bob", false); len(live) != 1 {
		t.Errorf("bob's PATs affected: %d live, want 1", len(live))
	}
	if s, _ := repo.ListSessionsForUser(ctx, "alice"); len(s) != 1 {
		t.Errorf("alice's sessions affected: %d live, want 1", len(s))
	}
}
