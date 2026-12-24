package api

import (
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/optoken"
	"github.com/WangYihang/Platypus/internal/storage"
)

// New addresses of a token close its sockets from elsewhere, and only those:
// two may have the same token.
func TestNotify_NewAddressesCloseSockets(t *testing.T) {
	e := newNotifyEnv(t)
	id, token := e.pat(t)
	office := e.dialFrom("203.0.113.9", "office", token, false)
	elsewhere := e.dialFrom("198.51.100.1", "elsewhere", token, true)
	if err := e.db.AuthTokens().UpdatePAT(t.Context(), id, func(p *storage.PAT) error {
		p.Addresses = []string{"203.0.113.0/24"}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	e.hub.ForgetToken(id)
	elsewhere.wantClosed()
	AlertsNotifier(e.hub)(e.projA.ID)
	office.want(AlertsNotifyEvent, e.projA.ID)
}

// The end of the old secret closes the sockets that were opened with it, and
// not those of the new one.
func TestNotify_OldSecretEnds(t *testing.T) {
	e := newNotifyEnv(t)
	id, token := e.pat(t)
	old, viaTicket := e.dial("old", token, false), e.dial("old, by ticket", token, true)
	_, hash, renewed, err := optoken.NewSecret(id)
	if err != nil {
		t.Fatal(err)
	}
	tokens, any := e.db.AuthTokens(), func(*storage.PAT) error { return nil }
	if err := tokens.NewPATSecret(t.Context(), id, storage.NewSecret{Hash: hash, OldUntil: time.Now().Add(time.Hour)}, any); err != nil {
		t.Fatal(err)
	}
	e.verifier.Invalidate(id)
	current := e.dial("new", renewed, false)
	AlertsNotifier(e.hub)(e.projA.ID)
	for _, c := range []*notifyClient{old, viaTicket, current} {
		c.want(AlertsNotifyEvent, e.projA.ID)
	}
	if err := tokens.EndOldPATSecret(t.Context(), id, time.Now()); err != nil {
		t.Fatal(err)
	}
	e.verifier.Invalidate(id)
	old.wantClosed()
	viaTicket.wantClosed()
	AlertsNotifier(e.hub)(e.projA.ID)
	current.want(AlertsNotifyEvent, e.projA.ID)
}

// pat is a personal access token of alice.
func (e *notifyEnv) pat(t *testing.T) (id, token string) {
	t.Helper()
	id, _, hash, token, err := optoken.Generate(optoken.PATPrefix)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if err := e.db.AuthTokens().CreatePAT(t.Context(), &storage.PAT{
		TokenID: id, SecretHash: hash, UserID: e.alice.ID, Name: "n", Scopes: []string{"hosts:read"}, ScopesEnforced: true,
		Projects: storage.TokenProjects{All: true}, CreatedAt: now, ExpiresAt: now.Add(time.Hour),
	}); err != nil {
		t.Fatal(err)
	}
	return id, token
}
