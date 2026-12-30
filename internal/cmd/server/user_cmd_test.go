package server

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
	"github.com/WangYihang/Platypus/internal/user"
)

// What no access token may do, a script does here.
func TestMakeAdminAndSetPassword(t *testing.T) {
	ctx, db, now := t.Context(), storagetest.OpenDB(t), time.Now().UTC()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(db.Users().Create(ctx, &user.User{ID: "id-lee", Username: "lee", PasswordHash: "h", Role: user.RoleViewer, CreatedAt: now}))
	must(db.AuthTokens().CreateSession(ctx, &storage.UserSession{
		TokenID: "s-lee", SecretHash: []byte("x"), UserID: "id-lee", CreatedAt: now, ExpiresAt: now.Add(time.Hour), IdleExpiresAt: now.Add(time.Hour),
	}))
	file := func(pw string) newPasswordFlag {
		path := filepath.Join(t.TempDir(), "pw")
		must(os.WriteFile(path, []byte(pw+"\n"), 0o600))
		return newPasswordFlag{PasswordFile: path}
	}
	var out bytes.Buffer
	for want, err := range map[string]error{
		"password already":          makeAdmin(ctx, db, "lee", file("long enough now"), &out),
		"control characters":        makeAdmin(ctx, db, "ann\nlee", file("long enough now"), &out),
		"name of the server itself": makeAdmin(ctx, db, "system", file("long enough now"), &out),
		"at least 12":               makeAdmin(ctx, db, "ann", file("a fig, kite"), &out),
		"no user":                   setPassword(ctx, db, "ann", file("long enough now"), false, &out),
	} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v, want %q", err, want)
		}
	}
	must(makeAdmin(ctx, db, "lee", newPasswordFlag{}, &out))
	must(makeAdmin(ctx, db, "ann", file("long enough now"), &out))
	must(setPassword(ctx, db, "lee", file("another one now"), false, &out))
	for name, pw := range map[string]string{"lee": "another one now", "ann": "long enough now"} {
		if u, err := db.Users().GetByUsername(ctx, name); err != nil || u.Role != user.RoleAdmin || !user.VerifyPassword(u.PasswordHash, pw) {
			t.Errorf("%s: %+v, %v", name, u, err)
		}
	}
	if left, err := db.AuthTokens().ListSessionsForUser(ctx, "id-lee"); err != nil || len(left) != 0 {
		t.Errorf("%d sessions left, %v", len(left), err)
	}
	if rows, _, err := db.Activities().List(ctx, storage.AllHosts(), storage.ActivityFilter{Limit: 5}); err != nil || len(rows) != 3 {
		t.Errorf("activity log: %+v, %v", rows, err)
	}
}

func TestRemoveSecondFactor(t *testing.T) {
	t.Setenv("PLATYPUS_CA_KEK", strings.Repeat("ab", 32))
	ctx, db, now := context.Background(), storagetest.OpenDB(t), time.Now().UTC()
	for _, name := range []string{"alice", "bob"} {
		if err := db.Users().Create(ctx, &user.User{ID: "id-" + name, Username: name, PasswordHash: "h", Role: user.RoleAdmin, CreatedAt: now}); err != nil {
			t.Fatal(err)
		}
		if err := db.AuthTokens().CreateSession(ctx, &storage.UserSession{
			TokenID: "s-" + name, SecretHash: []byte("x"), UserID: "id-" + name, CreatedAt: now, ExpiresAt: now.Add(time.Hour), IdleExpiresAt: now.Add(time.Hour),
		}); err != nil {
			t.Fatal(err)
		}
	}
	err := db.SecondFactors().Change(ctx, "id-alice", func(f *storage.SecondFactorTx) error {
		return f.Set("JBSWY3DPEHPK3PXP", 1, []string{"hash"}, now)
	})
	if err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	for name, want := range map[string]string{"nobody": "there is no user", "bob": "has no second factor"} {
		if err := removeSecondFactor(ctx, db, name, &out); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", name, err, want)
		}
	}
	if err := removeSecondFactor(ctx, db, "alice", &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "of alice and ended 1 session") {
		t.Errorf("output: %s", out.String())
	}
	if _, err := db.SecondFactors().Get(ctx, "id-alice"); !errors.Is(err, storage.ErrNotFound) {
		t.Errorf("the second factor is still there: %v", err)
	}
	for name, want := range map[string]int{"alice": 0, "bob": 1} {
		if got, err := db.AuthTokens().ListSessionsForUser(ctx, "id-"+name); err != nil || len(got) != want {
			t.Errorf("%s has %d sessions, %v; want %d", name, len(got), err, want)
		}
	}
	rows, _, err := db.Activities().List(ctx, storage.AllHosts(), storage.ActivityFilter{Limit: 5})
	if err != nil || len(rows) != 1 || rows[0].Action != "user.second_factor_remove" || rows[0].TargetLabel != "alice" || rows[0].Meta != `{"sessions_revoked":1}` {
		t.Errorf("activity log: %+v, %v", rows, err)
	}
}

