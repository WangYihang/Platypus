package storage

import (
	"path"
	"testing"
	"testing/fstest"
)

// upgradedFrom is a database whose migrations before the one named first ran
// alone, then sql, then the others.
func upgradedFrom(t *testing.T, first string, sql ...string) *DB {
	t.Helper()
	older := release(t, nil).(fstest.MapFS)
	for p := range older {
		if path.Base(p) >= first {
			delete(older, p)
		}
	}
	url := rollingURL(t)
	old, err := openURLWith(url, older)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range sql {
		if _, err := old.ExecContext(t.Context(), q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	db, err := openURLWith(url, migrationsFS)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// roleLike is SQL that adds a role with the permissions that another one has
// without those named.
func roleLike(slug, like string, without ...string) []string {
	q := `INSERT INTO role_permissions (role_slug, perm_slug) SELECT '` + slug + `', perm_slug FROM role_permissions WHERE role_slug = '` + like + `'`
	for _, p := range without {
		q += ` AND perm_slug <> '` + p + `'`
	}
	return []string{
		`INSERT INTO roles (slug, name, is_builtin, is_global, is_project, created_at, updated_at) VALUES
			('` + slug + `', '` + slug + `', 0, 1, 1, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`, q,
	}
}

func wantRolesWith(t *testing.T, db *DB, perm string, roles map[string]bool) {
	t.Helper()
	for role, want := range roles {
		if got, err := db.Roles().HasPermission(t.Context(), role, perm); err != nil || got != want {
			t.Errorf("%s has %s: %v, %v; want %v", role, perm, got, err, want)
		}
	}
}
