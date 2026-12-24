package access

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/secondfactor"
	"github.com/WangYihang/Platypus/internal/settings"
	"github.com/WangYihang/Platypus/internal/storage"
)

// giveSecondFactor sets one up in the database and returns its secret.
func (s *accessServer) giveSecondFactor(t *testing.T, userID string) string {
	t.Helper()
	secret := secondfactor.NewSecret()
	must(t, s.db.SecondFactors().Change(t.Context(), userID, func(tx *storage.SecondFactorTx) error {
		return tx.Set(secret, 0, nil, time.Now())
	}))
	return secret
}

func (s *accessServer) requireSecondFactor(t *testing.T, of string) {
	t.Helper()
	must(t, s.db.AdminSettings().Upsert(t.Context(), settings.KeyAuthRequireSecondFactor, `"`+of+`"`, s.root.ID, time.Now()))
}

// openToSetUp are the routes left to somebody who must set up a second factor.
var openToSetUp = []string{
	"GET /api/v1/account/second-factor", "PUT /api/v1/account/second-factor", "POST /api/v1/account/second-factor/new",
	"POST /api/v1/account/second-factor/recovery-codes", "POST /api/v1/account/second-factor/remove", "POST /api/v1/auth/logout",
}

// Somebody who must have a second factor and has none can do nothing else.
func TestMustSetUpClosesEveryRoute(t *testing.T) {
	s := newAccessServer(t)
	session, token := s.sessionOf(t, s.root.ID), s.token(t, s.root.ID, s.permissions(t)...)
	s.requireSecondFactor(t, secondfactor.RequireEverybody)
	rules := parseRules(t, routeRules)
	for _, name := range routeOrder(rules) {
		if need := rules[name]; need == needNothing || need == needAgentCert || strings.HasSuffix(name, "/auth/logout") {
			continue
		}
		code, body := s.call(t, name, s.here.id, s.here.objects, session)
		closed := code == http.StatusForbidden && strings.Contains(body, "second_factor_setup_required")
		if open := slices.Contains(openToSetUp, name); open == closed {
			t.Errorf("%s: %d %s, want open: %v", name, code, body, open)
		}
	}
	// Programs go on.
	if w := s.do(http.MethodGet, "/api/v1/users", token, ""); w.Code != http.StatusOK {
		t.Errorf("a token of the same user: %d %s", w.Code, w.Body)
	}
	if w := s.do(http.MethodPost, "/api/v1/auth/logout", session, ""); w.Code != http.StatusNoContent {
		t.Errorf("signing out: %d %s", w.Code, w.Body)
	}
}

// Whom the setting means, and that a change of it or of a role counts at once.
func TestWhoMustSetUp(t *testing.T) {
	s := newAccessServer(t)
	s.role(t, "helpdesk", "admin:users")
	key := s.giveSecondFactor(t, s.root.ID)
	root := s.sessionOf(t, s.root.ID)
	sessions := map[string]string{
		"helpdesk": s.session(t, "helpdesk", "helpdesk", "", ""), "admin": s.session(t, "admin2", "admin", "", ""),
		"viewer": s.session(t, "viewer", "viewer", s.here.id, "admin"),
	}
	check := func(when string, closed ...string) {
		t.Helper()
		for who, session := range sessions {
			w := s.do(http.MethodGet, "/api/v1/projects", session, "")
			if got := w.Code == http.StatusForbidden; got != slices.Contains(closed, who) {
				t.Errorf("%s, %s: %d %s", when, who, w.Code, w.Body)
			}
		}
	}
	set := func(value string) {
		t.Helper()
		if w := s.do(http.MethodPut, "/api/v1/admin/settings/auth.require_second_factor", root, `{"value":"`+value+`"}`); w.Code != http.StatusNoContent {
			t.Fatal(value, w.Code, w.Body)
		}
	}
	check("by default")
	set("administrators")
	check("administrators", "helpdesk", "admin")
	if w := s.do(http.MethodPatch, "/api/v1/users/u-viewer", root, `{"role":"admin",`+proof(accountPassword, codeOf(t, key, 0))+`}`); w.Code != http.StatusOK {
		t.Fatal(w.Code, w.Body)
	}
	check("with the new role", "helpdesk", "admin", "viewer")
	s.giveSecondFactor(t, "u-viewer")

	set("everybody")
	check("everybody", "helpdesk", "admin")
	set("nobody")
	check("nobody")

	var n struct {
		Administrators, Everybody struct{ Users, Without int }
	}
	s.get(t, "/api/v1/admin/second-factor", root, &n)
	// With the author of a report in each project, and the members.
	if n.Administrators.Users != 6 || n.Administrators.Without != 4 || n.Everybody.Users != 8 || n.Everybody.Without != 6 {
		t.Errorf("counted %+v", n)
	}
}

