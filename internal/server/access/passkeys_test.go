package access

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-webauthn/webauthn/protocol/webauthncbor"
	"github.com/go-webauthn/webauthn/protocol/webauthncose"

	"github.com/WangYihang/Platypus/internal/secondfactor"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
	"github.com/WangYihang/Platypus/internal/utils/config"
)

const (
	passkeyHost   = "platypus.example.com"
	passkeyOrigin = "https://" + passkeyHost
)

// authenticator is a browser and a device with one passkey. A test changes what
// it says.
type authenticator struct {
	key     *ecdsa.PrivateKey
	id      []byte
	user    string // user handle, as in the JSON
	origin  string
	rpID    string
	flags   byte // present 1, verified 4, attested data 64
	counter uint32
}

func newAuthenticator(t *testing.T) *authenticator {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	must(t, err)
	id := make([]byte, 16)
	_, _ = rand.Read(id)
	return &authenticator{key: key, id: id, origin: passkeyOrigin, rpID: passkeyHost, flags: 1 | 4}
}

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

func (a *authenticator) client(kind, challenge string) []byte {
	raw, _ := json.Marshal(map[string]any{"type": kind, "challenge": challenge, "origin": a.origin, "crossOrigin": false})
	return raw
}

func (a *authenticator) data(flags byte) []byte {
	name := sha256.Sum256([]byte(a.rpID))
	return binary.BigEndian.AppendUint32(append(name[:], flags), a.counter)
}

func (a *authenticator) answer(response map[string]any) json.RawMessage {
	raw, _ := json.Marshal(map[string]any{"id": b64(a.id), "rawId": b64(a.id), "type": "public-key", "clientExtensionResults": map[string]any{}, "response": response})
	return raw
}

// create answers navigator.credentials.create.
func (a *authenticator) create(t *testing.T, options []byte) json.RawMessage {
	t.Helper()
	var o struct {
		Challenge string
		User      struct{ ID string }
	}
	must(t, json.Unmarshal(options, &o))
	a.user = o.User.ID
	point, err := a.key.PublicKey.Bytes()
	must(t, err)
	public, err := webauthncbor.Marshal(webauthncose.EC2PublicKeyData{
		PublicKeyData: webauthncose.PublicKeyData{KeyType: 2, Algorithm: -7}, Curve: 1, XCoord: point[1:33], YCoord: point[33:],
	})
	must(t, err)
	data := append(a.data(a.flags|64), make([]byte, 16)...)
	data = append(binary.BigEndian.AppendUint16(data, uint16(len(a.id))), a.id...)
	object, err := webauthncbor.Marshal(map[string]any{"fmt": "none", "attStmt": map[string]any{}, "authData": append(data, public...)})
	must(t, err)
	return a.answer(map[string]any{"clientDataJSON": b64(a.client("webauthn.create", o.Challenge)), "attestationObject": b64(object)})
}

// get answers navigator.credentials.get.
func (a *authenticator) get(t *testing.T, options []byte) json.RawMessage {
	t.Helper()
	var o struct{ Challenge string }
	must(t, json.Unmarshal(options, &o))
	client, data := a.client("webauthn.get", o.Challenge), a.data(a.flags)
	hash := sha256.Sum256(client)
	signed := sha256.Sum256(append(slices.Clone(data), hash[:]...))
	sig, err := ecdsa.SignASN1(rand.Reader, a.key, signed[:])
	must(t, err)
	return a.answer(map[string]any{"clientDataJSON": b64(client), "authenticatorData": b64(data), "signature": b64(sig), "userHandle": a.user})
}

func newPasskeyServer(t *testing.T) *accessServer {
	t.Helper()
	cfg := &config.Options{ExternalAddr: passkeyHost + ":443", WebURL: "https://web.example.com:8443"}
	return newAccessServerOn(t, storagetest.OpenDB(t), t.TempDir(), cfg)
}

// send posts what is marshalled from body and returns the status and the answer.
func (s *accessServer) send(t *testing.T, method, path, token string, body any) (int, []byte) {
	t.Helper()
	raw, err := json.Marshal(body)
	must(t, err)
	w := s.do(method, "/api/v1"+path, token, string(raw))
	return w.Code, w.Body.Bytes()
}

func (s *accessServer) passkeyOptions(t *testing.T, path, token string) []byte {
	t.Helper()
	code, body := s.send(t, http.MethodPost, path, token, map[string]string{"address": passkeyHost, "account_password": accountPassword})
	if code != http.StatusOK {
		t.Fatalf("%s: %d %s", path, code, body)
	}
	return body
}

