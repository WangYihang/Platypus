package authn_test

import (
	"sync"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/authn"
	"github.com/WangYihang/Platypus/internal/optoken"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
	"github.com/WangYihang/Platypus/internal/user"
)

// Requests that run while a token changes leave nothing old in the cache.
func TestVerifier_ChangeWhileInUse(t *testing.T) {
	ctx, db := t.Context(), storagetest.OpenDB(t)
	now := time.Now().UTC()
	if err := db.Users().Create(ctx, &user.User{ID: "u", Username: "u", Role: user.RoleViewer, PasswordHash: "x", CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	v := authn.NewTokenVerifier(db, optoken.NewCache(64, time.Hour))
	for round := range 200 {
		id, _, hash, raw, err := optoken.Generate(optoken.UserSessionPrefix)
		if err != nil {
			t.Fatal(err)
		}
		if err := db.AuthTokens().CreateSession(ctx, &storage.UserSession{
			TokenID: id, SecretHash: hash, UserID: "u", CreatedAt: now, ExpiresAt: now.Add(time.Hour), IdleExpiresAt: now.Add(time.Hour),
		}); err != nil {
			t.Fatal(err)
		}
		// The first requests read the token while it changes.
		var wg sync.WaitGroup
		for range 8 {
			wg.Go(func() { _, _, _ = v.Verify(ctx, raw, "192.0.2.1") })
		}
		if err := db.AuthTokens().Revoke(ctx, id, "u", "test", now); err != nil {
			t.Fatal(err)
		}
		v.InvalidateLocal(id)
		wg.Wait()
		if p, _, _ := v.Verify(ctx, raw, "192.0.2.1"); p != nil {
			t.Fatalf("round %d: an old entry was used", round)
		}
	}
}
