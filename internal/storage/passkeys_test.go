package storage_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
)

// Removing a passkey ends the sessions made with it, and the sign-ins for
// terminals that they gave, but nothing else.
func TestRemovePasskey_Ends(t *testing.T) {
	db, ctx, now := newAuthDB(t), t.Context(), time.Now().UTC()
	makeUser(t, db, "lee")
	add := func(id, givenBy string, with *storage.PasskeyUse) error {
		return db.AuthTokens().CreateSessionWith(ctx, &storage.UserSession{
			TokenID: id, SecretHash: []byte{1}, UserID: "lee", GivenBy: givenBy,
			CreatedAt: now, ExpiresAt: now.Add(time.Hour), IdleExpiresAt: now.Add(time.Hour),
		}, "x", with)
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	ends := now.Add(time.Hour)
	key := func(id string) *storage.Passkey {
		p := &storage.Passkey{ID: id, UserID: "lee", RPID: "example.com", Name: id, Credential: "{}", CreatedAt: now}
		must(db.Passkeys().Add(ctx, p, storage.Challenge{Hash: "add " + id, Ends: ends}, 10))
		return p
	}
	lost, other := key("lost"), key("other")
	for id, p := range map[string]*storage.Passkey{"ses_keep": lost, "ses_there": lost, "ses_out": lost, "ses_other": other, "ses_password": nil} {
		var with *storage.PasskeyUse
		if p != nil {
			with = &storage.PasskeyUse{Passkey: p, Credential: p.Credential, Challenge: storage.Challenge{Hash: id, Ends: ends}, At: now}
		}
		must(add(id, "", with))
		must(add("ptm_"+id[4:], id, nil))
	}
	// The device was signed out, and its command line goes on.
	must(db.AuthTokens().Revoke(ctx, "ses_out", "lee", "logout", now))

	ended, err := db.Passkeys().Remove(ctx, "lee", "lost", "ses_keep", now)
	must(err)
	slices.Sort(ended)
	if want := []string{"ptm_keep", "ptm_out", "ptm_there", "ses_there"}; !slices.Equal(ended, want) {
		t.Errorf("ended %v, want %v", ended, want)
	}
	live, err := db.AuthTokens().ListSessionsForUser(ctx, "lee")
	must(err)
	var left []string
	for _, s := range live {
		left = append(left, s.TokenID)
	}
	slices.Sort(left)
	if want := []string{"ptm_other", "ptm_password", "ses_keep", "ses_other", "ses_password"}; !slices.Equal(left, want) {
		t.Errorf("left %v, want %v", left, want)
	}
	// A code from before gives nothing any more.
	if err := add("ptm_late", "ses_there", nil); !errors.Is(err, storage.ErrGiverEnded) {
		t.Errorf("from an ended session: %v", err)
	}
}
