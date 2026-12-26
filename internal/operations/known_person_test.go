package operations

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/secondfactor"
	"github.com/WangYihang/Platypus/internal/storage"
)

func TestSignInKnown(t *testing.T) {
	f := newAdminFixture(t)
	ctx, stop := t.Context(), errors.New("stop")
	secret, id := secondfactor.NewSecret(), "u-target"
	if err := f.db.SecondFactors().Change(ctx, id, func(tx *storage.SecondFactorTx) error { return tx.Set(secret, 0, nil, time.Now()) }); err != nil {
		t.Fatal(err)
	}
	key, err := secondfactor.ParseSecret(secret)
	if err != nil {
		t.Fatal(err)
	}
	code := secondfactor.Code(key, secondfactor.Step(time.Now()))
	op := Define(f.svc, Spec{Name: "known", Action: authz.Public, Reach: ReachNoHosts}, func(ctx context.Context, c *Call, req *Outside[KnownPerson]) (*NewSession, error) {
		return f.svc.SignInKnown(ctx, c, req.Body)
	})
	sessions := 0
	for _, c := range []struct {
		name string
		who  KnownPerson
		ok   bool
	}{
		{"without the code", KnownPerson{UserID: id}, false},
		{"a wrong code", KnownPerson{UserID: id, Code: "1"}, false},
		{"stopped before", KnownPerson{UserID: id, FactorDone: true, Before: func(context.Context) error { return stop }}, false},
		{"the server itself", KnownPerson{UserID: storage.SystemUserID, FactorDone: true}, false},
		{"nobody", KnownPerson{UserID: "none", FactorDone: true}, false},
		{"with the code", KnownPerson{UserID: id, Code: code}, true},
		{"asked for elsewhere", KnownPerson{UserID: id, FactorDone: true}, true},
	} {
		if c.ok {
			sessions++
		}
		out, err := op.Do(ctx, &Caller{Origin: OriginREST, IP: "192.0.2.1"}, &Outside[KnownPerson]{Body: c.who})
		if (err == nil) != c.ok || (out != nil) != c.ok {
			t.Errorf("%s: %+v, %v", c.name, out, err)
		}
		var n int
		if err := f.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM auth_tokens WHERE user_id = 'u-target'`).Scan(&n); err != nil || n != sessions {
			t.Errorf("%s: %d sessions, want %d: %v", c.name, n, sessions, err)
		}
	}
}
