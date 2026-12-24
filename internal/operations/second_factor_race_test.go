package operations

import (
	"context"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/secondfactor"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

// A sign-in with the password alone that runs while its user sets up a second
// factor gives no session: the setup ended those it saw.
func TestSignInDuringTheSetup(t *testing.T) {
	f, ctx := newFixture(t), context.Background()
	hash, err := user.HashPassword("a-Passw0rd")
	if err != nil {
		t.Fatal(err)
	}
	u := &user.User{ID: "u-li", Username: "li", PasswordHash: hash, Role: user.RoleViewer, CreatedAt: time.Now()}
	if err := f.db.Users().Create(ctx, u); err != nil {
		t.Fatal(err)
	}
	// The rule is asked after the sign-in saw no second factor.
	svc := New(Deps{DB: f.db, SecondFactorRequired: func(ctx context.Context, u *user.User) (bool, error) {
		return false, f.db.SecondFactors().Change(ctx, u.ID, func(tx *storage.SecondFactorTx) error {
			return tx.Set(secondfactor.NewSecret(), 0, nil, time.Now())
		})
	}})
	_, err = svc.Login.Do(ctx, &Caller{Origin: OriginREST}, &LoginRequest{Username: "li", Password: "a-Passw0rd"})
	if KindOf(err) != apierror.CodeSecondFactorRequired {
		t.Errorf("signed in with the password alone: %v", err)
	}
	if open, err := f.db.AuthTokens().ListSessionsForUser(ctx, u.ID); err != nil || len(open) != 0 {
		t.Errorf("%d sessions, %v", len(open), err)
	}
}