// addPasskey gives the user of session a passkey and returns its id.
func (s *accessServer) addPasskey(t *testing.T, session string, a *authenticator) string {
	t.Helper()
	code, body := s.send(t, http.MethodPost, "/account/passkeys", session, map[string]any{"name": "Laptop", "credential": a.create(t, s.passkeyOptions(t, "/account/passkeys/new", session))})
	var made struct{ ID string }
	must(t, json.Unmarshal(body, &made))
	if code != http.StatusCreated {
		t.Fatalf("add: %d %s", code, body)
	}
	return made.ID
}

// signIn sends the answer of a and returns the status and the session.
func (s *accessServer) signIn(t *testing.T, answer json.RawMessage) (int, string) {
	t.Helper()
	code, body := s.send(t, http.MethodPost, "/auth/passkey", "", map[string]any{"credential": answer})
	var out struct {
		Token string `json:"session_token"`
	}
	_ = json.Unmarshal(body, &out)
	return code, out.Token
}

func (s *accessServer) signInWith(t *testing.T, a *authenticator) (int, string) {
	t.Helper()
	return s.signIn(t, a.get(t, s.passkeyOptions(t, "/auth/passkey/options", "")))
}

// From adding one to removing it, with two servers on the database.
func TestPasskey(t *testing.T) {
	s := newPasskeyServer(t)
	other := &accessServer{db: s.db, root: s.root}
	other.run(t, t.TempDir(), &config.Options{ExternalAddr: passkeyHost + ":443"})
	session := s.session(t, "lee", "viewer", "", "")
	offered := func() bool {
		var info struct{ Passkeys bool }
		s.get(t, "/api/v1/auth/info?address="+passkeyHost, "", &info)
		return info.Passkeys
	}
	if offered() {
		t.Error("offered before there is one")
	}
	if code, body := s.send(t, http.MethodPost, "/account/passkeys/new", session, map[string]string{"address": passkeyHost}); code != http.StatusForbidden || !strings.Contains(string(body), "confirmation_required") {
		t.Errorf("without the password: %d %s", code, body)
	}
	a := newAuthenticator(t)
	id := s.addPasskey(t, session, a)
	if !offered() {
		t.Error("not offered")
	}

	// A challenge of one server, answered at the other, and then once more here.
	answer := a.get(t, s.passkeyOptions(t, "/auth/passkey/options", ""))
	code, byPasskey := other.signIn(t, answer)
	if code != http.StatusOK {
		t.Fatalf("sign-in: %d", code)
	}
	if code, _ := s.signIn(t, answer); code != http.StatusUnauthorized {
		t.Errorf("the same answer again: %d", code)
	}

	// A second factor is required now. The passkey is one; the password alone is
	// sent to it, and never to the page that sets up an app.
	s.requireSecondFactor(t, secondfactor.RequireEverybody)
	if w := s.do(http.MethodGet, "/api/v1/projects", byPasskey, ""); w.Code != http.StatusOK {
		t.Errorf("a session of a passkey: %d %s", w.Code, w.Body)
	}
	code, body := s.send(t, http.MethodPost, "/auth/login", "", map[string]string{"username": "lee", "password": accountPassword})
	if code != http.StatusUnauthorized || !strings.Contains(string(body), `"methods":["passkey"],"passkey_hosts":["`+passkeyHost+`"]`) {
		t.Errorf("the password alone: %d %s", code, body)
	}
	var n struct{ Everybody struct{ Users, Without int } }
	s.get(t, "/api/v1/admin/second-factor", s.token(t, s.root.ID, "admin:settings"), &n)
	if n.Everybody.Users-n.Everybody.Without != 1 {
		t.Errorf("users with a second factor: %+v, want one", n)
	}

	// Removing it, confirmed with the passkey itself, from one of two sessions.
	_, current := s.signInWith(t, a)
	proof := a.get(t, s.passkeyOptions(t, "/account/passkeys/confirm", current))
	if code, body := s.send(t, http.MethodPost, "/account/passkeys/"+id+"/remove", current, map[string]any{"passkey": proof}); code != http.StatusNoContent {
		t.Fatalf("remove: %d %s", code, body)
	}
	for token, want := range map[string]int{current: http.StatusOK, byPasskey: http.StatusUnauthorized} {
		if w := s.do(http.MethodGet, "/api/v1/projects", token, ""); w.Code != want {
			t.Errorf("a session after the removal: %d, want %d", w.Code, want)
		}
	}
	if code, _ := s.signInWith(t, a); code != http.StatusUnauthorized {
		t.Errorf("with the removed one: %d", code)
	}
}

