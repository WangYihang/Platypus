package storage_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
	"github.com/WangYihang/Platypus/internal/user"
)

// While a link is stored, a reset cannot end the session of its maker: it would
// delete the links of the maker without seeing this one.
func TestLinkHoldsTheSessionOfItsMaker(t *testing.T) {
	db := newTestDB(t)
	ctx, now := t.Context(), time.Now().UTC()
	maker := seedUser(t, db, "maker", user.RoleAdmin)
	if err := db.AuthTokens().CreateSession(ctx, &storage.UserSession{
		TokenID: "ses_1", SecretHash: []byte("x"), UserID: maker.ID, CreatedAt: now, ExpiresAt: now.Add(time.Hour), IdleExpiresAt: now.Add(time.Hour),
	}); err != nil {
		t.Fatal(err)
	}
	link := func(id string) *storage.AccountLink {
		return &storage.AccountLink{ID: id, SecretHash: []byte(id), Role: "viewer", MadeBy: maker.ID, CreatedAt: now, ExpiresAt: now.Add(time.Hour)}
	}
	during := func(*storage.Role) error {
		if db.Dialect.Name() != "postgres" {
			return nil // SQLite has one writer at a time
		}
		if err := storagetest.Elsewhere(func() error {
			_, err := db.ExecContext(ctx, `SELECT 1 FROM auth_tokens WHERE token_id = 'ses_1' FOR UPDATE NOWAIT`)
			return err
		}); err == nil {
			t.Error("a reset would not wait")
		}
		return nil
	}
	checked := storage.WithWriteCheck(ctx, func(ctx context.Context, w *storage.WriteReader) error { return w.HoldToken(ctx, "ses_1") })
	if err := db.AccountLinks().Create(checked, link("pli_1"), during); err != nil {
		t.Fatal(err)
	}
	if _, err := db.AuthTokens().RevokeAllSessionsForUser(ctx, maker.ID, "", "reset", now); err != nil {
		t.Fatal(err)
	}
	if err := db.AccountLinks().Create(checked, link("pli_2"), nil); !errors.Is(err, storage.ErrSignedOut) {
		t.Errorf("after the reset: %v", err)
	}
}
