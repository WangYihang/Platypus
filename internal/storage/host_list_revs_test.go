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

// Every hosts column but the heartbeat's (last_seen_at, latency_ms) must be in the UPDATE OF list of
// host_list_rev_host_update, or a change to it would not move the
// revision and the fleet would keep answering 304.
func TestHostListRevs_UpdateTriggerCoversEveryColumn(t *testing.T) {
	db := openTestDB(t, ":memory:")

	listed := triggerUpdateColumns(t, db, "host_list_rev_host_update")
	var want []string
	if !onPostgres() {
		want = queryStrings(t, db, `SELECT name FROM pragma_table_info('hosts') WHERE name NOT IN ('last_seen_at', 'latency_ms') ORDER BY name`)
	} else {
		want = queryStrings(t, db, `SELECT column_name FROM information_schema.columns
			WHERE table_schema = current_schema() AND table_name = 'hosts' AND column_name NOT IN ('last_seen_at', 'latency_ms')
			ORDER BY column_name`)
	}
	if strings.Join(listed, ",") != strings.Join(want, ",") {
		t.Fatalf("trigger columns\n got  %v\n want %v (all hosts columns but the heartbeat's)", listed, want)
	}
}

// triggerUpdateColumns returns the sorted UPDATE OF column list of a
// trigger: parsed from its SQL on SQLite, from the catalog on PostgreSQL.
func triggerUpdateColumns(t *testing.T, db *DB, name string) []string {
	t.Helper()
	if onPostgres() {
		return queryStrings(t, db, `SELECT event_object_column FROM information_schema.triggered_update_columns
			WHERE trigger_name = ? ORDER BY event_object_column`, name)
	}
	var trigger string
	if err := db.QueryRow(`SELECT sql FROM sqlite_master WHERE type = 'trigger' AND name = ?`, name).Scan(&trigger); err != nil {
		t.Fatalf("trigger: %v", err)
	}
	m := regexp.MustCompile(`(?s)UPDATE OF(.*?)ON hosts`).FindStringSubmatch(trigger)
	if m == nil {
		t.Fatalf("no UPDATE OF list in %s", trigger)
	}
	var listed []string
	for c := range strings.SplitSeq(m[1], ",") {
		listed = append(listed, strings.TrimSpace(c))
	}
	sort.Strings(listed)
	return listed
}

// queryStrings returns the single string column of a query's rows.
func queryStrings(t *testing.T, db *DB, query string, args ...any) []string {
	t.Helper()
	rows, err := db.Query(query, args...)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// The revision moves on every change the fleet cards show and stays put
// on a heartbeat.
func TestHostListRevs_BumpsOnChangesNotHeartbeats(t *testing.T) {
	db := openTestDB(t, ":memory:")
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
		r, _, err := hosts.HostListRevision(ctx, AllHosts(), pid)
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
	step("heartbeat", false, func() error { return hosts.TouchLastSeen(ctx, "a1", time.Now().UTC(), nil) })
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
	// Tags show in the list, so tag edits move it too.
	tags := db.HostAnnotations()
	step("tag set", true, func() error { return tags.SetTag(ctx, hostID, "p1", "env", "prod", "u1", 1) })
	step("tag value", true, func() error { return tags.SetTag(ctx, hostID, "p1", "env", "dev", "u1", 2) })
	step("tag delete", true, func() error { _, err := tags.DeleteTag(ctx, hostID, "env"); return err })
	step("note", false, func() error { return tags.SetNote(ctx, hostID, "p1", "hi", "u1", 3) })
	step("archive", true, func() error { return hosts.Archive(ctx, hostID, "u1", "", time.Now().UTC()) })
	step("restore", true, func() error { return hosts.Restore(ctx, hostID) })
	step("other project's host", false, func() error {
		_, err := hosts.Upsert(ctx, &HostIdentity{ProjectID: "p2", MachineID: "m2", Fingerprint: "fp2", SeenAt: time.Now().UTC(),
			InitialApproval: HostApprovalApproved})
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
