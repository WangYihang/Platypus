package storage_test

import (
	"slices"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
)

// notOnHost are the permissions that do not work with the rights of the agent
// on a host. A new permission has to go here or into HostUserPermissions: if it
// lets people name a program or a file there, into the latter.
var notOnHost = []string{
	"activity:export", "activity:read", "admin:roles", "admin:settings", "admin:users", "alerts:ack", "alerts:manage", "desktops:open",
	"enrollment:issue", "enrollment:revoke", "hosts:annotate", "hosts:enroll", "hosts:logs", "hosts:manage", "hosts:read", "hosts:scan", "hosts:upgrade",
	"inventory:accept", "inventory:history", "inventory:policy", "inventory:read", "inventory:refresh", "inventory:secrets", "plugins:read", "projects:create", "projects:delete",
	"projects:pki", "projects:read", "projects:secrets", "projects:settings", "recordings:read", "recordings:read-input", "recordings:manage", "tunnels:open",
}

func TestEveryPermissionIsOnAHostOrNot(t *testing.T) {
	t.Parallel()
	perms, err := newAuthDB(t).Permissions().List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	known := map[string]bool{}
	for _, p := range perms {
		known[p.Slug] = true
		if slices.Contains(notOnHost, p.Slug) == slices.Contains(storage.HostUserPermissions, p.Slug) {
			t.Errorf("%s: put it into HostUserPermissions or into notOnHost", p.Slug)
		}
	}
	for _, p := range slices.Concat(notOnHost, storage.HostUserPermissions) {
		if !known[p] {
			t.Errorf("there is no permission %s", p)
		}
	}
}

// inOldTable is what a server before the migration sees.
func inOldTable(t *testing.T, db *storage.DB, role string) []string {
	t.Helper()
	rows, err := db.QueryContext(t.Context(), `SELECT perm_slug FROM role_permissions WHERE role_slug = ? ORDER BY perm_slug`, role)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			t.Fatal(err)
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// With a user of the hosts, an older server finds none of the permissions that
// it would use as root. They come back when the name goes.
func TestRoleHostUserHidesPermissionsFromOlderServers(t *testing.T) {
	t.Parallel()
	db, ctx, now := newAuthDB(t), t.Context(), time.Now().UTC()
	all := []string{"files:read", "hosts:exec", "hosts:read"}
	if err := db.Roles().Create(ctx, &storage.Role{Slug: "deployer", Name: "D", IsProject: true, HostUser: "deploy", CreatedAt: now, UpdatedAt: now}, all); err != nil {
		t.Fatal(err)
	}
	check := func(when, user string, held, old []string) {
		t.Helper()
		r, err := db.Roles().Get(ctx, "deployer")
		if err != nil {
			t.Fatal(err)
		}
		if r.HostUser != user || !slices.Equal(r.Permissions, held) {
			t.Errorf("%s: %q with %v, want %q with %v", when, r.HostUser, r.Permissions, user, held)
		}
		if got := inOldTable(t, db, "deployer"); !slices.Equal(got, old) {
			t.Errorf("%s: an older server sees %v, want %v", when, got, old)
		}
		for _, p := range all {
			ok, as, err := db.Roles().PermissionAs(ctx, "deployer", p)
			if want := slices.Contains(held, p); err != nil || ok != want || (ok && as != user) {
				t.Errorf("%s: %s: %v as %q, %v", when, p, ok, as, err)
			}
		}
	}
	edit := func(change func(*storage.Role)) {
		t.Helper()
		err := db.Roles().Edit(ctx, storage.RoleEdit{Slug: "deployer", AdminPerm: "projects:settings",
			Held: func(_, _ *storage.Role) error { return nil }, Change: func(r *storage.Role) error { change(r); return nil }})
		if err != nil {
			t.Fatal(err)
		}
	}
	check("new", "deploy", all, []string{"hosts:read"})
	edit(func(r *storage.Role) { r.Permissions = []string{"hosts:exec", "hosts:read"} })
	check("less", "deploy", []string{"hosts:exec", "hosts:read"}, []string{"hosts:read"})
	edit(func(r *storage.Role) { r.HostUser = "" })
	check("no name", "", []string{"hosts:exec", "hosts:read"}, []string{"hosts:exec", "hosts:read"})
	edit(func(r *storage.Role) { r.HostUser, r.Permissions = "www", all })
	check("another name", "www", all, []string{"hosts:read"})
	if err := db.Roles().Delete(ctx, "deployer"); err != nil {
		t.Fatal(err)
	}
	var left int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM role_host_user_permissions`).Scan(&left); err != nil || left != 0 {
		t.Errorf("%d permissions left after the role: %v", left, err)
	}
}