// Only somebody who has one may require it of others.
func TestRequiringNeedsOne(t *testing.T) {
	s := newAccessServer(t)
	root := s.sessionOf(t, s.root.ID)
	put := func(v string) int {
		return s.do(http.MethodPut, "/api/v1/admin/settings/auth.require_second_factor", root, `{"value":`+v+`}`).Code
	}
	if got := put(`"everybody"`); got != http.StatusConflict {
		t.Errorf("without one: %d", got)
	}
	s.giveSecondFactor(t, s.root.ID)
	for v, want := range map[string]int{`"everybody"`: 204, `"nobody"`: 204, `"some"`: 400, `true`: 400} {
		if got := put(v); got != want {
			t.Errorf("%s: %d, want %d", v, got, want)
		}
	}
}

// Who may remove the second factor of somebody else: the rule of a password
// reset.
func TestRemoveSecondFactorOfOthers(t *testing.T) {
	s := newAccessServer(t)
	s.role(t, "helpdesk", "admin:users", "hosts:read", "projects:read")
	desk, root := s.session(t, "desk", "helpdesk", "", ""), s.sessionOf(t, s.root.ID)
	victim := s.session(t, "lee", "helpdesk", "", "")
	token := s.token(t, "u-lee", "hosts:read")
	s.giveSecondFactor(t, "u-lee")
	s.giveSecondFactor(t, s.root.ID)
	remove := func(of, by string) int {
		return s.do(http.MethodPost, "/api/v1/users/"+of+"/second-factor/remove", by, "{"+proof(accountPassword, "")+"}").Code
	}
	if got := remove(s.root.ID, desk); got != http.StatusForbidden {
		t.Errorf("of somebody with more permissions: %d", got)
	}
	if got := remove(s.root.ID, root); got != http.StatusConflict {
		t.Errorf("one's own: %d", got)
	}
	if got := remove("u-none", root); got != http.StatusNotFound && got != http.StatusForbidden {
		t.Errorf("of nobody: %d", got)
	}
	s.wantDenied(t, root, s.root.ID, s.root.Username)
	if got := remove("u-lee", desk); got != http.StatusNoContent {
		t.Fatalf("of an equal: %d", got)
	}
	if w := s.do(http.MethodGet, "/api/v1/projects", victim, ""); w.Code != http.StatusUnauthorized {
		t.Errorf("the session goes on: %d", w.Code)
	}
	if w := s.do(http.MethodGet, "/api/v1/projects", token, ""); w.Code != http.StatusOK {
		t.Errorf("the token ended: %d %s", w.Code, w.Body)
	}
	var users struct {
		Users []struct {
			ID           string
			SecondFactor bool `json:"second_factor"`
		}
	}
	s.get(t, "/api/v1/users", root, &users)
	for _, u := range users.Users {
		if u.SecondFactor != (u.ID == s.root.ID) {
			t.Errorf("%s: %v", u.ID, u.SecondFactor)
		}
	}
}

