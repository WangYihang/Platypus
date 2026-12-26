package storage_test

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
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
			if err := storagetest.Elsewhere(func() error {
				_, err := db.ExecContext(ctx, `SELECT 1 FROM auth_tokens WHERE token_id = 'ses_1' FOR UPDATE NOWAIT`)
				return err
			}); err == nil {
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

// A sign-in or a change that was checked against a password which has been
// replaced since does nothing.
func TestTheCheckedPasswordIsStillTheOne(t *testing.T) {
	db, ctx := newTestDB(t), t.Context()
	u := seedUser(t, db, "somebody", user.RoleViewer)
	old := u.PasswordHash
	if err := db.AuthTokens().CreateSessionIf(ctx, sessionRow("ses_1", u.ID), old); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if err := db.AccountLinks().Create(ctx, &storage.AccountLink{ID: "pli_1", UserID: u.ID, CreatedAt: now, ExpiresAt: now.Add(time.Hour)}, nil); err != nil {
		t.Fatal(err)
	}
	if err := db.Users().ReplacePasswordHash(ctx, u.ID, old, "second"); err != nil {
		t.Fatal(err)
	}
	if links, err := db.AccountLinks().List(ctx, now); err != nil || len(links) != 0 {
		t.Errorf("a link would set yet another password: %v %v", links, err)
	}
	if err := db.AuthTokens().CreateSessionIf(ctx, sessionRow("ses_2", u.ID), old); !errors.Is(err, storage.ErrPasswordChanged) {
		t.Errorf("sign in with the old one: %v", err)
	}
	if err := db.Users().ReplacePasswordHash(ctx, u.ID, old, "third"); !errors.Is(err, storage.ErrPasswordChanged) {
		t.Errorf("replace the old one: %v", err)
	}
	if now, err := db.Users().GetByID(ctx, u.ID); err != nil || now.PasswordHash != "second" {
		t.Errorf("%v %v", now, err)
	}
}

// A package with tables of its own writes under the same checks as the
// repositories, and may ask for one more.
func TestChangeIsChecked(t *testing.T) {
	db, ctx := newTestDB(t), t.Context()
	u := seedUser(t, db, "maker", user.RoleAdmin)
	no := errors.New("no")
	rename := func(ctx context.Context, name string) error {
		return db.Change(ctx, func(tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, db.Dialect.Rebind(`UPDATE users SET username = ? WHERE id = ?`), name, u.ID)
			return err
		})
	}
	name := func() (got string) {
		if err := db.QueryRowContext(ctx, db.Dialect.Rebind(`SELECT username FROM users WHERE id = ?`), u.ID).Scan(&got); err != nil {
			t.Fatal(err)
		}
		return got
	}
	var asked []string
	check := func(who string, answer error) storage.WriteCheck {
		return func(ctx context.Context, w *storage.WriteReader) error {
			asked = append(asked, who)
			var n int
			return errors.Join(answer, w.QueryRow(ctx, `SELECT COUNT(*) FROM users`).Scan(&n))
		}
	}
	both := storage.AlsoWriteCheck(storage.AlsoWriteCheck(ctx, check("first", nil)), check("second", nil))
	if err := rename(both, "changed"); err != nil || name() != "changed" || !slices.Equal(asked, []string{"first", "second"}) {
		t.Errorf("%v, %q, asked %v", err, name(), asked)
	}
	for _, refused := range []context.Context{
		storage.AlsoWriteCheck(both, check("third", no)),
		storage.AlsoWriteCheck(storage.WithWriteCheck(ctx, check("first", no)), check("second", nil)),
	} {
		if err := rename(refused, "refused"); !errors.Is(err, no) || name() != "changed" {
			t.Errorf("%v, %q", err, name())
		}
	}
	if err := db.Change(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE users SET username = 'half'`)
		return errors.Join(err, no)
	}); !errors.Is(err, no) || name() != "changed" {
		t.Errorf("a change that fails: %v, %q", err, name())
	}
}
