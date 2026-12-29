package access

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/translate"
	"github.com/WangYihang/Platypus/internal/utils/config"
)

// toldScene is a server with a channel that is told of accounts and rights.
type toldScene struct {
	*accessServer
	owner string
	seen  map[string]bool
}

func newToldScene(t *testing.T) *toldScene {
	t.Helper()
	s := newPasskeyServer(t)
	s.role(t, "helpdesk", "admin:users", "hosts:read", "projects:read")
	s.role(t, "ops", "hosts:read")
	_, err := s.db.ExecContext(t.Context(), `UPDATE hosts SET approval_status = 'approved'`)
	must(t, err)
	ch := &storage.AlertChannel{Name: "Ops", Kind: "json", Enabled: true, Language: translate.English, TimeZone: "UTC", Events: storage.AccountEvents}
	must(t, s.db.Alerts().CreateChannel(t.Context(), ch, storage.ChannelSettings{"url": "https://x.example"}, 20, s.root.ID, time.Now()))
	return &toldScene{s, s.sessionOf(t, s.root.ID), map[string]bool{}}
}

// told are the events since the last call, in short.
func (s *toldScene) told(t *testing.T) []string {
	t.Helper()
	activity.GetRecorder().Flush(t.Context())
	rows, err := s.db.QueryContext(t.Context(), `SELECT id, event, data FROM event_notices WHERE event LIKE 'account.%' ORDER BY id`)
	must(t, err)
	var found [][3]string
	for rows.Next() {
		var n [3]string
		must(t, rows.Scan(&n[0], &n[1], &n[2]))
		found = append(found, n)
	}
	must(t, rows.Close())
	out := []string{}
	for _, n := range found {
		id, event, raw := n[0], n[1], n[2]
		if s.seen[id] {
			continue
		}
		s.seen[id] = true
		var data storage.EventData
		must(t, json.Unmarshal([]byte(raw), &data))
		if strings.Contains(raw, accountPassword) || strings.Contains(raw, "plt_") {
			t.Errorf("a secret in %s", raw)
		}
		a := data.Account
		var log struct{ Items []struct{ ID int64 } }
		if s.get(t, fmt.Sprintf("/api/v1/activities?scope=global&id=%d", a.ActivityID), s.owner, &log); len(log.Items) != 1 || log.Items[0].ID != a.ActivityID {
			t.Errorf("%s leads to %+v", raw, log.Items)
		}
		words := []string{strings.TrimPrefix(event, "account."), data.Actor.Name + ":", a.User, a.Role, strings.Join(a.Users, "+"), strings.Join(a.Removed, "+"),
			a.TokenName, strings.Join(a.Can, "+"), a.Method}
		if a.RequiredOf != "" {
			words = append(words, "of "+a.RequiredOf)
		}
		for _, w := range []struct {
			word string
			is   bool
		}{{"alone", a.PasswordAlone}, {"changed", a.Changed}, {"right", a.RightPassword}, {"without a code", a.NoCode}, {"last", a.LastToday}} {
			if w.is {
				words = append(words, w.word)
			}
		}
		if a.Failures > 0 {
			words = append(words, fmt.Sprint(a.Failures))
		}
		out = append(out, strings.Join(slices.DeleteFunc(words, func(w string) bool { return w == "" }), " "))
	}
	return out
}

func (s *toldScene) want(t *testing.T, what string, want ...string) {
	t.Helper()
	if got := s.told(t); !slices.Equal(got, want) && len(got)+len(want) > 0 {
		t.Errorf("%s: told %q, want %q", what, got, want)
	}
}

// ok makes a request that must work.
func (s *toldScene) ok(t *testing.T, method, path, as, body string) *httptest.ResponseRecorder {
	t.Helper()
	w := s.do(method, "/api/v1"+path, as, body)
	if w.Code >= 300 {
		t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body)
	}
	return w
}

func with(fields string) string { return "{" + fields + "," + proof(accountPassword, "") + "}" }