// wantDenied waits for the row of a refused removal, which names the user.
func (s *accessServer) wantDenied(t *testing.T, as, id, name string) {
	t.Helper()
	var log struct {
		Items []struct {
			TargetID    string `json:"target_id"`
			TargetLabel string `json:"target_label"`
		}
	}
	for range 50 { // rows are written after the answer
		s.get(t, "/api/v1/activities?action=user.second_factor_remove&outcome=denied", as, &log)
		if len(log.Items) > 0 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if len(log.Items) != 1 || log.Items[0].TargetID != id || log.Items[0].TargetLabel != name {
		t.Errorf("rows of the refused removal: %+v, want one about %s", log.Items, name)
	}
}

// A token changes no second factor and not who must have one, whatever its
// scopes; other settings it may change.
func TestTokensLeaveSecondFactors(t *testing.T) {
	s := newAccessServer(t)
	s.session(t, "lee", "viewer", "", "")
	s.giveSecondFactor(t, "u-lee")
	s.giveSecondFactor(t, s.root.ID)
	s.requireSecondFactor(t, secondfactor.RequireEverybody)
	token := s.token(t, s.root.ID, s.permissions(t)...)
	const setting = "/api/v1/admin/settings/auth.require_second_factor"
	for _, c := range []struct{ method, path, body string }{
		{http.MethodPost, "/api/v1/users/u-lee/second-factor/remove", "{}"},
		{http.MethodPut, setting, `{"value":"nobody"}`},
		{http.MethodPut, setting, `{`},
		{http.MethodDelete, setting, ""},
		{http.MethodPost, "/api/v1/account/second-factor/remove", `{"code":"123456"}`},
	} {
		if w := s.do(c.method, c.path, token, c.body); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), `"session_required"`) {
			t.Errorf("%s %s: %d %s", c.method, c.path, w.Code, w.Body)
		}
	}
	if _, err := s.db.SecondFactors().Get(t.Context(), "u-lee"); err != nil {
		t.Errorf("the second factor is gone: %v", err)
	}
	if v, err := s.db.AdminSettings().Get(t.Context(), settings.KeyAuthRequireSecondFactor); err != nil || v.Value != `"everybody"` {
		t.Errorf("the setting changed: %v %v", v, err)
	}
	if w := s.do(http.MethodDelete, "/api/v1/admin/settings/ghost", token, ""); w.Code != http.StatusNotFound {
		t.Errorf("another setting: %d %s", w.Code, w.Body)
	}
}

// factorUser is somebody who signs in over HTTP.
type factorUser struct {
	*accessServer
	t        *testing.T
	name, pw string
	session  string
	secret   string
	recovery []string
}

type answer struct {
	Status       int
	Code         string
	Reason       string
	Methods      []string
	SessionToken string `json:"session_token"`
	MustSetUp    bool   `json:"must_set_up_second_factor"`
	WrongCodes   int    `json:"wrong_codes"`
	Left         *int   `json:"recovery_codes_left"`
	Clock        int    `json:"clock_difference_seconds"`
	Secret, URI  string
	Token        string
	Recovery     []string `json:"recovery_codes"`
	Enabled      bool
	RetryAfter   string
}

func (u *factorUser) send(method, path, token string, body any) answer {
	u.t.Helper()
	b, err := json.Marshal(body)
	must(u.t, err)
	w := u.do(method, "/api/v1"+path, token, string(b))
	a := answer{Status: w.Code, RetryAfter: w.Header().Get("Retry-After")}
	_ = json.Unmarshal(w.Body.Bytes(), &a)
	return a
}

func (u *factorUser) login(code string) answer {
	u.t.Helper()
	body := map[string]string{"username": u.name, "password": u.pw}
	if code != "" {
		body["code"] = code
	}
	return u.send(http.MethodPost, "/auth/login", "", body)
}

// code is the one of the app, some steps from now.
func (u *factorUser) code(steps int64) string {
	return codeOf(u.t, u.secret, steps)
}

// forget lets the current code be used again.
func (u *factorUser) forget() {
	_, err := u.db.ExecContext(u.t.Context(), `UPDATE user_totp SET last_step = 0`)
	must(u.t, err)
}

