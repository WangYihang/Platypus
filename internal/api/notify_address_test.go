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