// What does not count at sign-in. Each case starts from what would.
func TestPasskeyRefused(t *testing.T) {
	s := newPasskeyServer(t)
	session := s.session(t, "lee", "viewer", "", "")
	good := newAuthenticator(t)
	good.counter = 5
	s.addPasskey(t, session, good)
	for what, change := range map[string]func(*authenticator){
		"another origin":          func(a *authenticator) { a.origin = "https://platypus.example.net" },
		"a host below":            func(a *authenticator) { a.origin = "https://x." + passkeyHost },
		"another port":            func(a *authenticator) { a.origin += ":8443" },
		"without TLS":             func(a *authenticator) { a.origin = "http://" + passkeyHost },
		"another name we have":    func(a *authenticator) { a.origin, a.rpID = "https://web.example.com:8443", "web.example.com" },
		"signed for another name": func(a *authenticator) { a.rpID = "example.com" },
		"no fingerprint or PIN":   func(a *authenticator) { a.flags = 1 },
		"nobody there":            func(a *authenticator) { a.flags = 4 },
		"a counter that stands":   func(a *authenticator) { a.counter = 5 },
		"another key":             func(a *authenticator) { a.key = newAuthenticator(t).key },
		"another passkey":         func(a *authenticator) { a.id = newAuthenticator(t).id },
		"somebody else's":         func(a *authenticator) { a.user = b64([]byte(s.root.ID)) },
		"nobody's":                func(a *authenticator) { a.user = "" },
	} {
		a := *good
		a.counter = 9
		change(&a)
		if code, _ := s.signInWith(t, &a); code != http.StatusUnauthorized {
			t.Errorf("%s: %d", what, code)
		}
	}
	good.counter = 9
	// A challenge for something else, or none of ours.
	for what, options := range map[string][]byte{
		"for a confirmation": s.passkeyOptions(t, "/account/passkeys/confirm", session),
		"made up":            []byte(`{"challenge":"` + b64(make([]byte, 56)) + `"}`),
	} {
		if code, _ := s.signIn(t, good.get(t, options)); code != http.StatusUnauthorized {
			t.Errorf("a challenge %s: %d", what, code)
		}
	}
	if code, _ := s.signInWith(t, good); code != http.StatusOK {
		t.Errorf("the good one: %d", code)
	}
}

// A passkey is added, and confirms, only in the session that asked, and only
// that of the caller.
func TestPasskeyStaysInItsSession(t *testing.T) {
	s := newPasskeyServer(t)
	lee, kim := s.session(t, "lee", "viewer", "", ""), s.session(t, "kim", "viewer", "", "")
	again := s.sessionOf(t, "u-lee")
	of := newAuthenticator(t)
	id := s.addPasskey(t, lee, of)
	s.addPasskey(t, kim, newAuthenticator(t))

	fresh := newAuthenticator(t)
	made := fresh.create(t, s.passkeyOptions(t, "/account/passkeys/new", lee))
	add := func(token string) int {
		code, _ := s.send(t, http.MethodPost, "/account/passkeys", token, map[string]any{"name": "x", "credential": made})
		return code
	}
	if a, b, c, d := add(kim), add(again), add(lee), add(lee); a != 400 || b != 400 || c != 201 || d != 409 {
		t.Errorf("add as another user, in another session, right, and again: %d %d %d %d", a, b, c, d)
	}

	remove := func(token string, answer json.RawMessage) int {
		code, _ := s.send(t, http.MethodPost, "/account/passkeys/"+id+"/remove", token, map[string]any{"passkey": answer})
		return code
	}
	for what, got := range map[string]int{
		"a challenge of another session": remove(lee, of.get(t, s.passkeyOptions(t, "/account/passkeys/confirm", again))),
		"a challenge of a sign-in":       remove(lee, of.get(t, s.passkeyOptions(t, "/auth/passkey/options", ""))),
	} {
		if got != http.StatusForbidden {
			t.Errorf("%s: %d", what, got)
		}
	}
	if got := remove(kim, of.get(t, s.passkeyOptions(t, "/account/passkeys/confirm", kim))); got != http.StatusNotFound {
		t.Errorf("that of somebody else: %d", got)
	}
	// A right answer confirms one thing.
	answer := of.get(t, s.passkeyOptions(t, "/account/passkeys/confirm", lee))
	use := func() int {
		code, _ := s.send(t, http.MethodPost, "/account/passkeys/new", lee, map[string]any{"address": passkeyHost, "passkey": answer})
		return code
	}
	if first, second := use(), use(); first != http.StatusOK || second != http.StatusForbidden {
		t.Errorf("one answer twice: %d %d", first, second)
	}
	if w := s.do(http.MethodPost, "/api/v1/account/passkeys/confirm", s.token(t, "u-lee", "projects:read"), `{"address":"`+passkeyHost+`"}`); w.Code != http.StatusForbidden {
		t.Errorf("with a token: %d", w.Code)
	}
}

