package operations

import (
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/confirmation"
	"github.com/WangYihang/Platypus/internal/storage"
)

// justConfirmed is c with a receipt for the session of c, as a page has after
// its user confirmed who they are.
func justConfirmed(t *testing.T, db *storage.DB, c *Caller) *Caller {
	t.Helper()
	state, err := db.Users().ProofState(t.Context(), c.UserID)
	if err != nil {
		t.Fatal(err)
	}
	out := *c
	if out.TokenID == "" {
		now := time.Now().UTC()
		out.TokenID = "ses_" + c.UserID
		if err := db.AuthTokens().CreateSession(t.Context(), &storage.UserSession{
			TokenID: out.TokenID, SecretHash: []byte("x"), UserID: c.UserID, CreatedAt: now, ExpiresAt: now.Add(time.Hour), IdleExpiresAt: now.Add(time.Hour),
		}); err != nil {
			t.Fatal(err)
		}
	}
	out.Confirmation, _, err = confirmation.New(confirmation.Of{Session: out.TokenID, State: state}, "password", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return &out
}
