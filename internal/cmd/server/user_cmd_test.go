package server

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
	"github.com/WangYihang/Platypus/internal/user"
)

func TestRemoveSecondFactor(t *testing.T) {
	t.Setenv("PLATYPUS_CA_KEK", strings.Repeat("ab", 32))
	ctx, db, now := context.Background(), storagetest.OpenDB(t), time.Now().UTC()
	for _, name := range []string{"alice", "bob"} {
		if err := db.Users().Create(ctx, &user.User{ID: "id-" + name, Username: name, PasswordHash: "h", Role: user.RoleAdmin, CreatedAt: now}); err != nil {
			t.Fatal(err)
		}
		if err := db.AuthTokens().CreateSession(ctx, &storage.UserSession{
			TokenID: "s-" + name, SecretHash: []byte("x"), UserID: "id-" + name, CreatedAt: now, ExpiresAt: now.Add(time.Hour), IdleExpiresAt: now.Add(time.Hour),
		}); err != nil {
			t.Fatal(err)
		}
	}
	err := db.SecondFactors().Change(ctx, "id-alice", func(f *storage.SecondFactorTx) error {
		return f.Set("JBSWY3DPEHPK3PXP", 1, []string{"hash"}, now)
	})
	if err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	for name, want := range map[string]string{"nobody": "there is no user", "bob": "has no second factor"} {
		if err := removeSecondFactor(ctx, db, name, &out); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", name, err, want)
		}
	}
	if err := removeSecondFactor(ctx, db, "alice", &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "of alice and ended 1 session") {
		t.Errorf("output: %s", out.String())
	}
	if _, err := db.SecondFactors().Get(ctx, "id-alice"); !errors.Is(err, storage.ErrNotFound) {
		t.Errorf("the second factor is still there: %v", err)
	}
	for name, want := range map[string]int{"alice": 0, "bob": 1} {
		if got, err := db.AuthTokens().ListSessionsForUser(ctx, "id-"+name); err != nil || len(got) != want {
			t.Errorf("%s has %d sessions, %v; want %d", name, len(got), err, want)
		}
	}
	rows, _, err := db.Activities().List(ctx, storage.ActivityFilter{Limit: 5})
	if err != nil || len(rows) != 1 || rows[0].Action != "user.second_factor_remove" || rows[0].TargetLabel != "alice" || rows[0].Meta != `{"sessions_revoked":1}` {
		t.Errorf("activity log: %+v, %v", rows, err)
	}
}