// Many wrong passkeys stop the address, and nobody's password.
func TestWrongPasskeysLockNobody(t *testing.T) {
	s := newPasskeyServer(t)
	s.session(t, "lee", "viewer", "", "")
	wrong := newAuthenticator(t)
	wrong.user = b64([]byte("u-lee"))
	last := 0
	for i := range 61 {
		code, _ := s.signInWith(t, wrong)
		if last = code; code != http.StatusUnauthorized && i < 60 {
			t.Fatalf("attempt %d: %d", i+1, code)
		}
	}
	if last != http.StatusTooManyRequests {
		t.Errorf("the 61st: %d", last)
	}
	if w := s.from("198.51.100.7:1", http.MethodPost, "/api/v1/auth/login", "", fmt.Sprintf(`{"username":"lee","password":%q}`, accountPassword)); w.Code != http.StatusOK {
		t.Errorf("the password, from elsewhere: %d %s", w.Code, w.Body)
	}
}

// An administrator removes those of somebody else; a deleted user keeps none.
func TestRemovePasskeysOfOthers(t *testing.T) {
	s := newPasskeyServer(t)
	lee, root := s.session(t, "lee", "viewer", "", ""), s.sessionOf(t, s.root.ID)
	s.addPasskey(t, lee, newAuthenticator(t))
	s.addPasskey(t, lee, newAuthenticator(t))
	var users struct {
		Users []struct {
			ID       string
			Passkeys int
		}
	}
	s.get(t, "/api/v1/users", root, &users)
	for _, u := range users.Users {
		if want := map[string]int{"u-lee": 2}[u.ID]; u.Passkeys != want {
			t.Errorf("%s has %d", u.ID, u.Passkeys)
		}
	}
	if code, body := s.send(t, http.MethodPost, "/users/u-lee/passkeys/remove", root, struct{}{}); code != http.StatusNoContent {
		t.Fatalf("%d %s", code, body)
	}
	if w := s.do(http.MethodGet, "/api/v1/projects", lee, ""); w.Code != http.StatusUnauthorized {
		t.Errorf("the session goes on: %d", w.Code)
	}
	left := func() []*storage.Passkey {
		list, err := s.db.Passkeys().OfUser(t.Context(), "u-lee")
		must(t, err)
		return list
	}
	if n := len(left()); n != 0 {
		t.Errorf("%d left", n)
	}
	s.addPasskey(t, s.sessionOf(t, "u-lee"), newAuthenticator(t))
	if w := s.do(http.MethodDelete, "/api/v1/users/u-lee", root, ""); w.Code != http.StatusNoContent {
		t.Fatal(w.Code, w.Body)
	}
	if n := len(left()); n != 0 {
		t.Errorf("a deleted user has %d", n)
	}
}

