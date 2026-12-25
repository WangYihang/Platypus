package storage_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

// A SQLite database copied into PostgreSQL is complete: counts, rows, search,
// the revision of the host list, and new ids after the copied ones. A second
// copy is refused and changes nothing, unless with overwrite.
func TestCopySQLiteToPostgres(t *testing.T) {
	if !storage.OnPostgres() {
		t.Skip("PostgreSQL run only (PLATYPUS_TEST_DB=postgres)")
	}
	ctx := context.Background()
	src, err := storage.Open(t.TempDir() + "/source.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = src.Close() })
	hostID, lastActivity := seedCopySource(t, src)
	dst := storage.OpenTestDB(t, "")

	report, err := storage.CopySQLiteToPostgres(ctx, src, dst, storage.CopyOptions{})
	if err != nil {
		t.Fatalf("copy: %v", err)
	}
	counts := map[string]int64{}
	for _, tc := range report.Tables {
		counts[tc.Table] = tc.Rows
	}
	for table, min := range map[string]int64{
		"users": 2, "projects": 1, "hosts": 1, "sessions": 1, "activities": 3, "roles": 4,
		"role_permissions": 32, "role_host_user_permissions": 1, "enrollment_tokens": 1, "host_list_revs": 1,
		"host_security_scans": 1, "host_security_latest_scans": 1,
	} {
		if counts[table] < min {
			t.Errorf("%s: copied %d rows; want at least %d", table, counts[table], min)
		}
	}
	assertCopiedRows(t, src, dst, hostID, lastActivity)

	// Re-run: refused without overwrite, target unchanged.
	_, err = storage.CopySQLiteToPostgres(ctx, src, dst, storage.CopyOptions{})
	if !errors.Is(err, storage.ErrTargetNotEmpty) {
		t.Fatalf("second copy = %v; want ErrTargetNotEmpty", err)
	}
	again, err := storage.CopySQLiteToPostgres(ctx, src, dst, storage.CopyOptions{Overwrite: true})
	if err != nil {
		t.Fatalf("overwrite copy: %v", err)
	}
	// The activity recorded after the first copy is gone again.
	if !reflect.DeepEqual(again.Tables, report.Tables) {
		t.Fatalf("overwrite copied %v; first copy %v", again.Tables, report.Tables)
	}
}

func seedCopySource(t *testing.T, db *storage.DB) (hostID string, lastActivity int64) {
	t.Helper()
	ctx := context.Background()
	admin := seedUser(t, db, "admin", user.RoleAdmin)
	seedUser(t, db, "bob", user.RoleViewer)
	proj := seedProject(t, db, "prod", "Prod", admin)
	if err := db.Roles().Create(ctx, &storage.Role{Slug: "auditor", Name: "Auditor", IsGlobal: true, IsProject: true},
		[]string{"activity:read"}); err != nil {
		t.Fatalf("role: %v", err)
	}
	if err := db.Roles().Create(ctx, &storage.Role{Slug: "deployer", Name: "Deployer", IsProject: true, HostUser: "deploy"},
		[]string{"hosts:exec"}); err != nil {
		t.Fatalf("role: %v", err)
	}
	host, err := db.Hosts().Upsert(ctx, &storage.HostIdentity{
		ProjectID: proj.ID, MachineID: "m-1", Fingerprint: "fp-1", Hostname: "alpha", OS: "linux",
		CurrentUser: "root", SeenAt: time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("host: %v", err)
	}
	if err := db.Sessions().Insert(ctx, &storage.Session{ID: "s-1", ProjectID: proj.ID, HostID: host.ID,
		User: "root", ConnectedAt: time.Now().UTC()}); err != nil {
		t.Fatalf("session: %v", err)
	}
	seedEnrollmentToken(t, db, "plt_copy", proj.ID, admin.ID, []byte("secret"), time.Hour, 3)
	if err := db.SecurityScans().Save(ctx, &storage.SecurityScan{ID: "scan-1", ProjectID: proj.ID,
		HostID: host.ID, StartedAtUnix: 100}, nil); err != nil {
		t.Fatalf("scan: %v", err)
	}
	for _, label := range []string{"/etc/passwd", "carol", "Café menu"} {
		e := &storage.Activity{Category: storage.CategoryFile, Action: "download.file", TargetLabel: label, FullCommand: "cat " + label}
		record(t, db, e)
		lastActivity = e.ID
	}
	return host.ID, lastActivity
}

func assertCopiedRows(t *testing.T, src, dst *storage.DB, hostID string, lastActivity int64) {
	t.Helper()
	ctx := context.Background()
	want, err := src.Hosts().GetByID(ctx, hostID)
	if err != nil {
		t.Fatal(err)
	}
	got, err := dst.Hosts().GetByID(ctx, hostID)
	if err != nil {
		t.Fatalf("copied host: %v", err)
	}
	if got.CurrentUser != "root" || got.Hostname != want.Hostname || !sameTime(got.FirstSeenAt, want.FirstSeenAt) {
		t.Fatalf("copied host = %+v; want %+v", got, want)
	}
	tok, err := dst.EnrollmentTokens().Get(ctx, "plt_copy")
	if err != nil || len(tok.SecretHash) != 32 || tok.MaxUses == nil || *tok.MaxUses != 3 {
		t.Fatalf("copied token = %+v, %v", tok, err)
	}
	rows, _, err := dst.Activities().List(ctx, storage.AllHosts(), storage.ActivityFilter{Search: "cafe"})
	if err != nil || len(rows) != 1 || rows[0].TargetLabel != "Café menu" {
		t.Fatalf("search on copy = %v, %v", rows, err)
	}
	rows, _, err = dst.Activities().List(ctx, storage.AllHosts(), storage.ActivityFilter{Search: "cat cafe", FullCommands: true})
	if err != nil || len(rows) != 1 || rows[0].FullCommand != "cat Café menu" {
		t.Fatalf("search of commands on copy = %v, %v", rows, err)
	}
	var srcRev, dstRev int64
	_ = src.QueryRow(`SELECT rev FROM host_list_revs`).Scan(&srcRev)
	if err := dst.QueryRow(`SELECT rev FROM host_list_revs`).Scan(&dstRev); err != nil || dstRev != srcRev {
		t.Fatalf("host_list_revs rev = %d (%v); want %d", dstRev, err, srcRev)
	}
	// Triggers are back on: a host change moves the revision.
	if _, err := dst.Exec(`UPDATE hosts SET hostname = 'beta' WHERE id = ?`, hostID); err != nil {
		t.Fatal(err)
	}
	if err := dst.QueryRow(`SELECT rev FROM host_list_revs`).Scan(&dstRev); err != nil || dstRev != srcRev+1 {
		t.Fatalf("rev after update = %d (%v); want %d", dstRev, err, srcRev+1)
	}
	// Ids continue past the copied ones.
	e := &storage.Activity{Category: storage.CategoryAdmin, Action: "user.create", TargetLabel: "dave"}
	record(t, dst, e)
	if e.ID <= lastActivity {
		t.Fatalf("new activity id %d; want > %d", e.ID, lastActivity)
	}
}
