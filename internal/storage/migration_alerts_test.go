package storage

import (
	"context"
	"database/sql"
	"slices"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/user"
)

// The migrations alerts and alert_finding_kinds (#467) make what is stored at the upgrade due for its
// first evaluation, the baseline, and the first gives the alert permissions to the
// roles that hold all of the operator's or the admin's.
func TestMigrationAlerts(t *testing.T) {
	raw, err := sql.Open("sqlite", buildDSN(t.TempDir()+"/upgrade.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = raw.Close() })
	migrateTo(t, raw, 72)
	db, ctx := &DB{DB: raw}, context.Background()
	admin := &user.User{ID: "u1", Username: "a", PasswordHash: "h", Role: user.RoleAdmin}
	if err := db.Users().Create(ctx, admin); err != nil {
		t.Fatal(err)
	}
	if err := db.Projects().Create(ctx, &Project{ID: "p1", Name: "P", Slug: "p", CreatedBy: admin.ID}); err != nil {
		t.Fatal(err)
	}
	h, err := db.Hosts().Upsert(ctx, &HostIdentity{ProjectID: "p1", MachineID: "m", Fingerprint: "f", Hostname: "web", OS: "linux", SeenAt: time.Now().UTC(), AgentID: "a1"})
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO host_inventory_status (host_id, kind, project_id, last_attempt_unix, last_success_unix) VALUES
			('` + h.ID + `', 'ssh_audit', 'p1', 5, 5), ('` + h.ID + `', 'auth_events', 'p1', 5, 0), ('` + h.ID + `', 'env', 'p1', 5, 5),
			('` + h.ID + `', 'autostart', 'p1', 5, 5), ('` + h.ID + `', 'containers', 'p1', 5, 0)`,
		`INSERT INTO roles (slug, name, is_builtin, is_global, is_project, created_at, updated_at) VALUES
			('ops', 'Ops', 0, 0, 1, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP), ('fewer', 'Fewer', 0, 0, 1, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`,
		`INSERT INTO role_permissions (role_slug, perm_slug) SELECT 'ops', perm_slug FROM role_permissions WHERE role_slug = 'operator'`,
		`INSERT INTO role_permissions (role_slug, perm_slug) SELECT 'fewer', perm_slug FROM role_permissions WHERE role_slug = 'operator' AND perm_slug <> 'hosts:exec'`,
	} {
		if _, err := raw.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	if err := runMigrations(raw, sqliteDialect{}); err != nil {
		t.Fatal(err)
	}

	due, err := db.Alerts().PendingSources(ctx, nil, 10)
	if err != nil || len(due) != 2 || due[0].Source != InventoryKindAutostart || due[1].Source != AlertSourceSSHAudit || due[0].HostID != h.ID {
		t.Fatalf("due after the upgrade: %+v, %v; want autostart and the SSH audit", due, err)
	}
	for kind := range findingTables {
		if err := db.InventoryStatuses().Record(ctx, h.ID, "p1", kind, InventoryTriggerManual, 9, "", nil); err != nil {
			t.Fatal(err)
		}
	}
	due, err = db.Alerts().PendingSources(ctx, nil, 10)
	if want := len(findingTables) + 1; err != nil || len(due) != want {
		t.Fatalf("due after a collection of every kind with findings: %+v, %v; want %d", due, err, want)
	}
	rows, err := raw.Query(`SELECT role_slug || ' ' || perm_slug FROM role_permissions WHERE perm_slug LIKE 'alerts:%' ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var got []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		got = append(got, s)
	}
	if want := []string{"admin alerts:ack", "admin alerts:manage", "operator alerts:ack", "ops alerts:ack"}; !slices.Equal(got, want) || rows.Err() != nil {
		t.Fatalf("grants = %v, %v; want %v", got, rows.Err(), want)
	}
}