// Every way to a new administrator, and what is next to it.
func TestToldOfANewAdministrator(t *testing.T) {
	s := newToldScene(t)
	create := func(name, role string) {
		s.ok(t, http.MethodPost, "/users", s.owner, with(`"username":"`+name+`","password":"long enough","role":"`+role+`"`))
	}
	create("ann", "viewer")
	create("lina", "ops")
	s.want(t, "ordinary users")
	create("bob", "admin")
	s.want(t, "a new user", "new_admin root: bob")
	create("desk@example.com", "helpdesk")
	s.want(t, "a role with admin:users", "new_admin root: de***@example.com helpdesk")

	s.session(t, "lee", "viewer", "", "")
	role := func(to string) {
		s.ok(t, http.MethodPatch, "/users/u-lee", s.owner, with(`"role":"`+to+`"`))
	}
	role("ops")
	s.want(t, "another ordinary role")
	role("helpdesk")
	s.want(t, "to a role with admin:users", "new_admin root: lee helpdesk")
	role("admin")
	s.want(t, "to admin", "new_admin root: lee")
	role("helpdesk")
	role("viewer")
	s.want(t, "fewer rights")
	if w := s.do(http.MethodPatch, "/api/v1/users/u-lee", s.sessionOf(t, "u-lee"), with(`"role":"admin"`)); w.Code != http.StatusForbidden {
		t.Errorf("a viewer: %d", w.Code)
	}
	s.want(t, "refused")

	perms := func(slug, list string) {
		s.ok(t, http.MethodPatch, "/admin/roles/"+slug, s.owner, with(`"permissions":[`+list+`]`))
	}
	perms("ops", `"hosts:read","hosts:exec"`)
	s.want(t, "a role gets an ordinary right")
	perms("ops", `"hosts:read","admin:settings"`)
	s.want(t, "a role in use gets a right over the server", "new_admin root: ops lina")
	perms("ops", `"hosts:read","admin:settings"`)
	s.want(t, "the same again")
	s.role(t, "unused", "hosts:read")
	perms("unused", `"admin:settings"`)
	s.want(t, "a role nobody has")
}

// What somebody else takes away is told, on each way, what users do themselves
// is not.
func TestToldOfRemovedProtection(t *testing.T) {
	s := newToldScene(t)
	links := &linkScene{accessServer: s.accessServer}
	s.session(t, "lee", "viewer", "", "")
	s.giveSecondFactor(t, "u-lee")
	s.ok(t, http.MethodPost, "/users/u-lee/second-factor/remove", s.owner, with(`"x":1`))
	s.want(t, "the second factor", "protection_removed root: lee second_factor alone")

	key := s.giveSecondFactor(t, "u-lee")
	s.ok(t, http.MethodPost, "/account/second-factor/remove", s.sessionOf(t, "u-lee"), "{"+proof(accountPassword, codeOf(t, key, 0))+"}")
	s.want(t, "their own second factor")

	id := s.addPasskey(t, s.sessionOf(t, "u-lee"), newAuthenticator(t))
	s.ok(t, http.MethodPost, "/account/passkeys/"+id+"/remove", s.sessionOf(t, "u-lee"), "{"+proof(accountPassword, "")+"}")
	s.want(t, "their own passkey")

	s.addPasskey(t, s.sessionOf(t, "u-lee"), newAuthenticator(t))
	s.ok(t, http.MethodPatch, "/users/u-lee", s.owner, `{"password":"`+accountPassword+`"}`)
	s.want(t, "a password reset that keeps them")
	s.giveSecondFactor(t, "u-lee")
	s.ok(t, http.MethodPost, "/users/u-lee/passkeys/remove", s.owner, with(`"x":1`))
	s.want(t, "the passkeys, the second factor stays", "protection_removed root: lee passkeys")
	must(t, s.db.SecondFactors().Change(t.Context(), "u-lee", func(tx *storage.SecondFactorTx) error { return tx.Remove() }))

	s.addPasskey(t, s.sessionOf(t, "u-lee"), newAuthenticator(t))
	s.ok(t, http.MethodPatch, "/users/u-lee", s.owner, `{"password":"`+accountPassword+`","remove_passkeys":true}`)
	s.want(t, "with a password reset", "protection_removed root: lee passkeys alone")

	s.addPasskey(t, s.sessionOf(t, "u-lee"), newAuthenticator(t))
	secret := links.made(t, s.owner, "/users/u-lee/password-link", `{"remove_passkeys":true}`)
	s.want(t, "a link that nobody used")
	if code, msg := links.use("/password", secret, `,"password":"`+accountPassword+`"`); code != http.StatusOK {
		t.Fatalf("%d %s", code, msg)
	}
	s.want(t, "by the link, which root made", "protection_removed root: lee passkeys alone")
	s.ok(t, http.MethodPatch, "/users/u-lee", s.owner, `{"password":"`+accountPassword+`","remove_passkeys":true}`)
	s.want(t, "there were none")
}

