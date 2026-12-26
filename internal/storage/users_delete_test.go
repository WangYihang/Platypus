package storage_test

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

// userRef is a column that refers to a user.
type userRef struct {
	table, column string
	cascade       bool
}

func onPostgres(db *storage.DB) bool { return db.Dialect.Name() != "sqlite" }

// userRefs reads from the schema which columns refer to users.
func userRefs(t *testing.T, db *storage.DB) (refs []userRef) {
	t.Helper()
	q := `SELECT m.name, f."from", f.on_delete = 'CASCADE' FROM sqlite_master m, pragma_foreign_key_list(m.name) f
		 WHERE m.type = 'table' AND f."table" = 'users' ORDER BY 1, 2`
	if onPostgres(db) {
		q = `SELECT c.conrelid::regclass::text, a.attname, c.confdeltype = 'c' FROM pg_constraint c
			JOIN pg_attribute a ON a.attrelid = c.conrelid AND a.attnum = c.conkey[1]
			WHERE c.contype = 'f' AND c.confrelid = 'users'::regclass ORDER BY 1, 2`
	}
	rows, err := db.QueryContext(t.Context(), q)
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

// neededColumns are the columns of the table that a row cannot do without, and
// this one, each with its type.
func neededColumns(t *testing.T, conn *sql.Conn, pg bool, r userRef) (names, kinds []string) {
	t.Helper()
	q := `SELECT name, type FROM pragma_table_info(?) WHERE name = ? OR ("notnull" = 1 OR pk > 0) AND dflt_value IS NULL`
	if pg {
		q = `SELECT column_name, data_type FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = ?
			AND (column_name = ? OR is_nullable = 'NO' AND column_default IS NULL AND is_identity = 'NO')`
	}
	rows, err := conn.QueryContext(t.Context(), q, r.table, r.column)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var name, kind string
		if err := rows.Scan(&name, &kind); err != nil {
			t.Fatal(err)
		}
		names, kinds = append(names, name), append(kinds, strings.ToUpper(kind))
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return names, kinds
}

// refer writes a row to the table of r that refers to id in that column. Nothing
// else in it is good, so the checks are off meanwhile.
func refer(t *testing.T, db *storage.DB, r userRef, id string) {
	t.Helper()
	conn, err := db.Conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := conn.ExecContext(t.Context(), q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	pg := onPostgres(db)
	names, kinds := neededColumns(t, conn, pg, r)
	marks, values := make([]string, len(names)), make([]any, len(names))
	for i, name := range names {
		marks[i], values[i] = "?", "x"
		switch kind := kinds[i]; {
		case name == r.column:
			values[i] = id
		case strings.Contains(kind, "INT"):
			values[i] = 1
		case strings.Contains(kind, "TIMESTAMP"):
			values[i] = "2026-01-02 03:04:05Z"
		case kind == "BYTEA":
			values[i] = []byte("x")
		case kind == "BOOLEAN":
			values[i] = true
		}
		names[i] = `"` + name + `"`
	}
	insert := fmt.Sprintf(`INSERT INTO %s (%s) VALUES (%s)`, r.table, strings.Join(names, ", "), strings.Join(marks, ", "))
	if pg {
		exec(fmt.Sprintf(`DO $$ DECLARE c text; BEGIN
			FOR c IN SELECT conname FROM pg_constraint WHERE conrelid = '%[1]s'::regclass AND contype = 'c' LOOP
				EXECUTE format('ALTER TABLE %[1]s DROP CONSTRAINT %%I', c);
			END LOOP; END $$`, r.table))
		exec(`SET session_replication_role = replica`)
		exec(insert, values...)
		exec(`SET session_replication_role = DEFAULT`)
		return
	}
	exec(`PRAGMA foreign_keys = OFF`)
	exec(`PRAGMA ignore_check_constraints = ON`)
	exec(insert, values...)
	exec(`PRAGMA ignore_check_constraints = OFF`)
	exec(`PRAGMA foreign_keys = ON`)
}

// personScene is a server with an owner and somebody who leaves.
func personScene(t *testing.T) (db *storage.DB, owner, leaver *user.User) {
	t.Helper()
	db = newTestDB(t)
	if _, err := storage.EnsureSystemUser(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	return db, seedUser(t, db, "owner", user.RoleAdmin), seedUser(t, db, "leaver", user.RoleViewer)
}

func deletePerson(t *testing.T, db *storage.DB, id string) {
	t.Helper()
	if err := db.Users().DeleteKeepAdmins(t.Context(), id, adminPerm, nil); err != nil {
		t.Fatalf("not deleted: %v", err)
	}
}

// A person can be deleted whatever refers to them. What gives access goes, and
// the history stays.
func TestDeleteUserWithHistory(t *testing.T) {
	refs := append(userRefs(t, newTestDB(t)), userRef{"account_links", "made_by", true})
	for _, r := range refs {
		t.Run(r.table+"."+r.column, func(t *testing.T) {
			db, _, leaver := personScene(t)
			refer(t, db, r, leaver.ID)
			deletePerson(t, db, leaver.ID)
			var left int
			if err := db.QueryRowContext(t.Context(), fmt.Sprintf(`SELECT COUNT(*) FROM %s WHERE %s = ?`, r.table, r.column), leaver.ID).Scan(&left); err != nil {
				t.Fatal(err)
			}
			if gone := left == 0; gone != r.cascade {
				t.Errorf("%d rows are left, of what goes with a person: %v", left, r.cascade)
			}
		})
	}
}

// Only the history knows a deleted person, and nothing takes them for a user.
func TestDeletedPersonIsNoUser(t *testing.T) {
	db, owner, leaver := personScene(t)
	ctx, users := t.Context(), db.Users()
	p := seedProject(t, db, "p", "P", owner)
	deletePerson(t, db, leaver.ID)

	names, err := users.Names(ctx, []string{leaver.ID})
	name := names[leaver.ID]
	if err != nil || !strings.HasPrefix(name, "leaver (deleted ") || !storage.IsDeletedName(name) {
		t.Fatalf("the history says %q, %v", name, err)
	}
	if id, err := users.FindByName(ctx, name); id != leaver.ID || err != nil {
		t.Errorf("found by the name: %q, %v", id, err)
	}
	if all, err := users.List(ctx); err != nil || len(all) != 1 || all[0].ID != owner.ID {
		t.Errorf("the users: %+v, %v", all, err)
	}
	if n, err := users.Count(ctx); n != 1 || err != nil {
		t.Errorf("%d users, %v", n, err)
	}
	read := func(_ *user.User, err error) error { return err }
	for what, err := range map[string]error{
		"by id":           read(users.GetByID(ctx, leaver.ID)),
		"by the old name": read(users.GetByUsername(ctx, "leaver")),
		"by the name":     read(users.GetByUsername(ctx, name)),
		"a role":          users.UpdateRole(ctx, leaver.ID, user.RoleAdmin, nil),
		"a password":      users.UpdatePasswordHash(ctx, leaver.ID, "hash"),
		"a sign-in":       users.TouchLastLogin(ctx, leaver.ID, time.Now()),
		"a member":        db.Projects().InsertMember(ctx, leaver.ID, storage.Membership{ProjectID: p.ID, Role: user.RoleViewer}),
		"a member's role": db.Projects().SetMemberKeepAdmin(ctx, leaver.ID, storage.Membership{ProjectID: p.ID, Role: user.RoleViewer}, adminPerm),
		"once more":       users.DeleteKeepAdmins(ctx, leaver.ID, adminPerm, nil),
		"the server":      users.DeleteKeepAdmins(ctx, storage.SystemUserID, adminPerm, nil),
	} {
		if !errors.Is(err, storage.ErrNotFound) {
			t.Errorf("%s: %v", what, err)
		}
	}
}

// The name is free at once, also in other letters, for somebody who can be
// deleted too.
func TestNameOfDeletedPersonIsFree(t *testing.T) {
	db, _, first := personScene(t)
	deletePerson(t, db, first.ID)
	second := &user.User{ID: "second", Username: "Leaver", PasswordHash: "x", Role: user.RoleViewer, CreatedAt: first.CreatedAt}
	third := *second
	third.ID = "third"
	for _, u := range []*user.User{second, &third} {
		if err := db.Users().Create(t.Context(), u); err != nil {
			t.Fatal(err)
		}
		deletePerson(t, db, u.ID)
	}
	names, err := db.Users().Names(t.Context(), []string{first.ID, "second", "third"})
	if err != nil || len(names) != 3 || names["second"] == names["third"] {
		t.Errorf("the history says %v, %v", names, err)
	}
}

// Nobody has the role of a deleted person any more.
func TestRoleOfDeletedPersonCanGo(t *testing.T) {
	db, _, leaver := personScene(t)
	if err := db.Roles().Create(t.Context(), &storage.Role{Slug: "desk", Name: "Desk", IsGlobal: true}, []string{"projects:read"}); err != nil {
		t.Fatal(err)
	}
	if err := db.Users().UpdateRole(t.Context(), leaver.ID, "desk", nil); err != nil {
		t.Fatal(err)
	}
	deletePerson(t, db, leaver.ID)
	if err := db.Roles().Delete(t.Context(), "desk"); err != nil {
		t.Error(err)
	}
}
