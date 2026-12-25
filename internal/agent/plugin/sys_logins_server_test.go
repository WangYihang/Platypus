//go:build linux

package plugin_test

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/storage"
)

// TestSysLoginsLinux_CollectedByServer runs the server's collection
// against the real plugin over logs of the test, down to the database.
func TestSysLoginsLinux_CollectedByServer(t *testing.T) {
	if !inPrivateLogs(t) {
		return
	}
	now := time.Now()
	writeLoginsFixtures(t, now)
	reg := installLogins(t)
	db, host := serverWithHost(t, "agent-logins")
	links := serveRegistry(t, reg, "agent-logins")
	ctx := context.Background()
	collect := func() inventory.AuthCollection {
		t.Helper()
		start := time.Now()
		res, err := inventory.CollectAuthEvents(ctx, links, db, host)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("%d new events in %s, warnings %q", res.NewEvents, time.Since(start).Round(time.Millisecond), res.Warnings)
		return res
	}
	list := func(f storage.AuthEventFilter) []*storage.AuthEvent {
		t.Helper()
		f.HostID = host.ID
		events, _, err := db.AuthEvents().List(ctx, storage.AllHosts(), f, "", 10_000)
		if err != nil {
			t.Fatal(err)
		}
		return events
	}

	// wtmp 3, btmp 8000, auth.log 2.
	if res := collect(); res.NewEvents != 8_005 {
		t.Errorf("%d new events; want 8005", res.NewEvents)
	}
	logins := list(storage.AuthEventFilter{Kind: storage.AuthKindLogin})
	if len(logins) != 1 {
		t.Fatalf("%d logins; want the one that both logs have", len(logins))
	}
	if e := logins[0]; !slices.Equal(e.Sources, []string{"auth_log", "wtmp"}) || e.User != "alice" || e.RemoteIP != "192.0.2.1" ||
		e.TTY != "pts/0" || e.KeyFingerprint != "SHA256:abc" || e.Session == nil || (e.Session.EndUs-e.TsUs)/1_000_000 < 3599 {
		t.Errorf("login = %+v, session %+v", e, e.Session)
	}
	if sudo := list(storage.AuthEventFilter{Kind: storage.AuthKindSudo}); len(sudo) != 1 || sudo[0].Command != "/bin/ls" || sudo[0].TargetUser != "root" {
		t.Errorf("sudo = %+v", sudo)
	}
	if failed := list(storage.AuthEventFilter{Kind: storage.AuthKindLoginFailed, User: "root"}); len(failed) != 8_000 {
		t.Errorf("%d failed logins of root, a known user; want 8000", len(failed))
	}
	states, err := db.AuthEvents().Sources(ctx, host.ID)
	if err != nil {
		t.Fatal(err)
	}
	if s := states["utmp"]; s == nil || len(s.Sessions) != 1 || s.Sessions[0].User != "alice" {
		t.Errorf("utmp = %+v", s)
	}
	all, logs := inventory.AuthEventsCoverage(states)
	if all.FromUnix == nil || logs["wtmp"].FromUnix == nil || *logs["wtmp"].FromUnix != now.Add(-3*time.Hour).Unix() || len(all.Gaps) != 0 {
		t.Errorf("coverage = %+v of %+v", all, logs)
	}

	// Nothing new, then a login.
	if res := collect(); res.NewEvents != 0 {
		t.Errorf("%d events stored again", res.NewEvents)
	}
	f, err := os.OpenFile("/var/log/wtmp", os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write(utmpRecord(7, "bob", "pts/1", "192.0.2.2", time.Now())); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if res := collect(); res.NewEvents != 1 || list(storage.AuthEventFilter{})[0].User != "bob" {
		t.Errorf("after bob: %+v", res)
	}
	for _, e := range list(storage.AuthEventFilter{}) {
		if strings.Contains(e.Command+e.User+e.Reason, "hunter2") {
			t.Errorf("a secret was stored: %+v", e)
		}
	}
}