func TestToldOfWideTokens(t *testing.T) {
	s := newToldScene(t)
	made := func(name, as, projects, perms string) string {
		var out struct {
			TokenID string `json:"token_id"`
		}
		must(t, json.Unmarshal(s.ok(t, http.MethodPost, "/account/pat", as, tokenDoc(name, projects, perms, "")).Body.Bytes(), &out))
		return out.TokenID
	}
	made("reads", s.owner, `"all"`, `["hosts:read","files:read","inventory:read"]`)
	small := made("one project", s.owner, `["here"]`, `["hosts:read","hosts:exec"]`)
	s.want(t, "few rights")
	made("runs", s.owner, `"all"`, `["hosts:read","hosts:exec"]`)
	made("manages", s.owner, `"all"`, `["admin:settings","hosts:exec"]`)
	s.want(t, "wide rights", "wide_token root: root runs run_commands", "wide_token root: root manages manage_server+run_commands")
	member := s.session(t, "lee", "viewer", s.here.id, "admin")
	made("of a member", member, `"all"`, `["hosts:read","hosts:exec"]`)
	s.want(t, "all projects of somebody who is in one")

	put := func(name, projects, perms string) {
		s.ok(t, http.MethodPut, "/account/pat/"+small, s.owner, tokenDoc(name, projects, perms, ""))
	}
	put("renamed", `["here"]`, `["hosts:read","hosts:exec"]`)
	put("renamed", `["there"]`, `["hosts:read","hosts:exec"]`)
	s.want(t, "another one, but not wide")
	put("renamed", `["here","there"]`, `["hosts:read","hosts:exec"]`)
	s.want(t, "every project by its name", "wide_token root: root renamed run_commands changed")
	put("renamed", `"all"`, `["hosts:read","hosts:exec"]`)
	s.want(t, "all of them", "wide_token root: root renamed run_commands changed")
	put("again", `"all"`, `["hosts:read","hosts:exec"]`)
	put("again", `"all"`, `["hosts:exec"]`)
	s.ok(t, http.MethodPost, "/account/pat/"+small+"/secret", s.owner, `{"old_secret_seconds":0}`)
	s.want(t, "a name, fewer rights and a new secret")

	var code struct{ Code string }
	must(t, json.Unmarshal(s.ok(t, http.MethodPost, "/account/cli-codes", s.owner, `{"name":"laptop"}`).Body.Bytes(), &code))
	s.want(t, "a code that nobody used")
	s.ok(t, http.MethodPost, "/auth/cli-codes/exchange", "", `{"code":"`+code.Code+`"}`)
	s.want(t, "platypus-cli login", "wide_token root: root laptop manage_server+run_commands+change_hosts+read_secrets")
}

