package access

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/confirmation"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
	"github.com/WangYihang/Platypus/internal/utils/config"
)

// tokenScene is a user with a session and tokens, on a server.
type tokenScene struct {
	*accessServer
	owner string
}

func newTokenScene(t *testing.T) *tokenScene {
	t.Helper()
	s := newAccessServer(t)
	return &tokenScene{s, s.sessionOf(t, s.root.ID)}
}

// limited is a token with few rights: its id.
func (s *tokenScene) limited(t *testing.T, addresses ...string) string {
	t.Helper()
	doc := map[string]any{
		"version": 1, "kind": "token", "name": "ci", "projects": []string{"here"}, "permissions": []string{"hosts:read"},
	}
	if len(addresses) > 0 {
		doc["addresses"] = addresses
	}
	raw, _ := json.Marshal(doc)
	var made struct {
		TokenID string `json:"token_id"`
	}
	w := s.do(http.MethodPost, "/api/v1/account/pat", s.owner, string(raw))
	must(t, json.Unmarshal(w.Body.Bytes(), &made))
	if made.TokenID == "" {
		t.Fatalf("make a token: %d %s", w.Code, w.Body)
	}
	return made.TokenID
}

func (s *tokenScene) with(method, path, body, receipt string) *httptest.ResponseRecorder {
	return s.doWith(method, path, s.owner, body, http.Header{confirmation.Header: {receipt}})
}

func (s *tokenScene) receipt(t *testing.T, body string) string {
	t.Helper()
	var out struct{ Confirmation string }
	w := s.do(http.MethodPost, "/api/v1/account/confirm", s.owner, body)
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	if w.Code != http.StatusOK || out.Confirmation == "" {
		t.Fatalf("confirm: %d %s", w.Code, w.Body)
	}
	return out.Confirmation
}

func refusedForProof(w *httptest.ResponseRecorder) bool {
	return w.Code == http.StatusForbidden && strings.Contains(w.Body.String(), `"confirmation_required"`)
}

func tokenDoc(name, projects, permissions, more string) string {
	return `{"version":1,"kind":"token","name":"` + name + `","projects":` + projects + `,"permissions":` + permissions + more + `}`
}

