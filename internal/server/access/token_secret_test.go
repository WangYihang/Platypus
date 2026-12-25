package access

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/optoken"
	"github.com/WangYihang/Platypus/internal/storage"
)

type newSecret struct {
	TokenID   string `json:"token_id"`
	Token     string
	ExpiresAt time.Time  `json:"expires_at"`
	OldSecret *oldSecret `json:"old_secret"`
}

type oldSecret struct {
	Until      time.Time
	LastUsedAt *time.Time `json:"last_used_at"`
}

// secretScene is a token of root, asked for new secrets in a session.
type secretScene struct {
	*accessServer
	token, path, owner string
}

func newSecretScene(t *testing.T) *secretScene {
	s := newAccessServer(t)
	return s.secretsOf(t, 0)
}

// secretsOf is a new token of root that works so long, 90 days for 0.
func (s *accessServer) secretsOf(t *testing.T, seconds int) *secretScene {
	t.Helper()
	owner := s.sessionOf(t, s.root.ID)
	var made newSecret
	must(t, json.Unmarshal(s.do(http.MethodPost, "/api/v1/account/pat", owner,
		fmt.Sprintf(`{"name":"renewed","scopes":["hosts:read"],"ttl_seconds":%d}`, seconds)).Body.Bytes(), &made))
	return &secretScene{s, made.Token, "/api/v1/account/pat/" + made.TokenID, owner}
}

