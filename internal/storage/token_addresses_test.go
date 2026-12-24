package storage_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/optoken"
	"github.com/WangYihang/Platypus/internal/storage"
)

// The addresses of a token are kept, and a server that does not know them
// refuses it, whatever other limit the token has.
func TestTokenAddresses(t *testing.T) {
	t.Parallel()
	ctx, db := context.Background(), newAuthDB(t)
	makeUser(t, db, "alice")
	if err := db.Projects().Create(ctx, &storage.Project{ID: "p1", Slug: "p1", Name: "p1", CreatedBy: "alice", CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	id, secret, hash, _, err := optoken.Generate(optoken.PATPrefix)
	if err != nil {
		t.Fatal(err)
	}
	office := []string{"2001:db8::/32", "203.0.113.0/24"}
	p := samplePAT(id, "alice")
	p.SecretHash, p.Projects, p.Addresses = hash, storage.TokenProjects{All: true}, office
	if err := db.AuthTokens().CreatePAT(ctx, p); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		projects  storage.TokenProjects
		addresses []string
	}{
		{storage.TokenProjects{All: true}, office},
		{storage.TokenProjects{IDs: []string{"p1"}}, office},
		{storage.TokenProjects{IDs: []string{"p1"}}, nil},
		{storage.TokenProjects{IDs: []string{"p1"}}, office[:1]},
		{storage.TokenProjects{All: true}, nil},
	} {
		if err := db.AuthTokens().UpdatePAT(ctx, id, func(p *storage.PAT) error {
			p.Projects, p.Addresses = c.projects, c.addresses
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		got, err := db.AuthTokens().GetPAT(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		v, reason, err := db.AuthTokens().Verify(ctx, id, secret, optoken.KindPAT, time.Now())
		if err != nil || v == nil {
			t.Fatalf("%+v: verify: %s, %v", c, reason, err)
		}
		if !slices.Equal(got.Addresses, c.addresses) || !slices.Equal(v.Addresses, c.addresses) {
			t.Errorf("%+v: %v, verified %v", c, got.Addresses, v.Addresses)
		}
		// What servers compare that know no limits, and only projects.
		oldest := optoken.Matches(secret, v.Hash, "")
		older := optoken.Matches(secret, v.Hash, optoken.MarkFor(c.projects.All, nil))
		if older != (len(c.addresses) == 0) || oldest != (older && c.projects.All) {
			t.Errorf("%+v: accepted by an older server: %v, by an even older one: %v", c, older, oldest)
		}
	}
}

// The notes of two uses may be written in the wrong order.
func TestLastUseStays(t *testing.T) {
	t.Parallel()
	ctx, db := context.Background(), newAuthDB(t)
	makeUser(t, db, "alice")
	if err := db.AuthTokens().CreatePAT(ctx, samplePAT("pat_a", "alice")); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for _, use := range []struct {
		from string
		at   time.Time
	}{{"192.0.2.2", now}, {"192.0.2.1", now.Add(-time.Millisecond)}} {
		if err := db.AuthTokens().TouchLastUsed(ctx, "pat_a", use.from, "", nil, use.at); err != nil {
			t.Fatal(err)
		}
	}
	if p, err := db.AuthTokens().GetPAT(ctx, "pat_a"); err != nil || p.LastUsedIP != "192.0.2.2" {
		t.Errorf("%+v, %v", p, err)
	}
}