// Each right that leads to the hosts or to secrets is wide in all projects, also
// for somebody who has it as a member of each.
func TestToldOfEachWideRight(t *testing.T) {
	s := newToldScene(t)
	s.role(t, "both", "hosts:read", "files:write")
	lee := s.session(t, "lee", "viewer", s.here.id, "both")
	must(t, s.db.Projects().AddMember(t.Context(), s.there.id, "u-lee", "both"))
	for perm, can := range map[string]string{
		"hosts:exec": "run_commands", "files:write": "change_hosts", "files:delete": "change_hosts", "rpc:invoke": "change_hosts", "plugins:manage": "change_hosts",
		"desktops:open": "change_hosts", "tunnels:open": "change_hosts",
		"projects:secrets": "read_secrets", "projects:pki": "read_secrets", "hosts:enroll": "read_secrets", "inventory:secrets": "read_secrets",
	} {
		s.ok(t, http.MethodPost, "/account/pat", s.owner, tokenDoc("x", `"all"`, `["`+perm+`"]`, ""))
		s.want(t, perm, "wide_token root: root x "+can)
		s.ok(t, http.MethodPost, "/account/pat", s.owner, tokenDoc("x", `["here"]`, `["`+perm+`"]`, ""))
		s.want(t, perm+" in one project")
	}
	for _, projects := range []string{`"all"`, `["here","there"]`} {
		s.ok(t, http.MethodPost, "/account/pat", lee, tokenDoc("x", projects, `["files:write"]`, ""))
		s.want(t, "a member of each, for "+projects, "wide_token lee: lee x change_hosts")
	}
}

// A new password of an administrator, unless it is their own doing, and a second
// factor that fewer users must have.
func TestToldOfNewPasswordAndRequirement(t *testing.T) {
	s := newToldScene(t)
	links := &linkScene{accessServer: s.accessServer}
	s.session(t, "ada", "admin", "", "")
	s.session(t, "desk", "helpdesk", "", "")
	reset := with(`"password":"` + accountPassword + `"`)
	s.ok(t, http.MethodPatch, "/users/u-ada", s.owner, reset)
	s.ok(t, http.MethodPatch, "/users/u-desk", s.owner, reset)
	s.want(t, "by root", "protection_removed root: ada password alone", "protection_removed root: desk password alone")
	s.addPasskey(t, s.sessionOf(t, "u-ada"), newAuthenticator(t))
	s.ok(t, http.MethodPatch, "/users/u-ada", s.owner, with(`"password":"`+accountPassword+`","remove_passkeys":true`))
	s.want(t, "with the passkeys", "protection_removed root: ada password+passkeys alone")
	if code, msg := links.use("/password", links.made(t, s.owner, "/users/u-ada/password-link", `{`+proof(accountPassword, "")+`}`), `,"password":"`+accountPassword+`"`); code != http.StatusOK {
		t.Fatalf("%d %s", code, msg)
	}
	s.want(t, "by a link of root", "protection_removed root: ada password alone")
	s.ok(t, http.MethodPatch, "/auth/password", s.sessionOf(t, "u-ada"), `{"old_password":"`+accountPassword+`","new_password":"another long password"}`)
	s.want(t, "their own")

	s.giveSecondFactor(t, s.root.ID)
	require := func(who string) {
		s.ok(t, http.MethodPut, "/admin/settings/auth.require_second_factor", s.owner, `{"value":"`+who+`"}`)
	}
	require("administrators")
	require("everybody")
	s.want(t, "more")
	require("administrators")
	s.want(t, "less", "protection_removed root: second_factor_requirement of administrators")
	require("administrators")
	s.want(t, "the same")
	s.ok(t, http.MethodDelete, "/admin/settings/auth.require_second_factor", s.owner, "")
	s.want(t, "back to the default", "protection_removed root: second_factor_requirement of nobody")
}

// from makes a request from an address.
func (s *toldScene) from(address, path, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, "/api/v1"+path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.RemoteAddr = address
	w := httptest.NewRecorder()
	s.engine.ServeHTTP(w, r)
	return w
}

func (s *toldScene) login(t *testing.T, name, address, password, code string, want int) {
	t.Helper()
	if w := s.from(address, "/auth/login", `{"username":"`+name+`","password":"`+password+`","code":"`+code+`"}`); w.Code != want {
		t.Errorf("%s from %s: %d %s, want %d", name, address, w.Code, w.Body, want)
	}
}

// older moves the activity log into the past.
func (s *toldScene) older(t *testing.T, days int) {
	t.Helper()
	activity.GetRecorder().Flush(t.Context())
	rows, err := s.db.QueryContext(t.Context(), `SELECT id, at FROM activities`)
	must(t, err)
	at := map[int64]time.Time{}
	for rows.Next() {
		var id int64
		var when time.Time
		must(t, rows.Scan(&id, &when))
		at[id] = when.AddDate(0, 0, -days)
	}
	must(t, rows.Close())
	for id, when := range at {
		_, err := s.db.ExecContext(t.Context(), `UPDATE activities SET at = ? WHERE id = ?`, when, id)
		must(t, err)
	}
}