// What makes a token, or one more powerful, takes a receipt of the session.
// Everything else about tokens does not.
func TestTokensTakeProof(t *testing.T) {
	const net, inside = `,"addresses":["203.0.113.0/24"]`, `,"addresses":["203.0.113.8/32"]`
	here := `["here"]`
	for name, tc := range map[string]struct {
		asks bool
		call func(t *testing.T, s *tokenScene) (method, path, body string)
	}{
		"a new token": {true, func(*testing.T, *tokenScene) (string, string, string) {
			return http.MethodPost, "/api/v1/account/pat", `{"name":"x","scopes":["hosts:read"]}`
		}},
		"a new token as a document": {true, func(*testing.T, *tokenScene) (string, string, string) {
			return http.MethodPost, "/api/v1/account/pat", tokenDoc("x", `"all"`, `["hosts:read"]`, "")
		}},
		"a code for the command line": {true, func(*testing.T, *tokenScene) (string, string, string) {
			return http.MethodPost, "/api/v1/account/cli-codes", `{"name":"x","scopes":["hosts:read"]}`
		}},
		"a code for its terminals": {true, func(*testing.T, *tokenScene) (string, string, string) {
			return http.MethodPost, "/api/v1/account/terminal-codes", `{"name":"x"}`
		}},
		"a new secret": {true, func(t *testing.T, s *tokenScene) (string, string, string) {
			return http.MethodPost, "/api/v1/account/pat/" + s.limited(t) + "/secret", `{"old_secret_seconds":0}`
		}},
		"one more permission": {true, func(t *testing.T, s *tokenScene) (string, string, string) {
			return http.MethodPut, "/api/v1/account/pat/" + s.limited(t), tokenDoc("ci", here, `["hosts:read","hosts:exec"]`, "")
		}},
		"another permission instead": {true, func(t *testing.T, s *tokenScene) (string, string, string) {
			return http.MethodPut, "/api/v1/account/pat/" + s.limited(t), tokenDoc("ci", here, `["files:read"]`, "")
		}},
		"one more project": {true, func(t *testing.T, s *tokenScene) (string, string, string) {
			return http.MethodPut, "/api/v1/account/pat/" + s.limited(t), tokenDoc("ci", `["here","there"]`, `["hosts:read"]`, "")
		}},
		"all projects": {true, func(t *testing.T, s *tokenScene) (string, string, string) {
			return http.MethodPut, "/api/v1/account/pat/" + s.limited(t), tokenDoc("ci", `"all"`, `["hosts:read"]`, "")
		}},
		"any address": {true, func(t *testing.T, s *tokenScene) (string, string, string) {
			return http.MethodPut, "/api/v1/account/pat/" + s.limited(t, "203.0.113.0/24"), tokenDoc("ci", here, `["hosts:read"]`, "")
		}},
		"another address": {true, func(t *testing.T, s *tokenScene) (string, string, string) {
			return http.MethodPut, "/api/v1/account/pat/" + s.limited(t, "198.51.100.0/24"), tokenDoc("ci", here, `["hosts:read"]`, net)
		}},
		"a network inside of the one before": {true, func(t *testing.T, s *tokenScene) (string, string, string) {
			return http.MethodPut, "/api/v1/account/pat/" + s.limited(t, "203.0.113.0/24"), tokenDoc("ci", here, `["hosts:read"]`, inside)
		}},

		"looking at tokens": {false, func(*testing.T, *tokenScene) (string, string, string) {
			return http.MethodGet, "/api/v1/account/pat", ""
		}},
		"another name and description": {false, func(t *testing.T, s *tokenScene) (string, string, string) {
			return http.MethodPut, "/api/v1/account/pat/" + s.limited(t), tokenDoc("new name", here, `["hosts:read"]`, `,"description":"d"`)
		}},
		"no permission any more": {false, func(t *testing.T, s *tokenScene) (string, string, string) {
			w := s.do(http.MethodPost, "/api/v1/account/pat", s.owner, tokenDoc("ci", `"all"`, `["hosts:read","hosts:exec"]`, ""))
			var made struct {
				TokenID string `json:"token_id"`
			}
			must(t, json.Unmarshal(w.Body.Bytes(), &made))
			return http.MethodPut, "/api/v1/account/pat/" + made.TokenID, tokenDoc("ci", here, `["hosts:read"]`, "")
		}},
		"only from one address": {false, func(t *testing.T, s *tokenScene) (string, string, string) {
			return http.MethodPut, "/api/v1/account/pat/" + s.limited(t), tokenDoc("ci", here, `["hosts:read"]`, net)
		}},
		"the end of the old secret": {false, func(t *testing.T, s *tokenScene) (string, string, string) {
			return http.MethodDelete, "/api/v1/account/pat/" + s.limited(t) + "/old_secret", ""
		}},
		"revoking": {false, func(t *testing.T, s *tokenScene) (string, string, string) {
			return http.MethodDelete, "/api/v1/account/pat/" + s.limited(t), ""
		}},
	} {
		t.Run(name, func(t *testing.T) {
			s := newTokenScene(t)
			method, path, body := tc.call(t, s)
			before := s.patsOf(t)
			w := s.with(method, path, body, "")
			if refusedForProof(w) != tc.asks {
				t.Fatalf("without a receipt: %d %s", w.Code, w.Body)
			}
			if !tc.asks {
				if w.Code >= 300 {
					t.Errorf("%d %s", w.Code, w.Body)
				}
				return
			}
			of, err := s.receiptOf(s.owner)
			must(t, err)
			other, _, err := confirmation.New(confirmation.Of{Session: "another", State: of.State}, "password", time.Now())
			must(t, err)
			old, _, err := confirmation.New(of, "password", time.Now().Add(-confirmation.Lasts-time.Second))
			must(t, err)
			for what, receipt := range map[string]string{"of another session": other, "too old": old, "made up": "abc"} {
				if w := s.with(method, path, body, receipt); !refusedForProof(w) {
					t.Errorf("a receipt %s: %d %s", what, w.Code, w.Body)
				}
			}
			// Nothing takes the password itself, so that there is one place that counts wrong ones.
			if strings.HasSuffix(body, "}") && method != http.MethodPut {
				if w := s.with(method, path, strings.TrimSuffix(body, "}")+","+proof(accountPassword, "")+"}", ""); w.Code < 400 {
					t.Errorf("the password in the body: %d %s", w.Code, w.Body)
				}
			}
			if after := s.patsOf(t); after != before {
				t.Errorf("a refused call changed something:\n%s\n%s", before, after)
			}
			if w := s.with(method, path, body, s.receipt(t, "{"+proof(accountPassword, "")+"}")); w.Code >= 300 {
				t.Errorf("with a receipt: %d %s", w.Code, w.Body)
			}
		})
	}
}

