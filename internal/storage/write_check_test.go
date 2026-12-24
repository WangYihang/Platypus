package storage_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

func sessionRow(id, userID string) *storage.UserSession {
	now := time.Now().UTC()
	return &storage.UserSession{TokenID: id, SecretHash: []byte("x"), UserID: userID, CreatedAt: now, ExpiresAt: now.Add(time.Hour), IdleExpiresAt: now.Add(time.Hour)}
}

// Until the write is done nobody can end the session that it was checked with:
// whoever ends it, and then all that it made, would miss this write.
func TestAWriteHoldsItsSession(t *testing.T) {
	db, ctx := newTestDB(t), t.Context()
	u := seedUser(t, db, "maker", user.RoleAdmin)
	if err := db.AuthTokens().CreateSession(ctx, sessionRow("ses_1", u.ID)); err != nil {
		t.Fatal(err)
	}
	asked := 0
	checked := storage.WithWriteCheck(ctx, func(ctx context.Context, w *storage.WriteReader) error {
		asked++
		if err := w.HoldToken(ctx, "ses_1"); err != nil {
			return err
		}
		if db.Dialect.Name() == "postgres" { // SQLite has one writer at a time
			if _, err := db.ExecContext(ctx, `SELECT 1 FROM auth_tokens WHERE token_id = 'ses_1' FOR UPDATE NOWAIT`); err == nil {
				t.Error("the session could end now")
			}
		}
		return nil
	})
	set := func(key string) error { return db.AdminSettings().Upsert(checked, key, "1", u.ID, time.Now()) }
	if err := set("before"); err != nil || asked != 1 {
		t.Fatal(err, asked)
	}
	if _, err := db.AuthTokens().RevokeAllSessionsForUser(ctx, u.ID, "", "test", time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := set("after"); !errors.Is(err, storage.ErrSignedOut) {
		t.Errorf("after the session ended: %v", err)
	}
	if _, err := db.AdminSettings().Get(ctx, "after"); !errors.Is(err, storage.ErrNotFound) {
		t.Errorf("it was written: %v", err)
	}
}