func TestToldOfANewNetwork(t *testing.T) {
	s := newToldScene(t)
	in := func(name, address string) { s.login(t, name, address, accountPassword, "", http.StatusOK) }
	in("root", "203.0.113.8:1")
	s.want(t, "the first sign-in")
	in("root", "203.0.200.1:1")
	in("root", "[::ffff:203.0.113.9]:1")
	in("root", "127.0.0.1:1")
	in("root", "[::1]:1")
	s.want(t, "the same network, and the server itself")
	in("root", "198.51.100.7:1")
	s.want(t, "another network", "new_network root: root password")
	in("root", "198.51.100.7:1")
	in("root", "[2001:db8:1::1]:1")
	s.want(t, "it is known, IPv6 is not", "new_network root: root password")
	in("root", "[2001:db8:ffff::1]:1")
	s.want(t, "the same 32 bits")
	in("root", "[2001:db9::1]:1")
	s.want(t, "other 32 bits", "new_network root: root password")

	s.session(t, "lee", "viewer", s.here.id, "admin")
	in("lee", "203.0.113.8:1")
	in("lee", "198.51.100.7:1")
	s.want(t, "no administrator")
	s.login(t, "root", "192.88.99.1:1", "wrong", "", http.StatusUnauthorized)
	s.want(t, "a sign-in that failed")

	s.older(t, 89)
	in("root", "203.0.113.8:1")
	s.want(t, "89 days later")
	s.older(t, 91)
	in("root", "203.0.113.8:1")
	s.want(t, "91 days later", "new_network root: root password")

	// By the other ways.
	key := newAuthenticator(t)
	s.addPasskey(t, s.sessionOf(t, s.root.ID), key)
	body, err := json.Marshal(map[string]any{"credential": key.get(t, s.passkeyOptions(t, "/auth/passkey/options", ""))})
	must(t, err)
	if w := s.from("192.88.99.1:1", "/auth/passkey", string(body)); w.Code != http.StatusOK {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	s.want(t, "with a passkey", "new_network root: root passkey")
	var code struct{ Code string }
	must(t, json.Unmarshal(s.ok(t, http.MethodPost, "/account/terminal-codes", s.owner, `{"name":"laptop"}`).Body.Bytes(), &code))
	if w := s.from("100.100.1.1:1", "/auth/terminal-codes/exchange", `{"code":"`+code.Code+`"}`); w.Code != http.StatusCreated {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	s.want(t, "platypus-cli login --terminal", "new_network root: root command_line_code")
}

// Behind a proxy that the server does not trust, all have its address.
func TestNoNewNetworkBehindAnUnknownProxy(t *testing.T) {
	s := newToldScene(t)
	for _, real := range []string{"203.0.113.8", "198.51.100.7"} {
		w := s.doWith(http.MethodPost, "/api/v1/auth/login", "", `{"username":"root","password":"`+accountPassword+`"}`, http.Header{"X-Forwarded-For": {real}})
		if w.Code != http.StatusOK {
			t.Fatal(w.Code, w.Body)
		}
	}
	s.want(t, "two people")
}

// Many failures are told once a day for a user, of five users a day, by all
// replicas together and also after a restart.
func TestToldOfFailedSignIns(t *testing.T) {
	s := newToldScene(t)
	n := 0
	// wrong signs in from an address of its own each time: one address may not
	// try that often.
	wrong := func(on *toldScene, name string, times int, password, code string) {
		t.Helper()
		for range times {
			n++
			on.login(t, name, fmt.Sprintf("198.51.%d.%d:1", n/250, n%250), password, code, http.StatusUnauthorized)
		}
	}
	names := []string{"a1", "a2", "a3", "a4", "a5", "a6"}
	for _, name := range append(names, "lee") {
		s.session(t, name, "viewer", "", "")
	}
	wrong(s, "nobody", 10, "wrong", "")
	wrong(s, "a1", 9, "wrong", "")
	s.want(t, "nine, and a name that is not there")
	s.login(t, "a1", "203.0.113.8:1", accountPassword, "", http.StatusOK)
	wrong(s, "a1", 9, "wrong", "")
	s.want(t, "nine after a sign-in")

	replica := &toldScene{&accessServer{db: s.db, root: s.root}, "", s.seen}
	replica.run(t, t.TempDir(), &config.Options{})
	wrong(replica, "a1", 1, "wrong", "")
	s.want(t, "the tenth, on another replica", "failed_sign_ins : a1 10")
	for i, name := range names[1:] {
		wrong(s, name, 10, "wrong", "")
		want := "failed_sign_ins : " + name + " 10"
		switch i {
		case 3:
			s.want(t, name, strings.Replace(want, " 10", " last 10", 1))
		case 4:
			s.want(t, "the sixth user")
		default:
			s.want(t, name, want)
		}
	}

	// Guessing at many names does not hide a password that is known.
	s.giveSecondFactor(t, "u-lee")
	wrong(replica, "lee", 4, accountPassword, "000000")
	s.want(t, "four wrong codes")
	wrong(replica, "lee", 1, accountPassword, "000000")
	s.want(t, "five", "failed_sign_ins : lee right 5")

	// Nor does it hide the guessing at an administrator.
	wrong(s, "root", 10, "wrong", "")
	s.want(t, "an administrator", "failed_sign_ins : root 10")
	s.giveSecondFactor(t, s.root.ID)
	wrong(s, "root", 5, accountPassword, "000000")
	s.want(t, "and their codes", "failed_sign_ins : root right 5")

	// After a restart, on the next day.
	s.older(t, 1)
	_, err := s.db.ExecContext(t.Context(), `UPDATE server_state SET value = REPLACE(value, ?, ?) WHERE key = ?`,
		time.Now().UTC().Format(time.DateOnly), time.Now().UTC().AddDate(0, 0, -1).Format(time.DateOnly), storage.StateFailuresTold)
	must(t, err)
	next := &toldScene{&accessServer{db: s.db, root: s.root}, "", s.seen}
	next.run(t, t.TempDir(), &config.Options{})
	wrong(next, "a6", 10, "wrong", "")
	s.want(t, "the next day", "failed_sign_ins : a6 10")
}

// After an upgrade no channel is told, and somebody is asked once.
func TestAccountEventsAfterAnUpgrade(t *testing.T) {
	s := newAccessServer(t)
	root := s.sessionOf(t, s.root.ID)
	asks := func() bool {
		var page struct {
			Ask bool `json:"ask_account_events"`
		}
		s.get(t, "/api/v1/admin/alert_channels", root, &page)
		return page.Ask
	}
	if asks() {
		t.Error("asks without a channel")
	}
	events := func() (all [][]string) {
		channels, _, err := s.db.Alerts().ChannelsPage(t.Context(), "", storage.PageOpts{Limit: 50})
		must(t, err)
		for _, ch := range channels {
			all = append(all, ch.Events)
		}
		return all
	}
	for _, name := range []string{"a", "b"} {
		ch := &storage.AlertChannel{Name: name, Kind: "json", Enabled: true, Language: translate.English, TimeZone: "UTC", Events: []string{storage.EventServerDiskLow}}
		must(t, s.db.Alerts().CreateChannel(t.Context(), ch, storage.ChannelSettings{"url": "https://x.example"}, 20, s.root.ID, time.Now()))
	}
	if !asks() {
		t.Error("does not ask")
	}
	s.role(t, "settings", "admin:settings")
	few := s.session(t, "few", "settings", "", "")
	answer := func(as, body string, want int) string {
		t.Helper()
		w := s.do(http.MethodPost, "/api/v1/admin/alert_channels/account_events", as, body)
		if w.Code != want {
			t.Errorf("%s: %d %s, want %d", body, w.Code, w.Body, want)
		}
		return w.Body.String()
	}
	answer(root, `{}`, http.StatusBadRequest)
	answer(few, `{"on":true}`, http.StatusForbidden)
	if !asks() {
		t.Error("a refusal counts as an answer")
	}
	if got := answer(root, `{"on":true}`, http.StatusOK); !strings.Contains(got, `"changed":2`) {
		t.Error(got)
	}
	for _, e := range events() {
		if len(e) != 1+len(storage.AccountEvents) {
			t.Errorf("a channel has %v", e)
		}
	}
	if got := answer(root, `{"on":true}`, http.StatusOK); asks() || !strings.Contains(got, `"changed":0`) {
		t.Error("again: " + got)
	}

	_, err := s.db.ExecContext(t.Context(), `DELETE FROM server_state WHERE key = ?`, storage.StateAccountEventsAnswered)
	must(t, err)
	_, err = s.db.ExecContext(t.Context(), `UPDATE alert_channels SET events = 'server.disk_low' WHERE project_id IS NULL`)
	must(t, err)
	answer(few, `{"on":false}`, http.StatusOK)
	if e := events(); asks() || len(e[0]) != 1 {
		t.Errorf("left off: %v", e)
	}

	// A new one has them, unless its maker may not read the activity log.
	for as, want := range map[string]int{root: 6, few: 1} {
		w := s.do(http.MethodPost, "/api/v1/admin/alert_channels", as, `{"kind":"json","name":"new","settings":{"url":"https://hooks.example.com/x"}}`)
		var made struct{ Events []string }
		_ = json.Unmarshal(w.Body.Bytes(), &made)
		if w.Code != http.StatusCreated || len(made.Events) != want {
			t.Errorf("%d %s, want %d events", w.Code, w.Body, want)
		}
	}
}

// An invitation is for ordinary roles only, so it tells nothing.
func TestNotToldOfInvitations(t *testing.T) {
	s := newToldScene(t)
	links := &linkScene{accessServer: s.accessServer}
	secret := links.invite(t, s.owner, "viewer")
	if code, msg := links.use("/account", secret, ann); code != http.StatusCreated {
		t.Fatalf("%d %s", code, msg)
	}
	s.want(t, "an invitation")
}

// Administrators have a limit too, and it is not used up by others.
func TestFailedSignInsOfAdministrators(t *testing.T) {
	s := newToldScene(t)
	fail := func(id string, administrator bool) {
		for range storage.WrongPasswords {
			must(t, s.db.Activities().Record(t.Context(), &storage.Activity{
				At: time.Now().UTC(), ActorType: storage.ActorTypeSystem, Category: storage.CategoryAuth, Action: "user.login_failed", Outcome: storage.OutcomeDenied,
				TargetType: "user", TargetID: id, Meta: `{"reason":"bad_password"}`,
				Tells: []storage.AccountEvent{{Event: storage.EventFailedSignIns, Account: storage.EventAccount{User: id}, Administrator: administrator}},
			}))
		}
	}
	for i := range 25 {
		fail(fmt.Sprintf("user-%d", i), false)
		fail(fmt.Sprintf("admin-%d", i), true)
	}
	var users, admins, last int
	for _, told := range s.told(t) {
		if strings.Contains(told, "admin-") {
			admins++
		} else {
			users++
		}
		if strings.Contains(told, " last ") {
			last++
		}
	}
	if users != 5 || admins != 20 || last != 2 {
		t.Errorf("told of %d users and %d administrators, %d times that it is the last", users, admins, last)
	}
}

// The web page asks for the code in a second step, so a sign-in without one is
// told only when many in a row end there.
func TestToldOfMissingCodes(t *testing.T) {
	s := newToldScene(t)
	s.session(t, "lee", "viewer", "", "")
	key := s.giveSecondFactor(t, "u-lee")
	n := 0
	stop := func(times int) {
		t.Helper()
		for range times {
			n++
			s.login(t, "lee", fmt.Sprintf("198.51.100.%d:1", n), accountPassword, "", http.StatusUnauthorized)
		}
	}
	stop(9)
	s.login(t, "lee", "203.0.113.8:1", accountPassword, codeOf(t, key, 0), http.StatusOK)
	stop(9)
	s.want(t, "nine, and nine after a sign-in")
	stop(1)
	s.want(t, "ten", "failed_sign_ins : lee right without a code 10")
	stop(20)
	s.want(t, "again on the same day")
}