func (u *factorUser) id() string {
	found, err := u.db.Users().GetByUsername(u.t.Context(), u.name)
	must(u.t, err)
	return found.ID
}

// unlock lets the time of a lock pass.
func (u *factorUser) unlock() {
	_, err := u.db.ExecContext(u.t.Context(), `UPDATE user_totp SET locked_until_ms = 0`)
	must(u.t, err)
}

func newFactorUser(t *testing.T) *factorUser {
	t.Helper()
	return newFactorUserOn(t, newAccessServer(t))
}

func newFactorUserOn(t *testing.T, s *accessServer) *factorUser {
	t.Helper()
	u := &factorUser{accessServer: s, t: t, name: "li", pw: "li-has-a-Passw0rd"}
	a := u.send(http.MethodPost, "/users", u.sessionOf(t, u.root.ID), map[string]any{"username": u.name, "password": u.pw, "role": "viewer"})
	if a.Status != http.StatusCreated {
		t.Fatal(a)
	}
	u.session = u.login("").SessionToken
	made := u.send(http.MethodPost, "/account/second-factor/new", u.session, nil)
	if !strings.HasPrefix(made.URI, "otpauth://totp/Platypus%20%28example.com%29:li?") {
		t.Error(made.URI)
	}
	u.secret = made.Secret
	if on := u.send(http.MethodGet, "/account/second-factor", u.session, nil); on.Enabled {
		t.Error("asking for a secret turned it on")
	}
	return u
}

func (u *factorUser) turnOn() {
	u.t.Helper()
	a := u.send(http.MethodPut, "/account/second-factor", u.session, map[string]string{"secret": u.secret, "code": u.code(0), "account_password": u.pw})
	if a.Status != http.StatusOK || len(a.Recovery) != 10 {
		u.t.Fatalf("turn on: %+v", a)
	}
	u.recovery = a.Recovery
	u.forget()
}

func (a answer) is(status int, code, reason string) bool {
	return a.Status == status && a.Code == code && a.Reason == reason
}

func (a answer) String() string { return fmt.Sprintf("%d %s %s", a.Status, a.Code, a.Reason) }

