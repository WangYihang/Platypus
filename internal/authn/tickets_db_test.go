package authn_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/authn"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
)

// During a rolling update a server from before the limits may redeem the
// ticket. It would ignore the projects, so it must not be able to read it.
func TestTicketOfLimitedToken(t *testing.T) {
	db := storagetest.OpenDB(t)
	tickets := authn.NewDBTickets(db)
	for _, c := range []struct {
		name     string
		p        authn.Principal
		readable bool
	}{
		{"session", authn.Principal{Kind: authn.PrincipalUser, UserID: "u"}, true},
		{"token", authn.Principal{Kind: authn.PrincipalPATKind, TokenID: "pat_a", Projects: storage.TokenProjects{All: true}}, true},
		{"limited token", authn.Principal{Kind: authn.PrincipalPATKind, TokenID: "pat_b", Projects: storage.TokenProjects{IDs: []string{"p1"}}}, false},
		{"token for an address", authn.Principal{Kind: authn.PrincipalPATKind, TokenID: "pat_c", Projects: storage.TokenProjects{All: true}, Addresses: []string{"::1"}}, false},
	} {
		ticket, err := tickets.IssueFor(&c.p)
		if err != nil {
			t.Fatal(err)
		}
		var raw string
		if err := db.QueryRowContext(t.Context(), `SELECT principal FROM ws_tickets`).Scan(&raw); err != nil {
			t.Fatal(err)
		}
		var old struct{ UserID, TokenID string }
		if err := json.Unmarshal([]byte(raw), &old); (err == nil) != c.readable {
			t.Errorf("%s: an older server reads %s: %v", c.name, raw, err)
		}
		if got, ok := tickets.ConsumePrincipal(ticket); !ok || !reflect.DeepEqual(got, &c.p) {
			t.Errorf("%s: %+v, %v", c.name, got, ok)
		}
	}
}

// A server of v2.3.0 beside this one stored tickets that name no user, for the
// secret of the first start. They open nothing.
func TestTicketWithoutAUser(t *testing.T) {
	db := storagetest.OpenDB(t)
	sum := sha256.Sum256([]byte("ticket"))
	if err := db.WSTickets().Insert(t.Context(), hex.EncodeToString(sum[:]), "", "", "", time.Now().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if p, ok := authn.NewDBTickets(db).ConsumePrincipal("ticket"); ok || p != nil {
		t.Errorf("%+v, %v", p, ok)
	}
}