func (s *tokenScene) patsOf(t *testing.T) string {
	t.Helper()
	return s.do(http.MethodGet, "/api/v1/account/pat", s.owner, "").Body.String()
}

// One answer counts for several tokens, but for nothing else, and not after the
// session.
func TestReceiptIsForTokensOnly(t *testing.T) {
	s := newTokenScene(t)
	receipt := s.receipt(t, "{"+proof(accountPassword, "")+"}")
	for range 3 {
		if w := s.with(http.MethodPost, "/api/v1/account/pat", `{"name":"x","scopes":["hosts:read"]}`, receipt); w.Code != http.StatusCreated {
			t.Fatalf("a token: %d %s", w.Code, w.Body)
		}
	}
	s.session(t, "lee", "viewer", "", "")
	for what, call := range map[string][3]string{
		"an administrator": {http.MethodPatch, "/api/v1/users/u-lee", `{"role":"admin"}`},
		"a backup":         {http.MethodPost, "/api/v1/admin/backup/file", `{"password":"long enough for this"}`},
		"another receipt":  {http.MethodPost, "/api/v1/account/confirm", `{}`},
	} {
		if w := s.with(call[0], call[1], call[2], receipt); !refusedForProof(w) {
			t.Errorf("%s: %d %s", what, w.Code, w.Body)
		}
	}
	s.do(http.MethodPost, "/api/v1/auth/logout", s.owner, "")
	if w := s.with(http.MethodPost, "/api/v1/account/pat", `{"name":"x"}`, receipt); w.Code != http.StatusUnauthorized {
		t.Errorf("after signing out: %d %s", w.Code, w.Body)
	}
	if w := s.do(http.MethodPost, "/api/v1/account/confirm", s.token(t, s.root.ID, s.permissions(t)...), "{"+proof(accountPassword, "")+"}"); w.Code != http.StatusForbidden || refusedForProof(w) {
		t.Errorf("an access token confirms: %d %s", w.Code, w.Body)
	}
}

// A receipt ends with what it was made for: the password and the second factors
// of the user, also when the session goes on.
func TestReceiptEndsWithThePassword(t *testing.T) {
	const newPassword = "another long password"
	for name, change := range map[string]func(t *testing.T, s *tokenScene){
		"another password": func(t *testing.T, s *tokenScene) {
			if w := s.do(http.MethodPatch, "/api/v1/auth/password", s.owner, `{"old_password":"`+accountPassword+`","new_password":"`+newPassword+`"}`); w.Code >= 300 {
				t.Fatalf("%d %s", w.Code, w.Body)
			}
		},
		"an app": func(t *testing.T, s *tokenScene) { s.giveSecondFactor(t, s.root.ID) },
		"another password hash": func(t *testing.T, s *tokenScene) {
			hash, err := user.HashPassword(accountPassword)
			must(t, err)
			must(t, s.db.Users().UpdatePasswordHash(t.Context(), s.root.ID, hash))
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := newTokenScene(t)
			receipt := s.receipt(t, "{"+proof(accountPassword, "")+"}")
			call := func() *httptest.ResponseRecorder {
				return s.with(http.MethodPost, "/api/v1/account/pat", `{"name":"x","scopes":["hosts:read"]}`, receipt)
			}
			if w := call(); w.Code != http.StatusCreated {
				t.Fatalf("before: %d %s", w.Code, w.Body)
			}
			change(t, s)
			if w := call(); !refusedForProof(w) {
				t.Errorf("after: %d %s", w.Code, w.Body)
			}
		})
	}
}

