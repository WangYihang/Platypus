package storage_test

import (
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
)

// The state changes with the password, the app and each passkey, and with
// nothing else.
func TestProofState(t *testing.T) {
	t.Setenv("PLATYPUS_CA_KEK", strings.Repeat("ab", 32))
	db, ctx, now := newAuthDB(t), t.Context(), time.Now().UTC()
	makeUser(t, db, "lee")
	makeUser(t, db, "ada")
	key := func(user, id string) error {
		return db.Passkeys().Add(ctx, &storage.Passkey{ID: id, UserID: user, RPID: "x.test", Name: id, Credential: "{}", CreatedAt: now},
			storage.Challenge{Hash: "add " + id, Ends: now.Add(time.Hour)}, 10)
	}
	app := func(change func(*storage.SecondFactorTx) error) error {
		return db.SecondFactors().Change(ctx, "lee", change)
	}
	last := ""
	for _, step := range []struct {
		what    string
		do      func() error
		changes bool
	}{
		{"the first", func() error { return nil }, true},
		{"nothing", func() error { return nil }, false},
		{"another password", func() error { return db.Users().UpdatePasswordHash(ctx, "lee", "other") }, true},
		{"a passkey", func() error { return key("lee", "k1") }, true},
		{"another passkey", func() error { return key("lee", "k2") }, true},
		{"its name", func() error { return db.Passkeys().Rename(ctx, "lee", "k1", "Laptop") }, false},
		{"no passkeys", func() error { _, err := db.Passkeys().RemoveAll(ctx, "lee", nil); return err }, true},
		{"an app", func() error {
			return app(func(tx *storage.SecondFactorTx) error { return tx.Set("SECRET", 1, []string{"a", "b"}, now) })
		}, true},
		{"a used recovery code", func() error {
			return app(func(tx *storage.SecondFactorTx) error { _, err := tx.UseRecoveryCode("a"); return err })
		}, false},
		{"another app", func() error {
			return app(func(tx *storage.SecondFactorTx) error { return tx.Set("OTHER", 1, nil, now.Add(time.Second)) })
		}, true},
		{"no app", func() error { return app((*storage.SecondFactorTx).Remove) }, true},
		{"somebody else", func() error { return key("ada", "k3") }, false},
	} {
		if err := step.do(); err != nil {
			t.Fatalf("%s: %v", step.what, err)
		}
		state, err := db.Users().ProofState(ctx, "lee")
		if err != nil {
			t.Fatal(err)
		}
		if (state != last) != step.changes {
			t.Errorf("%s: %s after %s", step.what, state, last)
		}
		last = state
	}
}
