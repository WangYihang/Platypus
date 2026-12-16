package storage

import (
	"context"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/user"
)

// Every hosts column but last_seen_at must be in the UPDATE OF list of
// host_list_rev_host_update, or a change to it would not move the
// revision and the fleet would keep answering 304.
func TestHostListRevs_UpdateTriggerCoversEveryColumn(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })

	var trigger string
	if err := db.QueryRow(`SELECT sql FROM sqlite_master WHERE type = 'trigger' AND name = 'host_list_rev_host_update'`).Scan(&trigger); err != nil {
		t.Fatalf("trigger: %v", err)
	}
	m := regexp.MustCompile(`(?s)UPDATE OF(.*?)ON hosts`).FindStringSubmatch(trigger)
	if m == nil {
		t.Fatalf("no UPDATE OF list in %s", trigger)
	}
	var listed []string
	for _, c := range strings.Split(m[1], ",") {
		listed = append(listed, strings.TrimSpace(c))
	}
	sort.Strings(listed)

	rows, err := db.Query(`SELECT name FROM pragma_table_info('hosts') WHERE name != 'last_seen_at' ORDER BY name`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var want []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		want = append(want, name)
	}
	if strings.Join(listed, ",") != strings.Join(want, ",") {
		t.Fatalf("trigger columns\n got  %v\n want %v (all hosts columns but last_seen_at)", listed, want)
	}
}

// The revision moves on every change the fleet cards show and stays put
// on a heartbeat.
func TestHostListRevs_BumpsOnChangesNotHeartbeats(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	ctx := context.Background()
	u := &user.User{ID: "u1", Username: "admin", PasswordHash: "x", Role: user.RoleAdmin, CreatedAt: time.Now().UTC()}
	if err := db.Users().Create(ctx, u); err != nil {
		t.Fatal(err)
	}
	for _, pid := range []string{"p1", "p2"} {
		if err := db.Projects().Create(ctx, &Project{ID: pid, Name: pid, Slug: pid, CreatedAt: time.Now().UTC(), CreatedBy: u.ID}); err != nil {
			t.Fatal(err)
		}
	}
	hosts := db.Hosts()
	rev := func(pid string) int64 {
		t.Helper()
		r, _, err := hosts.HostListRevision(ctx, pid)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	last := rev("p1")
	step := func(name string, wantBump bool, fn func() error) {
		t.Helper()
		if err := fn(); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		got := rev("p1")
		if bumped := got != last; bumped != wantBump {
			t.Fatalf("%s: rev %d -> %d; want bumped=%v", name, last, got, wantBump)
		}
		last = got
	}

	var hostID string
	ident := &HostIdentity{ProjectID: "p1", MachineID: "m1", Fingerprint: "fp1", Hostname: "alpha", OS: "linux", AgentID: "a1", SeenAt: time.Now().UTC()}
	step("enroll", true, func() error {
		h, err := hosts.Upsert(ctx, ident)
		if h != nil {
			hostID = h.ID
		}
		return err
	})
	step("heartbeat", false, func() error { return hosts.TouchLastSeen(ctx, "a1", time.Now().UTC()) })
	step("approve", true, func() error { return hosts.Approve(ctx, hostID, "u1", "", time.Now().UTC()) })
	step("reconnect with new version", true, func() error {
		ident.BuildVersion = "v2.0.1"
		ident.SeenAt = time.Now().UTC()
		_, err := hosts.Upsert(ctx, ident)
		return err
	})
	step("scan saved", true, func() error {
		return db.SecurityScans().Save(ctx, &SecurityScan{ID: "s1", ProjectID: "p1", HostID: hostID, StartedAtUnix: 1}, nil)
	})
	step("archive", true, func() error { return hosts.Archive(ctx, hostID, "u1", "", time.Now().UTC()) })
	step("restore", true, func() error { return hosts.Restore(ctx, hostID) })
	step("other project's host", false, func() error {
		_, err := hosts.Upsert(ctx, &HostIdentity{ProjectID: "p2", MachineID: "m2", Fingerprint: "fp2", SeenAt: time.Now().UTC()})
		return err
	})
	step("delete", true, func() error {
		_, err := db.Exec(`DELETE FROM hosts WHERE id = ?`, hostID)
		return err
	})

	revs, seen, err := hosts.AllHostListRevisions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if revs["p1"] != last || revs["p2"] == 0 || len(seen) != 1 || seen[0].ProjectID != "p2" {
		t.Fatalf("AllHostListRevisions = %v, %+v", revs, seen)
	}
}