// The name of a token or a code is one line, so what is kept behind the name of
// a code cannot come from it.
func TestTokenNamesAreOneLine(t *testing.T) {
	s := newTokenScene(t)
	id := s.limited(t)
	for _, name := range []string{`x\npassword`, `x\rpassword`, `x\u0000`, `x\u001b[2J`, `x\u0085y`, `x\u2028y`} {
		body := `{"name":"` + name + `","scopes":["hosts:read"]}`
		document := `{"version":1,"kind":"token","name":"` + name + `","projects":["here"],"permissions":["hosts:read"]}`
		for _, call := range [][2]string{
			{"pat", body}, {"pat", document}, {"cli-codes", body}, {"terminal-codes", `{"name":"` + name + `"}`},
		} {
			path := "/api/v1/account/" + call[0]
			if w := s.do(http.MethodPost, path, s.owner, call[1]); w.Code != http.StatusBadRequest && w.Code != http.StatusUnprocessableEntity {
				t.Errorf("%s %s: %d %s", path, name, w.Code, w.Body)
			}
		}
		if w := s.do(http.MethodPut, "/api/v1/account/pat/"+id, s.owner, document); w.Code < 400 {
			t.Errorf("rename to %s: %d %s", name, w.Code, w.Body)
		}
	}
	if w := s.do(http.MethodPost, "/api/v1/account/terminal-codes", s.owner, `{"name":"笔记本 café"}`); w.Code != http.StatusCreated {
		t.Errorf("a good name: %d %s", w.Code, w.Body)
	}
}