func (s *secretScene) renew(t *testing.T, body string) (out newSecret) {
	t.Helper()
	w := s.do(http.MethodPost, s.path+"/secret", s.owner, body)
	if w.Code != http.StatusOK {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	must(t, json.Unmarshal(w.Body.Bytes(), &out))
	return out
}

// wantWork checks which of the secrets work, twice: the second time they come
// from the cache.
func (s *secretScene) wantWork(t *testing.T, what string, want map[string]bool) {
	t.Helper()
	for range 2 {
		for token, works := range want {
			if code := s.do(http.MethodGet, "/api/v1/projects", token, "").Code; (code == http.StatusOK) != works {
				t.Errorf("%s: %d where works is %v", what, code, works)
			}
		}
	}
}

func (s *secretScene) old(t *testing.T) *oldSecret {
	t.Helper()
	var out newSecret
	s.get(t, s.path, s.owner, &out)
	return out.OldSecret
}

func TestNewSecret(t *testing.T) {
	s := newSecretScene(t)
	before, err := s.db.AuthTokens().GetPAT(t.Context(), tokenIDOf(t, s.token))
	must(t, err)
	s.wantWork(t, "before", map[string]bool{s.token: true})

	second := s.renew(t, "")
	if second.TokenID != before.TokenID || !second.ExpiresAt.Equal(before.ExpiresAt) || second.Token == s.token {
		t.Errorf("%+v", second)
	}
	if d := time.Until(second.OldSecret.Until); d < 23*time.Hour || d > 24*time.Hour {
		t.Errorf("the old secret works for %s", d)
	}
	if s.old(t).LastUsedAt != nil {
		t.Error("the old secret was not used since")
	}
	// Also if the new secret was used from here a moment ago.
	s.wantWork(t, "both", map[string]bool{second.Token: true, s.token: true})
	for i := 0; s.old(t).LastUsedAt == nil; i++ {
		if time.Sleep(20 * time.Millisecond); i > 100 {
			t.Fatal("no use of the old secret")
		}
	}

	third := s.renew(t, `{"old_secret_seconds":3600}`)
	s.wantWork(t, "never three", map[string]bool{s.token: false, second.Token: true, third.Token: true})

	for range 2 { // the second time there is none
		if w := s.do(http.MethodDelete, s.path+"/old_secret", s.owner, ""); w.Code != http.StatusNoContent {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
	}
	s.wantWork(t, "ended", map[string]bool{second.Token: false, third.Token: true})
	if s.old(t) != nil {
		t.Error("an old secret that ended is shown")
	}

	fourth := s.renew(t, `{"old_secret_seconds":0}`)
	if fourth.OldSecret != nil {
		t.Errorf("%+v", fourth.OldSecret)
	}
	s.wantWork(t, "at once", map[string]bool{third.Token: false, fourth.Token: true})

	fifth := s.renew(t, "")
	s.do(http.MethodDelete, s.path, s.owner, "")
	s.wantWork(t, "revoked", map[string]bool{fourth.Token: false, fifth.Token: false})
	if w := s.do(http.MethodPost, s.path+"/secret", s.owner, ""); w.Code != http.StatusConflict {
		t.Errorf("of a revoked token: %d %s", w.Code, w.Body)
	}
}

// The limits of a token hold for both of its secrets, also those that come
// after the new one, and nothing else of an older token changes.
func TestNewSecretKeepsTheLimits(t *testing.T) {
	s := newSecretScene(t)
	s.allowFrom(t, s.token, "203.0.113.0/24")
	second := s.renew(t, "").Token
	for _, addresses := range [][]string{{"203.0.113.0/24"}, {"203.0.113.9"}, nil, {"203.0.113.0/24"}} {
		s.allowFrom(t, s.token, addresses...)
		for i, token := range []string{s.token, second} {
			for from, want := range map[string]bool{office: true, elsewhere: addresses == nil} {
				if code := s.from(from, http.MethodGet, "/api/v1/projects", token, "").Code; (code == http.StatusOK) != want {
					t.Errorf("%v: secret %d from %s: %d", addresses, i+1, from, code)
				}
			}
		}
	}
	id := "pat_older"
	now := time.Now()
	must(t, s.db.AuthTokens().CreatePAT(t.Context(), &storage.PAT{
		TokenID: id, SecretHash: make([]byte, 32), UserID: s.root.ID, Name: "older", Scopes: []string{"hosts:read"},
		Projects: storage.TokenProjects{All: true}, CreatedAt: now, ExpiresAt: now.Add(time.Hour),
	}))
	if w := s.do(http.MethodPost, "/api/v1/account/pat/"+id+"/secret", s.owner, ""); w.Code != http.StatusOK {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if p, err := s.db.AuthTokens().GetPAT(t.Context(), id); err != nil || p.ScopesEnforced {
		t.Errorf("%+v, %v", p, err)
	}
	// It can do more than its scopes say, so it gets no new end until they bind.
	newEnd := func() int {
		return s.do(http.MethodPost, "/api/v1/account/pat/"+id+"/secret", s.owner, `{"expires_in_days":30}`).Code
	}
	if code := newEnd(); code != http.StatusConflict {
		t.Errorf("new end of an older token: %d", code)
	}
	if p, err := s.db.AuthTokens().GetPAT(t.Context(), id); err != nil || time.Until(p.ExpiresAt) > time.Hour {
		t.Errorf("%+v, %v", p, err)
	}
	if w := s.do(http.MethodPut, "/api/v1/account/pat/"+id, s.owner, `{"version":1,"kind":"token","name":"older","projects":"all","permissions":["hosts:read"]}`); w.Code != http.StatusOK {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if code := newEnd(); code != http.StatusOK {
		t.Errorf("new end after saving: %d", code)
	}
}

func TestNewSecretRefused(t *testing.T) {
	s := newSecretScene(t)
	other := s.session(t, "other", "viewer", s.here.id, "viewer")
	for _, c := range []struct {
		method, path, as, body string
		code                   int
	}{
		{http.MethodPost, "/secret", s.token, "", http.StatusForbidden},
		{http.MethodDelete, "/old_secret", s.token, "", http.StatusForbidden},
		{http.MethodPost, "/secret", other, "", http.StatusNotFound},
		{http.MethodDelete, "/old_secret", other, "", http.StatusNotFound},
		{http.MethodPost, "/secret", s.owner, `{"old_secret_seconds":604801}`, http.StatusBadRequest},
		{http.MethodPost, "/secret", s.owner, `{"old_secret_seconds":-1}`, http.StatusBadRequest},
		{http.MethodPost, "/secret", s.owner, `{"old_secret_seconds":"1h"}`, http.StatusBadRequest},
	} {
		if w := s.do(c.method, s.path+c.path, c.as, c.body); w.Code != c.code {
			t.Errorf("%s %s %s: %d %s", c.method, c.path, c.body, w.Code, w.Body)
		}
	}
	s.wantWork(t, "after refused calls", map[string]bool{s.token: true})
}

// An old secret that ended at once is also refused where the clock is behind.
func TestOldSecretEndsForEveryClock(t *testing.T) {
	s := newSecretScene(t)
	id := tokenIDOf(t, s.token)
	refused := func(what, token string) {
		t.Helper()
		_, secret, err := optoken.Parse(token, optoken.PATPrefix)
		must(t, err)
		if _, reason, err := s.db.AuthTokens().Verify(t.Context(), id, secret, optoken.KindPAT, time.Now().Add(-10*time.Minute)); err != nil || reason != "invalid_secret" {
			t.Errorf("%s: %s, %v", what, reason, err)
		}
	}
	second := s.renew(t, `{"old_secret_seconds":0}`)
	refused("no time for the old one", s.token)
	s.renew(t, "")
	s.do(http.MethodDelete, s.path+"/old_secret", s.owner, "")
	refused("ended", second.Token)
}

// The audit log says that there is a new secret and until when the old one
// works, but has neither.
func TestNewSecretIsRecorded(t *testing.T) {
	s := newSecretScene(t)
	made := s.renew(t, "")
	s.do(http.MethodDelete, s.path+"/old_secret", s.owner, "")
	var rows []*storage.Activity
	for i := 0; len(rows) < 2 && i < 100; i++ {
		time.Sleep(20 * time.Millisecond)
		var err error
		rows, _, err = s.db.Activities().List(t.Context(), storage.AllHosts(), storage.ActivityFilter{Actions: []string{"pat.new_secret", "pat.end_old_secret"}})
		must(t, err)
	}
	if len(rows) != 2 {
		t.Fatalf("%d rows", len(rows))
	}
	_, secret, _ := strings.Cut(made.Token, ".")
	for _, r := range rows {
		if r.TargetID != made.TokenID || strings.Contains(r.Meta, secret) || r.Action == "pat.new_secret" && !strings.Contains(r.Meta, "old_secret_until") {
			t.Errorf("%+v", r)
		}
	}
}

// A new secret can come with a new end, within the bounds of a new token. The
// old one does not work longer than it would have.
func TestNewSecretWithANewEnd(t *testing.T) {
	s := newAccessServer(t).secretsOf(t, 3600)
	in := func(what string, at time.Time, want time.Duration) {
		t.Helper()
		if d := time.Until(at) - want; d < -time.Minute || d > time.Minute {
			t.Errorf("%s: %s, want in %s", what, at, want)
		}
	}
	for _, days := range []string{"0", "-1", "366", `"30"`} {
		if w := s.do(http.MethodPost, s.path+"/secret", s.owner, `{"expires_in_days":`+days+`}`); w.Code != http.StatusBadRequest {
			t.Errorf("%s days: %d %s", days, w.Code, w.Body)
		}
	}
	kept := s.renew(t, "")
	in("kept end", kept.ExpiresAt, time.Hour)
	in("old secret of a kept end", kept.OldSecret.Until, time.Hour)

	later := s.renew(t, `{"expires_in_days":365}`)
	in("later end", later.ExpiresAt, 365*24*time.Hour)
	in("old secret of a later end", later.OldSecret.Until, time.Hour)
	s.wantWork(t, "later", map[string]bool{s.token: false, kept.Token: true, later.Token: true})

	sooner := s.renew(t, `{"expires_in_days":1,"old_secret_seconds":604800}`)
	in("sooner end", sooner.ExpiresAt, 24*time.Hour)
	in("old secret of a sooner end", sooner.OldSecret.Until, 24*time.Hour)
}
