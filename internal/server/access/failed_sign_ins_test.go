package access

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/utils/config"
)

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
