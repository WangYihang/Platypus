package storage_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/optoken"
	"github.com/WangYihang/Platypus/internal/storage"
)

func TestTokenProjects(t *testing.T) {
	t.Parallel()
	ctx, db := context.Background(), newAuthDB(t)
	makeUser(t, db, "alice")
	for _, id := range []string{"p1", "p2"} {
		if err := db.Projects().Create(ctx, &storage.Project{ID: id, Slug: id, Name: id, CreatedBy: "alice", CreatedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	id, secret, hash, _, err := optoken.Generate(optoken.PATPrefix)
	if err != nil {
		t.Fatal(err)
	}
	p := samplePAT(id, "alice")
	p.SecretHash, p.Projects = hash, storage.TokenProjects{}
	if db.AuthTokens().CreatePAT(ctx, p) == nil {
		t.Error("a token for no project")
	}
	p.Projects.IDs = []string{"p1", "p2"}
	if err := db.AuthTokens().CreatePAT(ctx, p); err != nil {
		t.Fatal(err)
	}

	// works checks where the token works now, as each query reads it.
	works := func(when string, all bool, ids ...string) {
		t.Helper()
		got, err := db.AuthTokens().GetPAT(ctx, id)
		if err != nil {
			t.Fatal(when, err)
		}
		list, err := db.AuthTokens().ListPATsForUser(ctx, "alice", false)
		if err != nil || len(list) != 1 {
			t.Fatal(when, list, err)
		}
		v, reason, err := db.AuthTokens().Verify(ctx, id, secret, optoken.KindPAT, time.Now())
		if err != nil || v == nil {
			t.Fatalf("%s: verify: %s, %v", when, reason, err)
		}
		for name, p := range map[string]storage.TokenProjects{
			"get": got.Projects, "list": list[0].Projects, "verify": {All: v.AllProjects, IDs: v.ProjectIDs},
		} {
			if p.All != all || !slices.Equal(p.IDs, ids) {
				t.Errorf("%s: %s: %+v", when, name, p)
			}
		}
		// A server from before the limits compares the hash like this.
		if old := optoken.Equal(optoken.Hash(secret), v.Hash); old != all {
			t.Errorf("%s: an older server accepts it: %v", when, old)
		}
		if _, reason, _ := db.AuthTokens().Verify(ctx, id, []byte("other"), optoken.KindPAT, time.Now()); reason != "invalid_secret" {
			t.Errorf("%s: another secret: %s", when, reason)
		}
	}
	change := func(projects storage.TokenProjects) {
		t.Helper()
		if err := db.AuthTokens().UpdatePAT(ctx, id, func(p *storage.PAT) error { p.Projects = projects; return nil }); err != nil {
			t.Fatal(err)
		}
	}
	works("created", false, "p1", "p2")
	change(storage.TokenProjects{All: true})
	works("opened", true)
	change(storage.TokenProjects{IDs: []string{"p2"}})
	works("limited", false, "p2")
	change(storage.TokenProjects{IDs: []string{"p1"}})
	works("moved", false, "p1")

	no := errors.New("no")
	if err := db.AuthTokens().UpdatePAT(ctx, id, func(p *storage.PAT) error { p.Projects.All = true; return no }); !errors.Is(err, no) {
		t.Error(err)
	}
	works("refused", false, "p1")
	if err := db.AuthTokens().UpdatePAT(ctx, "pat_ghost", func(*storage.PAT) error { return nil }); !errors.Is(err, storage.ErrNotFound) {
		t.Error(err)
	}
	if _, err := db.Projects().Delete(ctx, "p1"); err != nil {
		t.Fatal(err)
	}
	works("its last project deleted", false)
}

// A token from before the migration works everywhere, as it did.
func TestTokensFromBeforeProjects(t *testing.T) {
	t.Parallel()
	ctx, db := context.Background(), newAuthDB(t)
	makeUser(t, db, "alice")
	if _, err := db.ExecContext(ctx, `INSERT INTO auth_tokens (token_id, kind, secret_hash, user_id, name, created_at, expires_at, scopes)
		VALUES ('pat_old', 'pat', ?, 'alice', 'old', ?, ?, 'hosts:read')`, optoken.Hash([]byte("s")), time.Now().UTC(), time.Now().Add(time.Hour).UTC()); err != nil {
		t.Fatal(err)
	}
	v, reason, err := db.AuthTokens().Verify(ctx, "pat_old", []byte("s"), optoken.KindPAT, time.Now())
	if err != nil || v == nil || !v.AllProjects || v.ScopesEnforced {
		t.Errorf("%+v, %s, %v", v, reason, err)
	}
}

// A token that is moved to another project while it is used never has its
// old permissions there.
func TestTokenMovedWhileUsed(t *testing.T) {
	t.Parallel()
	ctx, db := context.Background(), newTestDBFile(t)
	makeUser(t, db, "alice")
	perms := map[string]string{"p1": "hosts:exec", "p2": "hosts:read"}
	for id := range perms {
		if err := db.Projects().Create(ctx, &storage.Project{ID: id, Slug: id, Name: id, CreatedBy: "alice", CreatedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	id, secret, hash, _, err := optoken.Generate(optoken.PATPrefix)
	if err != nil {
		t.Fatal(err)
	}
	p := samplePAT(id, "alice")
	p.SecretHash, p.Scopes, p.Projects = hash, []string{perms["p1"]}, storage.TokenProjects{IDs: []string{"p1"}}
	if err := db.AuthTokens().CreatePAT(ctx, p); err != nil {
		t.Fatal(err)
	}
	moved := make(chan error, 1)
	go func() {
		for i := range 300 {
			to := []string{"p2", "p1"}[i%2]
			if err := db.AuthTokens().UpdatePAT(ctx, id, func(p *storage.PAT) error {
				p.Scopes, p.Projects.IDs = []string{perms[to]}, []string{to}
				return nil
			}); err != nil {
				moved <- err
				return
			}
		}
		moved <- nil
	}()
	for {
		select {
		case err := <-moved:
			if err != nil {
				t.Error(err)
			}
			return
		default:
		}
		v, reason, err := db.AuthTokens().Verify(ctx, id, secret, optoken.KindPAT, time.Now())
		if err != nil || v == nil || len(v.ProjectIDs) != 1 {
			t.Fatalf("%+v, %s, %v", v, reason, err)
		}
		if got := v.ProjectIDs[0]; !slices.Equal(v.Scopes, []string{perms[got]}) {
			t.Fatalf("%v in %s", v.Scopes, got)
		}
	}
}
