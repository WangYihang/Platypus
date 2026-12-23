package operations

import (
	"context"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/user"
)

// Signing in as an unknown user takes as long as with a wrong password, as it
// checks a dummy hash. That is 250 ms, against 5 ms without, so 30 ms tells
// them apart on a slow machine too.
//
// The hash is built once per process; this test builds its own before it
// starts the clock.
func TestLogin_UnknownUser_TimingFlat(t *testing.T) {
	user.SetPasswordHashCostForTest(t, 12)
	shared, own := loginDummyHash, newLoginDummyHash()
	loginDummyHash = func() string { return own }
	t.Cleanup(func() { loginDummyHash = shared })

	f := newFixture(t)
	start := time.Now()
	_, err := f.svc.Login.Do(context.Background(), &Caller{Origin: OriginREST}, &LoginRequest{Username: "nobody", Password: "x"})
	elapsed := time.Since(start)
	if KindOf(err) != apierror.CodeUnauthenticated {
		t.Fatalf("login = %v, want unauthenticated", err)
	}
	if elapsed < 30*time.Millisecond {
		t.Errorf("the login of an unknown user took %v: that tells that there is no such user (no password check ran)", elapsed)
	}
}