// After a theft an administrator can take the passkeys away with the password,
// typed or by a link. Otherwise they stay.
func TestPasswordResetRemovesPasskeys(t *testing.T) {
	s := newPasskeyServer(t)
	root := s.sessionOf(t, s.root.ID)
	links := &linkScene{accessServer: s}
	left := func() int {
		list, err := s.db.Passkeys().OfUser(t.Context(), "u-lee")
		must(t, err)
		return len(list)
	}
	s.session(t, "lee", "viewer", "", "")
	byLink := func(body string) {
		secret := links.made(t, root, "/users/u-lee/password-link", body)
		if left() != 1 {
			t.Fatal("the link changed something before it was used")
		}
		if code, msg := links.use("/password", secret, `,"password":"`+accountPassword+`"`); code != http.StatusOK {
			t.Fatalf("%d %s", code, msg)
		}
	}
	typed := func(body string) {
		if w := s.do(http.MethodPatch, "/api/v1/users/u-lee", root, body); w.Code != http.StatusOK {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
	}
	for _, c := range []struct {
		name  string
		reset func(string)
		body  string
		left  int
		meta  []string // of the reset
	}{
		{"link", byLink, `{}`, 1, nil},
		{"link with the passkeys", byLink, `{"remove_passkeys":true}`, 0, []string{`"passkeys_removed":1`, `"sessions_revoked":1`}},
		{"typed", typed, `{"password":"` + accountPassword + `"}`, 1, nil},
		{"typed with the passkeys", typed, `{"password":"` + accountPassword + `","remove_passkeys":true}`, 0, []string{`"passkeys_removed":1`, `"sessions_revoked":1`}},
	} {
		lee := s.sessionOf(t, "u-lee")
		if left() == 0 {
			s.addPasskey(t, lee, newAuthenticator(t))
		}
		c.reset(c.body)
		if n := left(); n != c.left {
			t.Errorf("%s: %d left", c.name, n)
		}
		if w := s.do(http.MethodGet, "/api/v1/projects", lee, ""); w.Code != http.StatusUnauthorized {
			t.Errorf("%s: the session goes on: %d", c.name, w.Code)
		}
		logged := func() bool {
			rows, _, err := s.db.Activities().List(t.Context(), storage.AllHosts(), storage.ActivityFilter{Actions: []string{"user.update"}, Limit: 1})
			must(t, err)
			return len(rows) == 1 && !slices.ContainsFunc(c.meta, func(m string) bool { return !strings.Contains(rows[0].Meta, m) })
		}
		for i := 0; !logged(); i++ { // the log is written in the background
			if i == 250 {
				t.Fatalf("%s: no %s in the log", c.name, c.meta)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}

	token := s.token(t, s.root.ID, "admin:users")
	for name, c := range map[string]struct {
		method, path, as, body string
		want                   int
	}{
		"no new password": {http.MethodPatch, "/users/u-lee", root, `{"remove_passkeys":true}`, http.StatusBadRequest},
		"oneself":         {http.MethodPatch, "/users/" + s.root.ID, root, `{"password":"` + accountPassword + `","remove_passkeys":true}`, http.StatusConflict},
		"unreadable":      {http.MethodPost, "/users/u-lee/password-link", root, `{"remove_passkeys":"yes"}`, http.StatusBadRequest},
		"typed, token":    {http.MethodPatch, "/users/u-lee", token, `{"password":"` + accountPassword + `","remove_passkeys":true}`, http.StatusForbidden},
		"link, token":     {http.MethodPost, "/users/u-lee/password-link", token, `{"remove_passkeys":true}`, http.StatusForbidden},
	} {
		if w := s.do(c.method, "/api/v1"+c.path, c.as, c.body); w.Code != c.want {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}
}

// A reset that takes the passkeys while the user adds one: none stays, whichever
// writes first (storage.WriteCheck).
func TestResetWhileAPasskeyIsAdded(t *testing.T) {
	s := newPasskeyServer(t)
	s.db.LimitConnections(10) // more than wait to write here, so that reads go on
	s.session(t, "lee", "viewer", "", "")
	root := s.sessionOf(t, s.root.ID)
	reset := func() string {
		w := s.do(http.MethodPatch, "/api/v1/users/u-lee", root, `{"password":"`+accountPassword+`","remove_passkeys":true}`)
		return fmt.Sprint(w.Code, " ", w.Body)
	}
	for _, c := range []struct {
		name       string
		resetFirst bool
		added      string
	}{
		{"the reset first", true, "you were signed out"},
		{"the passkey first", false, `"name":"Phone"`},
	} {
		t.Run(c.name, func(t *testing.T) {
			session := s.sessionOf(t, "u-lee")
			body := map[string]any{"name": "Phone", "credential": newAuthenticator(t).create(t, s.passkeyOptions(t, "/account/passkeys/new", session))}
			add := func() string {
				code, answer := s.send(t, http.MethodPost, "/account/passkeys", session, body)
				return fmt.Sprint(code, " ", string(answer))
			}
			// Both are let in, then wait in this order to write.
			tx, err := s.db.BeginTx(t.Context(), nil)
			must(t, err)
			defer func() { _ = tx.Rollback() }()
			queue := func(request func() string) <-chan string {
				answer, before := make(chan string, 1), s.db.PoolStats().Waiting()
				go func() { answer <- request() }()
				for s.db.PoolStats().Waiting() == before {
					time.Sleep(time.Millisecond)
				}
				return answer
			}
			var added, done <-chan string
			if c.resetFirst {
				done, added = queue(reset), queue(add)
			} else {
				added, done = queue(add), queue(reset)
			}
			must(t, tx.Commit())
			if a := <-added; !strings.Contains(a, c.added) {
				t.Errorf("add: %s", a)
			}
			if a := <-done; !strings.HasPrefix(a, "200 ") {
				t.Errorf("reset: %s", a)
			}
			if left, err := s.db.Passkeys().OfUser(t.Context(), "u-lee"); err != nil || len(left) != 0 {
				t.Errorf("%d passkeys left, %v", len(left), err)
			}
		})
	}
}
