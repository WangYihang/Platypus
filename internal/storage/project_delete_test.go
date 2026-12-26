package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/user"
)

// Every table that leads to a project gets a row for each of two projects.
// Deleting one takes all of its rows, but the activity log, and none of the
// other's. The tables come from the schema, so a new one is covered.
func TestDeleteProjectTakesEveryTable(t *testing.T) {
	db, ctx := openTestDB(t, ":memory:"), t.Context()
	if err := db.Users().Create(ctx, &user.User{ID: "u", Username: "u", Role: user.RoleAdmin, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	// What hosts of all projects share, like the user, has to be there first.
	if _, err := db.ExecContext(ctx, `INSERT INTO vulnerable_packages (id, package, installed) VALUES ('shared', 'bash', '5.2')`); err != nil {
		t.Fatal(err)
	}
	s := readLinks(t, db)
	s.fill(t, db)

	gone, err := db.Projects().Delete(ctx, "projects.id-1")
	if err != nil {
		t.Fatal(err)
	}
	if gone.Slug != "projects.slug-1" || !slices.Equal(gone.AgentIDs, []string{"hosts.agent_id-1"}) ||
		len(gone.Recordings) != 1 || gone.Recordings[0].FilePath != "terminal_recordings.file_path-1" {
		t.Errorf("deleted: %+v", gone)
	}
	kept := []string{
		"activities",
		"agent_link_presence",   // goes with the link, which the caller closes
		"agent_upgrade_batches", // empty since 000156
	}
	for _, table := range s.tables {
		for _, c := range s.columns[table] {
			if !s.isLink(table, c.name) {
				continue
			}
			left := func(n int) (rows int) {
				q := fmt.Sprintf(`SELECT count(*) FROM %s WHERE %q = ?`, table, c.name)
				if err := db.QueryRowContext(ctx, q, s.value(table, c, n)).Scan(&rows); err != nil {
					t.Fatal(err)
				}
				return rows
			}
			if n := left(1); (n > 0) != slices.Contains(kept, table) {
				t.Errorf("%s.%s: %d rows of the deleted project", table, c.name, n)
			}
			if left(2) == 0 {
				t.Errorf("%s.%s: no row of the other project", table, c.name)
			}
		}
	}
	if _, err := db.Projects().Delete(ctx, "projects.id-1"); !errors.Is(err, ErrNotFound) {
		t.Errorf("deleted again: %v", err)
	}
}

type schemaColumn struct{ name, class string }

// projectLinks are the tables that lead to a project, by a foreign key or by a
// column that names a project, a host or an agent.
type projectLinks struct {
	tables  []string // a table comes after those it refers to
	columns map[string][]schemaColumn
	refs    map[string][2]string // "table.column" to the table and column it refers to
	other   map[string]string    // a value of the "table.column" that leads to no project
}

var linkColumns = map[string][2]string{
	"project_id": {"projects", "id"}, "host_id": {"hosts", "id"}, "agent_id": {"hosts", "agent_id"},
}

func readLinks(t *testing.T, db *DB) *projectLinks {
	t.Helper()
	columns, refs := sqliteColumnsSQL, `SELECT m.name || ' ' || f."from" || ' ' || f."table" || ' ' || f."to"
		FROM sqlite_master m, pragma_foreign_key_list(m.name) f WHERE m.type = 'table'`
	if onPostgres() {
		columns, refs = postgresColumnsSQL, `SELECT c.conrelid::regclass || ' ' || a.attname || ' ' || c.confrelid::regclass || ' ' || b.attname
			FROM pg_constraint c, unnest(c.conkey, c.confkey) k(a, b), pg_attribute a, pg_attribute b
			WHERE c.contype = 'f' AND a.attrelid = c.conrelid AND a.attnum = k.a AND b.attrelid = c.confrelid AND b.attnum = k.b`
	}
	s := &projectLinks{columns: map[string][]schemaColumn{}, refs: map[string][2]string{}, other: map[string]string{}}
	linked := map[string]bool{"projects": true}
	for _, line := range queryStrings(t, db, columns) {
		f := strings.Fields(line)
		table, name, _ := strings.Cut(f[0], ".")
		s.columns[table] = append(s.columns[table], schemaColumn{name, f[1]})
		if ref, ok := linkColumns[name]; ok && table != "hosts" {
			s.refs[f[0]] = ref
			linked[table] = true
		}
	}
	for _, line := range queryStrings(t, db, refs) {
		f := strings.Fields(line)
		s.refs[f[0]+"."+f[1]] = [2]string{f[2], f[3]}
	}
	parents := func(table string) (out []string) {
		for _, c := range s.columns[table] {
			if ref, ok := s.refs[table+"."+c.name]; ok {
				out = append(out, ref[0])
			}
		}
		return out
	}
	for grown := 0; grown != len(linked); {
		grown = len(linked)
		for table := range s.columns {
			if slices.ContainsFunc(parents(table), func(p string) bool { return linked[p] }) {
				linked[table] = true
			}
		}
	}
	for len(s.tables) < len(linked) {
		before := len(s.tables)
		for table := range linked {
			if !slices.Contains(s.tables, table) && !slices.ContainsFunc(parents(table), func(p string) bool {
				return linked[p] && !slices.Contains(s.tables, p)
			}) {
				s.tables = append(s.tables, table)
			}
		}
		if len(s.tables) == before {
			t.Fatalf("tables that refer to each other: of %d only %v can be filled", len(linked), s.tables)
		}
	}
	for _, ref := range s.refs {
		if !linked[ref[0]] {
			s.other[ref[0]+"."+ref[1]] = queryStrings(t, db, fmt.Sprintf(`SELECT min(%s) FROM %s`, ref[1], ref[0]))[0]
		}
	}
	return s
}

func (s *projectLinks) isLink(table, column string) bool {
	ref, ok := s.refs[table+"."+column]
	return ok && s.other[ref[0]+"."+ref[1]] == "" || table == "projects" && column == "id"
}

// value is what the row of project n has in a column.
func (s *projectLinks) value(table string, c schemaColumn, n int) any {
	if ref, ok := s.refs[table+"."+c.name]; ok {
		if v := s.other[ref[0]+"."+ref[1]]; v != "" {
			return v
		}
		return s.value(ref[0], schemaColumn{ref[1], c.class}, n)
	}
	switch c.class {
	case "int", "smallint", "float":
		return n
	case "time":
		return time.Unix(int64(n), 0).UTC()
	case "bytes":
		return []byte{byte(n)}
	}
	return fmt.Sprintf("%s.%s-%d", table, c.name, n)
}

func (s *projectLinks) fill(t *testing.T, db *DB) {
	t.Helper()
	ctx := t.Context()
	conn, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	// The values are made up, so no CHECK may look at them.
	noChecks := `PRAGMA ignore_check_constraints = ON`
	if onPostgres() {
		noChecks = `DO $$ DECLARE c record; BEGIN
			FOR c IN SELECT conrelid::regclass AS t, conname FROM pg_constraint WHERE contype = 'c' AND conrelid <> 0 LOOP
				EXECUTE format('ALTER TABLE %s DROP CONSTRAINT %I', c.t, c.conname);
			END LOOP; END $$`
	}
	if _, err := conn.ExecContext(ctx, noChecks); err != nil {
		t.Fatal(err)
	}
	for _, table := range s.tables {
		for n := 1; n <= 2; n++ {
			s.insert(ctx, t, conn, table, n)
		}
	}
}

func (s *projectLinks) insert(ctx context.Context, t *testing.T, conn *sql.Conn, table string, n int) {
	t.Helper()
	var names []string
	var values []any
	for _, c := range s.columns[table] {
		names = append(names, `"`+c.name+`"`)
		values = append(values, s.value(table, c, n))
	}
	// A trigger may have written the row already.
	q := fmt.Sprintf(`INSERT INTO %s (%s) VALUES (?%s) ON CONFLICT DO NOTHING`,
		table, strings.Join(names, ", "), strings.Repeat(", ?", len(names)-1))
	if _, err := conn.ExecContext(ctx, q, values...); err != nil {
		t.Fatalf("fill %s: %v", table, err)
	}
}