func TestSetUpAndSignIn(t *testing.T) {
	u := newFactorUser(t)
	other := u.login("").SessionToken
	set := func(code, password string) answer {
		return u.send(http.MethodPut, "/account/second-factor", u.session, map[string]string{"secret": u.secret, "code": code, "account_password": password})
	}
	if a := set(u.code(8), u.pw); !a.is(400, "invalid_argument", "new_code_wrong") || a.Clock < 210 || a.Clock > 270 {
		t.Errorf("a clock four minutes ahead: %s, %d", a, a.Clock)
	}
	if a := set("12345", u.pw); !a.is(400, "invalid_argument", "new_code_wrong") || a.Clock != 0 {
		t.Errorf("a wrong first code tells of a clock %d s off: %s", a.Clock, a)
	}
	if a := set(u.code(0), "not-the-password"); a.Status != http.StatusForbidden {
		t.Errorf("a wrong password: %s", a)
	}
	u.turnOn()
	if w := u.do(http.MethodGet, "/api/v1/projects", other, ""); w.Code != http.StatusUnauthorized {
		t.Errorf("the other session goes on: %d", w.Code)
	}
	if w := u.do(http.MethodGet, "/api/v1/projects", u.session, ""); w.Code != http.StatusOK {
		t.Errorf("this session ended: %d", w.Code)
	}

	if a := u.login(""); !a.is(401, "second_factor_required", "missing") || !slices.Equal(a.Methods, []string{"totp", "recovery_code"}) {
		t.Errorf("the password alone: %s %v", a, a.Methods)
	}
	if a := u.login(u.code(-3)); !a.is(401, "second_factor_required", "wrong") || a.Clock != 0 {
		t.Errorf("an old code: %s", a)
	}
	code := u.code(0)
	if a := u.login(code[:3] + " " + code[3:]); a.Status != http.StatusOK || a.WrongCodes != 1 || a.Left != nil {
		t.Errorf("a right code: %s, %d wrong before", a, a.WrongCodes)
	}
	if a := u.login(code); !a.is(401, "second_factor_required", "used") {
		t.Errorf("the same code again: %s", a)
	}
	if a := u.login(u.recovery[0]); a.Status != http.StatusOK || a.Left == nil || *a.Left != 9 || a.WrongCodes != 0 {
		t.Errorf("a recovery code: %s, %v left, %d wrong before", a, a.Left, a.WrongCodes)
	}
	if a := u.login(u.recovery[0]); !a.is(401, "second_factor_required", "wrong") {
		t.Errorf("the same recovery code: %s", a)
	}

	// A missing code has no row.
	want := map[string]int{
		"user.second_factor_on <nil> <nil>": 4, "user.login password <nil>": 2, "user.login totp <nil>": 1, "user.login recovery_code <nil>": 1,
		"user.login_failed <nil> wrong_code": 3,
	}
	got := map[string]int{}
	for range 50 { // rows are written after the answer
		if got = u.signInRows(); maps.Equal(got, want) {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Errorf("activity rows: %v\nwant %v", got, want)
}

// signInRows counts the activity rows about signing in and the second factor.
func (u *factorUser) signInRows() map[string]int {
	var log struct {
		Items []struct {
			Action string
			Meta   map[string]any
		}
	}
	u.get(u.t, "/api/v1/activities?limit=200", u.sessionOf(u.t, u.root.ID), &log)
	seen := map[string]int{}
	for _, a := range log.Items {
		if strings.HasPrefix(a.Action, "user.login") || strings.Contains(a.Action, "second_factor") {
			seen[fmt.Sprint(a.Action, " ", a.Meta["method"], " ", a.Meta["reason"])]++
		}
	}
	return seen
}

func TestWrongCodesLock(t *testing.T) {
	u := newFactorUser(t)
	u.turnOn()
	for range 5 {
		if a := u.login("not-a-code"); !a.is(401, "second_factor_required", "wrong") {
			t.Fatal(a)
		}
	}
	if a := u.login(u.code(0)); !a.is(429, "rate_limited", "locked") || a.RetryAfter != "30" {
		t.Errorf("a right code while locked: %s, %s", a, a.RetryAfter)
	}
	if a := u.login(u.recovery[1]); a.Status != http.StatusOK || a.WrongCodes != 5 {
		t.Errorf("a recovery code while locked: %s, %d", a, a.WrongCodes)
	}
	if a := u.login(u.code(0)); a.Status != http.StatusOK {
		t.Errorf("the lock goes on: %s", a)
	}
	u.forget()
	for range 6 {
		u.unlock()
		u.login("000 00x")
	}
	if a := u.login(u.code(0)); a.RetryAfter != "60" {
		t.Errorf("after six: %s, %s", a, a.RetryAfter)
	}
	// No new password ends it, else whoever can set one guesses without a limit.
	pw := "li-has-a-new-Passw0rd"
	if a := u.send(http.MethodPatch, "/auth/password", u.session, map[string]string{"old_password": u.pw, "new_password": pw}); a.Status != http.StatusNoContent {
		t.Fatal(a)
	}
	u.pw = pw
	if a := u.login(u.code(0)); !a.is(429, "rate_limited", "locked") {
		t.Errorf("one's own password change ends the lock: %s", a)
	}
	if a := u.send(http.MethodPatch, "/users/"+u.id(), u.sessionOf(t, u.root.ID), map[string]string{"password": pw}); a.Status != http.StatusOK {
		t.Fatal(a)
	}
	if a := u.login(u.code(0)); !a.is(429, "rate_limited", "locked") {
		t.Errorf("a reset by an administrator ends the lock: %s", a)
	}
}

// At the same moment: a code lets one in, and each wrong one counts.
func TestCodesAtTheSameMoment(t *testing.T) {
	u := newFactorUser(t)
	u.turnOn()
	try := func(code string, n int) map[string]int {
		answers := make(chan answer, n)
		for range n {
			go func() { answers <- u.login(code) }()
		}
		seen := map[string]int{}
		for range n {
			seen[(<-answers).String()]++
		}
		return seen
	}
	if got := try(u.code(0), 6); got["200  "] != 1 {
		t.Errorf("one code, six times: %v", got)
	}
	if got := try(u.recovery[0], 4); got["200  "] != 1 {
		t.Errorf("one recovery code, four times: %v", got)
	}
	u.login(u.recovery[1])
	// The limit of sign-ins at once refuses some before their code is read.
	if got := try("nothing", 8); got["401 second_factor_required wrong"] != 5 {
		t.Errorf("eight wrong ones: %v", got)
	}
	if a := u.login("nothing"); a.Status != http.StatusTooManyRequests {
		t.Errorf("after five wrong ones: %s", a)
	}
}

func TestChangeAndTurnOff(t *testing.T) {
	u := newFactorUser(t)
	u.turnOn()
	old := u.secret
	u.secret = u.send(http.MethodPost, "/account/second-factor/new", u.session, nil).Secret
	newCode := u.code(0)
	set := func(with map[string]string) answer {
		with["secret"], with["code"] = u.secret, newCode
		return u.send(http.MethodPut, "/account/second-factor", u.session, with)
	}
	if a := set(map[string]string{"account_password": u.pw}); !a.is(403, "confirmation_required", "missing") {
		t.Errorf("another phone with the password: %s", a)
	}
	if a := set(map[string]string{"account_password": u.pw, "current_code": newCode}); !a.is(403, "confirmation_required", "wrong") {
		t.Errorf("another phone with its own code: %s", a)
	}
	first := u.recovery
	u.secret, old = old, u.secret
	current := u.code(0)
	u.secret = old
	a := set(map[string]string{"account_password": u.pw, "current_code": current})
	if a.Status != http.StatusOK || len(a.Recovery) != 10 {
		t.Fatalf("another phone: %s", a)
	}
	u.forget()
	if a := u.login(first[3]); a.Status != 401 {
		t.Errorf("an old recovery code: %s", a)
	}

	b := u.send(http.MethodPost, "/account/second-factor/recovery-codes", u.session, map[string]string{"account_password": u.pw, "code": a.Recovery[0]})
	if len(b.Recovery) != 10 || u.login(a.Recovery[1]).Status != 401 || u.login(b.Recovery[0]).Status != 200 {
		t.Errorf("new recovery codes: %s", b)
	}

	root := u.root.ID
	u.giveSecondFactor(t, root)
	require := func(v string) {
		if a := u.send(http.MethodPut, "/admin/settings/auth.require_second_factor", u.sessionOf(t, root), map[string]string{"value": v}); a.Status != 204 {
			t.Fatal(a)
		}
	}
	off := func(code string) answer {
		return u.send(http.MethodPost, "/account/second-factor/remove", u.session, map[string]string{"account_password": u.pw, "code": code})
	}
	require("everybody")
	if a := off(b.Recovery[1]); a.Status != http.StatusConflict {
		t.Errorf("off while required: %s", a)
	}
	require("nobody")
	if a := off("123456"); a.Status != http.StatusForbidden {
		t.Errorf("off with a wrong code: %s", a)
	}
	if a := off(b.Recovery[1]); a.Status != http.StatusNoContent {
		t.Errorf("off: %s", a)
	}
	if a := u.login(""); a.Status != http.StatusOK {
		t.Errorf("the password alone after that: %s", a)
	}
}

// Who has only a session cannot use up or lock the codes of the user.
func TestNoGuessesWithoutThePassword(t *testing.T) {
	u := newFactorUser(t)
	u.turnOn()
	for path, method := range map[string]string{"": http.MethodPut, "/recovery-codes": http.MethodPost, "/remove": http.MethodPost} {
		for _, pw := range []string{"", "wrong"} {
			body := map[string]string{"account_password": pw, "code": u.recovery[0]}
			if path == "" {
				body = map[string]string{"account_password": pw, "secret": u.secret, "code": u.code(0), "current_code": u.recovery[0]}
			}
			if a := u.send(method, "/account/second-factor"+path, u.session, body); !a.is(403, "confirmation_required", "") {
				t.Errorf("%s with the password %q: %s", path, pw, a)
			}
		}
	}
	f, err := u.db.SecondFactors().Get(t.Context(), u.id())
	must(t, err)
	if f.Failures != 0 || f.RecoveryCodes != 10 {
		t.Errorf("%d wrong codes, %d recovery codes left", f.Failures, f.RecoveryCodes)
	}
}

// Signing in on a server that requires one leads to the setup, which opens the
// rest.
func TestSetUpWhenRequired(t *testing.T) {
	u := newFactorUser(t)
	u.requireSecondFactor(t, secondfactor.RequireEverybody)
	a := u.login("")
	if a.Status != http.StatusOK || !a.MustSetUp {
		t.Fatalf("%s, must set up: %v", a, a.MustSetUp)
	}
	u.session = a.SessionToken
	if w := u.do(http.MethodGet, "/api/v1/projects", u.session, ""); w.Code != http.StatusForbidden {
		t.Errorf("before: %d", w.Code)
	}
	u.turnOn()
	if w := u.do(http.MethodGet, "/api/v1/projects", u.session, ""); w.Code != http.StatusOK {
		t.Errorf("after: %d %s", w.Code, w.Body)
	}
	if a := u.login(u.code(0)); a.Status != http.StatusOK || a.MustSetUp {
		t.Errorf("%s, must set up: %v", a, a.MustSetUp)
	}
}

// Without the key a code cannot be checked, so nobody gets in with one; a
// recovery code works.
func TestLostKey(t *testing.T) {
	u := newFactorUser(t)
	u.turnOn()
	t.Setenv("PLATYPUS_CA_KEK", strings.Repeat("ab", 32))
	if a := u.login(u.code(0)); a.Status != http.StatusServiceUnavailable {
		t.Errorf("a code: %s", a)
	}
	if a := u.login(u.recovery[0]); a.Status != http.StatusOK {
		t.Errorf("a recovery code: %s", a)
	}
}

// While a server of an older version is running, nobody can set one up: it
// would take the password alone.
func TestNoSetUpDuringAnUpgrade(t *testing.T) {
	u := newFactorUser(t)
	u.db.SetFormatGate(func(_ context.Context, f string) bool { return f != storage.FormatSecondFactor })
	for _, a := range []answer{
		u.send(http.MethodPost, "/account/second-factor/new", u.session, nil),
		u.send(http.MethodPut, "/account/second-factor", u.session, map[string]string{"secret": u.secret, "code": u.code(0), "account_password": u.pw}),
	} {
		if a.Status != http.StatusConflict {
			t.Error(a)
		}
	}
}

// plantSecondFactor sets one up over HTTP for the session of canary-user, uses
// it, and adds to secrets what must not be found anywhere.
func (s *accessServer) plantSecondFactor(t *testing.T, session string, secrets map[string]string) {
	t.Helper()
	u := &factorUser{accessServer: s, t: t, name: "canary-user", pw: secrets["new password"], session: session}
	u.secret = u.send(http.MethodPost, "/account/second-factor/new", session, nil).Secret
	u.turnOn()
	secrets["second factor"] = u.secret
	for i, code := range u.recovery[:3] {
		secrets[fmt.Sprint("recovery code ", i)] = code
	}
	u.login(u.recovery[0])
	u.login("canary-wrong-code")
	secrets["wrong code"] = "canary-wrong-code"
	code := u.code(0)
	if a := u.login(code); a.Status != http.StatusOK {
		t.Fatal(a)
	}
}