// Each way to confirm, and signing in, is in the activity log with what it was
// for; what was typed is not.
func TestConfirmedWithIsRecorded(t *testing.T) {
	s := newTokenScene(t)
	var want []string
	issue := func(with, receipt string) {
		t.Helper()
		if w := s.with(http.MethodPost, "/api/v1/account/pat", `{"name":"x","scopes":["hosts:read"]}`, receipt); w.Code != http.StatusCreated {
			t.Fatalf("a token: %d %s", w.Code, w.Body)
		}
		want = append(want, "pat.issue success x "+with+" ")
	}
	issue("password", s.receipt(t, "{"+proof(accountPassword, "")+"}"))

	if w := s.do(http.MethodPost, "/api/v1/account/confirm", s.owner, "{"+proof("not my password", "")+"}"); !refusedForProof(w) {
		t.Errorf("a wrong password: %d %s", w.Code, w.Body)
	}
	want = append(want, "user.confirm denied   ")
	for _, what := range operations.ConfirmFor[:2] {
		if w := s.do(http.MethodPost, "/api/v1/account/confirm", s.owner, `{"for":"`+what+`",`+proof("not my password", "")+"}"); !refusedForProof(w) {
			t.Errorf("a wrong password for %s: %d %s", what, w.Code, w.Body)
		}
		want = append(want, "user.confirm denied   "+what)
	}
	if w := s.do(http.MethodPost, "/api/v1/account/confirm", s.owner, `{"for":"fun",`+proof(accountPassword, "")+"}"); w.Code != http.StatusBadRequest {
		t.Errorf("for something else: %d %s", w.Code, w.Body)
	}
	want = append(want, "user.confirm error   ")

	// The codes carry it to what is made with them.
	for _, of := range [][2]string{{"cli-codes", "pat.issue"}, {"terminal-codes", "user.terminal_sign_in"}} {
		var code struct{ Code string }
		w := s.with(http.MethodPost, "/api/v1/account/"+of[0], `{"name":"on laptop"}`, s.receipt(t, "{"+proof(accountPassword, "")+"}"))
		must(t, json.Unmarshal(w.Body.Bytes(), &code))
		if w := s.do(http.MethodPost, "/api/v1/auth/"+of[0]+"/exchange", "", `{"code":"`+code.Code+`"}`); w.Code != http.StatusCreated {
			t.Fatalf("%s: %d %s", of[0], w.Code, w.Body)
		}
		want = append(want, of[1]+" success on laptop password ")
	}

	secret := s.giveSecondFactor(t, s.root.ID)
	if w := s.do(http.MethodPost, "/api/v1/account/confirm", s.owner, "{"+proof(accountPassword, "")+"}"); !refusedForProof(w) {
		t.Errorf("without the code: %d %s", w.Code, w.Body)
	}
	issue("password_and_code", s.receipt(t, "{"+proof(accountPassword, codeOf(t, secret, 0))+"}"))

	// Signing in is as good.
	var in struct {
		Token        string `json:"session_token"`
		Confirmation string
	}
	w := s.do(http.MethodPost, "/api/v1/auth/login", "", `{"username":"`+s.root.Username+`","password":"`+accountPassword+`","code":"`+codeOf(t, secret, 1)+`"}`)
	must(t, json.Unmarshal(w.Body.Bytes(), &in))
	s.owner = in.Token
	issue("password_and_code", in.Confirmation)

	log := s.activities(t)
	if slices.ContainsFunc([]string{accountPassword, "not my password", in.Confirmation}, func(secret string) bool { return strings.Contains(log, secret) }) {
		t.Error("a password or receipt is in the activity log")
	}
	rows, _, err := s.db.Activities().List(t.Context(), storage.AllHosts(), storage.ActivityFilter{Actions: []string{"pat.issue", "user.confirm", "user.terminal_sign_in"}})
	must(t, err)
	var got []string
	for _, row := range slices.Backward(rows) {
		var meta struct {
			Name          string
			ConfirmedWith string `json:"confirmed_with"`
			For           string
		}
		_ = json.Unmarshal([]byte(row.Meta), &meta) // a refusal has none
		got = append(got, row.Action+" "+row.Outcome+" "+meta.Name+" "+meta.ConfirmedWith+" "+meta.For)
	}
	if !slices.Equal(got, want) {
		t.Errorf("the activity log has\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// A passkey is as good as the password, also when another replica takes the
// receipt; an answer of a passkey counts once.
func TestPasskeyConfirmsTokens(t *testing.T) {
	s := newPasskeyServer(t)
	other := &accessServer{db: s.db, root: s.root}
	other.run(t, t.TempDir(), &config.Options{ExternalAddr: passkeyHost + ":443"})
	a := newAuthenticator(t)
	s.addPasskey(t, s.sessionOf(t, s.root.ID), a)
	_, owner := s.signInWith(t, a)
	answer := map[string]any{"passkey": a.get(t, s.passkeyOptions(t, "/account/passkeys/confirm", owner))}
	code, body := s.send(t, http.MethodPost, "/account/confirm", owner, answer)
	var out struct{ Confirmation string }
	must(t, json.Unmarshal(body, &out))
	if code != http.StatusOK {
		t.Fatalf("confirm: %d %s", code, body)
	}
	for name, server := range map[string]*accessServer{"this replica": s, "the other": other} {
		on := &tokenScene{server, owner}
		if w := on.with(http.MethodPost, "/api/v1/account/pat", `{"name":"x","scopes":["hosts:read"]}`, out.Confirmation); w.Code != http.StatusCreated {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}
	if code, body := s.send(t, http.MethodPost, "/account/confirm", owner, answer); code != http.StatusForbidden {
		t.Errorf("the same answer again: %d %s", code, body)
	}
	if log := s.activities(t); strings.Count(log, `"confirmed_with":"passkey"`) < 2 {
		t.Errorf("the activity log does not say that it was a passkey:\n%s", log)
	}
}

// Whoever takes a permission away while somebody else saves the token with it
// does not get it back without an answer.
func TestWiderAtTheSameMoment(t *testing.T) {
	s := newTokenScene(t)
	for i := range 10 {
		w := s.do(http.MethodPost, "/api/v1/account/pat", s.owner, tokenDoc("ci", `"all"`, `["hosts:read","hosts:exec"]`, ""))
		var made struct {
			TokenID string `json:"token_id"`
		}
		must(t, json.Unmarshal(w.Body.Bytes(), &made))
		path := "/api/v1/account/pat/" + made.TokenID
		var less, same int
		var both sync.WaitGroup
		both.Go(func() {
			less = s.with(http.MethodPut, path, tokenDoc("ci", `"all"`, `["hosts:read"]`, ""), "").Code
		})
		both.Go(func() {
			same = s.with(http.MethodPut, path, tokenDoc("new name", `"all"`, `["hosts:read","hosts:exec"]`, ""), "").Code
		})
		both.Wait()
		if left := s.do(http.MethodGet, path, s.owner, "").Body.String(); less < 300 && strings.Contains(left, "hosts:exec") {
			t.Errorf("round %d: %d and %d, and the token has it again: %s", i, less, same, left)
		}
	}
}
