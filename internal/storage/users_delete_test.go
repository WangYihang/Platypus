package storage_test

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

// userRef is a column that refers to a user.
type userRef struct {
	table, column string
	cascade       bool
}

// userRefs reads from the schema which columns refer to users.
func userRefs(t *testing.T, db *storage.DB) (refs []userRef) {
	t.Helper()
	rows, err := db.QueryContext(t.Context(), `
		SELECT m.name, f."from", f.on_delete = 'CASCADE' FROM sqlite_master m, pragma_foreign_key_list(m.name) f
		 WHERE m.type = 'table' AND f."table" = 'users' ORDER BY 1, 2`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var r userRef
		if err := rows.Scan(&r.table, &r.column, &r.cascade); err != nil {
			t.Fatal(err)
		}
		refs = append(refs, r)
	}
	if err := rows.Err(); err != nil || len(refs) < 20 {
		t.Fatalf("only %d columns refer to users: %v", len(refs), err)
	}
	return refs
}

// refer writes a row to the table of r that refers to id in that column. Nothing
// else in it is good, so the checks are off meanwhile.
func refer(t *testing.T, conn *sql.Conn, r userRef, id string) {
	t.Helper()
	ctx := t.Context()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := conn.ExecContext(ctx, q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	rows, err := conn.QueryContext(ctx, `SELECT name, type FROM pragma_table_info(?) WHERE name = ? OR ("notnull" = 1 OR pk > 0) AND dflt_value IS NULL`, r.table, r.column)
	if err != nil {
		t.Fatal(err)
	}
	var names, marks []string
	var values []any
	for rows.Next() {
		var name, kind string
		if err := rows.Scan(&name, &kind); err != nil {
			t.Fatal(err)
		}
		var v any = "x"
		switch {
		case name == r.column:
			v = id
		case strings.Contains(kind, "INT"):
			v = 1
		}
		names, marks, values = append(names, `"`+name+`"`), append(marks, "?"), append(values, v)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	_ = rows.Close()
	exec(`PRAGMA foreign_keys = OFF`)
	exec(`PRAGMA ignore_check_constraints = ON`)
	exec(fmt.Sprintf(`INSERT INTO %s (%s) VALUES (%s)`, r.table, strings.Join(names, ", "), strings.Join(marks, ", ")), values...)
	exec(`PRAGMA ignore_check_constraints = OFF`)
	exec(`PRAGMA foreign_keys = ON`)
}

// A person can be deleted whatever refers to them.
func TestDeleteUserWithHistory(t *testing.T) {
	first := newTestDB(t)
	if first.Dialect.Name() != "sqlite" {
		t.Skip("reads the schema of SQLite; that of PostgreSQL has the same references")
	}
	for _, r := range userRefs(t, first) {
		t.Run(r.table+"."+r.column, func(t *testing.T) {
			db := newTestDB(t)
			if _, err := storage.EnsureSystemUser(t.Context(), db); err != nil {
				t.Fatal(err)
			}
			seedUser(t, db, "owner", user.RoleAdmin)
			leaver := seedUser(t, db, "leaver", user.RoleViewer)
			conn, err := db.Conn(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			refer(t, conn, r, leaver.ID)
			_ = conn.Close()
			if err := db.Users().DeleteKeepAdmins(t.Context(), leaver.ID, adminPerm, nil); err != nil {
				t.Errorf("not deleted (cascade %v): %v", r.cascade, err)
			}
		})
	}
}