func TestRemovePasskeys(t *testing.T) {
	ctx, db, now := t.Context(), storagetest.OpenDB(t), time.Now().UTC()
	if err := db.Users().Create(ctx, &user.User{ID: "id-lee", Username: "lee", PasswordHash: "h", Role: user.RoleAdmin, CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	for id, givenBy := range map[string]string{"s-lee": "", "ptm_lee": "s-lee"} { // and one for terminals
		if err := db.AuthTokens().CreateSession(ctx, &storage.UserSession{
			TokenID: id, SecretHash: []byte("x"), UserID: "id-lee", GivenBy: givenBy, CreatedAt: now, ExpiresAt: now.Add(time.Hour), IdleExpiresAt: now.Add(time.Hour),
		}); err != nil {
			t.Fatal(err)
		}
	}
	var out bytes.Buffer
	if err := removePasskeys(ctx, db, "lee", &out); err == nil || !strings.Contains(err.Error(), "lee has no passkey") {
		t.Errorf("without one: %v", err)
	}
	p := &storage.Passkey{ID: "p", UserID: "id-lee", RPID: "platypus.example.com", Name: "Phone", Credential: "{}", CreatedAt: now}
	if err := db.Passkeys().Add(ctx, p, storage.Challenge{Hash: "c", Ends: now.Add(time.Minute)}, 1); err != nil {
		t.Fatal(err)
	}
	if err := removePasskeys(ctx, db, "lee", &out); err != nil || !strings.Contains(out.String(), "Removed 1 passkey(s) of lee and ended 2 session(s)") {
		t.Fatalf("%v: %s", err, out.String())
	}
	if left, err := db.Passkeys().OfUser(ctx, "id-lee"); err != nil || len(left) != 0 {
		t.Errorf("%d left, %v", len(left), err)
	}
	if left, err := db.AuthTokens().ListSessionsForUser(ctx, "id-lee"); err != nil || len(left) != 0 {
		t.Errorf("sessions left: %v, %v", left, err)
	}
	rows, _, err := db.Activities().List(ctx, storage.AllHosts(), storage.ActivityFilter{Limit: 5})
	if err != nil || len(rows) != 1 || rows[0].Action != "user.passkeys_remove" || rows[0].Meta != `{"passkeys":1,"sessions_revoked":2}` {
		t.Errorf("activity log: %+v, %v", rows, err)
	}
}

func TestSetPasswordRemovesPasskeys(t *testing.T) {
	ctx, db, now := t.Context(), storagetest.OpenDB(t), time.Now().UTC()
	if err := db.Users().Create(ctx, &user.User{ID: "id-lee", Username: "lee", PasswordHash: "h", Role: user.RoleAdmin, CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	p := &storage.Passkey{ID: "p", UserID: "id-lee", RPID: "platypus.example.com", Name: "Phone", Credential: "{}", CreatedAt: now}
	if err := db.Passkeys().Add(ctx, p, storage.Challenge{Hash: "c", Ends: now.Add(time.Minute)}, 1); err != nil {
		t.Fatal(err)
	}
	pw := filepath.Join(t.TempDir(), "pw")
	if err := os.WriteFile(pw, []byte("long enough now"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		remove bool
		left   int
		meta   string
	}{
		{false, 1, `{"password_changed":true,"sessions_revoked":0,"tokens_revoked":0}`},
		{true, 0, `{"passkeys_removed":1,"password_changed":true,"sessions_revoked":0,"tokens_revoked":0}`},
	} {
		if err := setPassword(ctx, db, "lee", newPasswordFlag{PasswordFile: pw}, step.remove, &bytes.Buffer{}); err != nil {
			t.Fatal(err)
		}
		left, err := db.Passkeys().OfUser(ctx, "id-lee")
		if err != nil || len(left) != step.left {
			t.Errorf("remove %v: %d left, %v", step.remove, len(left), err)
		}
		rows, _, err := db.Activities().List(ctx, storage.AllHosts(), storage.ActivityFilter{Limit: 1})
		if err != nil || len(rows) != 1 || rows[0].Meta != step.meta {
			t.Errorf("remove %v: activity log %+v, %v", step.remove, rows, err)
		}
	}
}

// The commands tell the channels of the server too: they are a way to become an
// administrator that no page shows.
func TestCommandsTellTheChannels(t *testing.T) {
	t.Setenv("PLATYPUS_CA_KEK", strings.Repeat("ab", 32))
	ctx, db, now := t.Context(), storagetest.OpenDB(t), time.Now().UTC()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	ch := &storage.AlertChannel{Name: "Ops", Kind: "json", Enabled: true, Language: "en-US", TimeZone: "UTC", Events: storage.AccountEvents}
	must(db.Alerts().CreateChannel(ctx, ch, storage.ChannelSettings{"url": "https://x.example"}, 20, "", now))
	for _, name := range []string{"lee", "bob"} {
		must(db.Users().Create(ctx, &user.User{ID: "id-" + name, Username: name, PasswordHash: "h", Role: user.RoleViewer, CreatedAt: now}))
	}
	n := 0
	addPasskey := func() {
		n++
		must(db.Passkeys().Add(ctx, &storage.Passkey{ID: "p", UserID: "id-lee", RPID: "platypus.example.com", Name: "Phone", Credential: "{}", CreatedAt: now},
			storage.Challenge{Hash: strings.Repeat("c", n), Ends: now.Add(time.Minute)}, 1))
	}
	pw := newPasswordFlag{PasswordFile: filepath.Join(t.TempDir(), "pw")}
	must(os.WriteFile(pw.PasswordFile, []byte("long enough now"), 0o600))
	var out bytes.Buffer
	seen := 0
	told := func(what string, want ...string) {
		t.Helper()
		rows, err := db.QueryContext(ctx, `SELECT event || ' ' || data FROM event_notices ORDER BY id`)
		must(err)
		defer func() { _ = rows.Close() }()
		var got []string
		for rows.Next() {
			var s string
			must(rows.Scan(&s))
			got = append(got, s)
		}
		got, seen = got[seen:], len(got)
		if len(want) == 0 != (len(got) == 0) || len(got) > 1 {
			t.Errorf("%s: told %q", what, got)
			return
		}
		for _, w := range want {
			if !strings.Contains(got[0], w) || !strings.Contains(got[0], `"type":"system"`) || strings.Contains(got[0], "long enough now") {
				t.Errorf("%s: no %s in %s", what, w, got[0])
			}
		}
	}
	must(makeAdmin(ctx, db, "lee", newPasswordFlag{}, &out))
	told("a user who was there", storage.EventNewAdmin, `"user":"lee"`)
	must(makeAdmin(ctx, db, "ann", pw, &out))
	told("a new one", storage.EventNewAdmin, `"user":"ann"`)
	must(setPassword(ctx, db, "lee", pw, false, &out))
	told("a password of an administrator", storage.EventProtectionRemoved, `["password"]`)
	must(setPassword(ctx, db, "bob", pw, false, &out))
	told("a password of a viewer")
	addPasskey()
	must(setPassword(ctx, db, "lee", pw, true, &out))
	told("a password and the passkeys", storage.EventProtectionRemoved, `["password","passkeys"]`, `"password_alone":true`)
	addPasskey()
	must(removePasskeys(ctx, db, "lee", &out))
	told("the passkeys", storage.EventProtectionRemoved, `["passkeys"]`)
	must(db.SecondFactors().Change(ctx, "id-bob", func(f *storage.SecondFactorTx) error { return f.Set("JBSWY3DPEHPK3PXP", 1, nil, now) }))
	must(removeSecondFactor(ctx, db, "bob", &out))
	told("the second factor", storage.EventProtectionRemoved, `["second_factor"]`)
}
