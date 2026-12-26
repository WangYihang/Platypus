package storage

import (
	"fmt"
	"sort"
	"strings"
	"testing"
)

// The PostgreSQL baseline (migrations/postgres/000044_baseline.sql) must
// produce the schema the SQLite chain produces: the same tables, columns
// (name, type class, nullability), named indexes (with uniqueness and
// partial predicate present or not), triggers and seed rows. Runs in a
// PostgreSQL test run, comparing against a fresh SQLite database.
func TestPostgresSchemaMatchesSQLite(t *testing.T) {
	if !onPostgres() {
		t.Skip("PostgreSQL run only (PLATYPUS_TEST_DB=postgres)")
	}
	lite, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = lite.Close() })
	pg := openTestDB(t, ":memory:")

	for _, part := range []struct {
		name     string
		lite, pg string
	}{
		{"columns", sqliteColumnsSQL, postgresColumnsSQL},
		{"indexes", sqliteIndexesSQL, postgresIndexesSQL},
		{"triggers", sqliteTriggersSQL, postgresTriggersSQL},
		{"permissions", `SELECT slug || ' ' || resource || ' ' || description FROM permissions ORDER BY slug`, ""},
		{"roles", `SELECT slug || ' ' || name || ' ' || is_builtin || is_global || is_project FROM roles ORDER BY slug`, ""},
		{"role_permissions", `SELECT role_slug || ' ' || perm_slug FROM role_permissions ORDER BY 1`, ""},
	} {
		pgSQL := part.pg
		if pgSQL == "" {
			pgSQL = part.lite
		}
		want := queryStrings(t, lite, part.lite)
		got := queryStrings(t, pg, pgSQL)
		sort.Strings(want)
		sort.Strings(got)
		if len(want) == 0 {
			t.Errorf("%s: nothing to compare", part.name)
		}
		t.Logf("%s: %d sqlite, %d postgres", part.name, len(want), len(got))
		if diff := diffLines(want, got); diff != "" {
			t.Errorf("%s differ (- sqlite, + postgres):\n%s", part.name, diff)
		}
	}
}

// Tables the comparison leaves out: the runner's own bookkeeping and the
// SQLite FTS5 indexes with their shadow tables (the tsvector columns of activities are
// the Postgres counterpart, also left out below, as is the index for the search in
// commands, which only PostgreSQL has).
const sqliteColumnsSQL = `
SELECT m.name || '.' || c.name || ' ' ||
       CASE
         WHEN upper(c.type) IN ('INTEGER', 'BIGINT', 'BOOLEAN') THEN 'int'
         WHEN upper(c.type) = 'DATETIME' THEN 'time'
         WHEN upper(c.type) = 'REAL' THEN 'float'
         WHEN upper(c.type) = 'BLOB' THEN 'bytes'
         ELSE lower(c.type)
       END || ' ' || CASE WHEN c."notnull" = 1 OR c.pk = 1 THEN 'not null' ELSE 'null' END
  FROM sqlite_master m, pragma_table_info(m.name) c
 WHERE m.type = 'table' AND m.name NOT LIKE 'sqlite_%'
   AND m.name NOT IN ('schema_migrations', 'schema_contracts') AND m.name NOT LIKE 'activities_fts%'`

const postgresColumnsSQL = `
SELECT table_name || '.' || column_name || ' ' ||
       CASE data_type
         WHEN 'bigint' THEN 'int'
         WHEN 'timestamp with time zone' THEN 'time'
         WHEN 'double precision' THEN 'float'
         WHEN 'bytea' THEN 'bytes'
         ELSE data_type
       END || ' ' || CASE WHEN is_nullable = 'NO' THEN 'not null' ELSE 'null' END
  FROM information_schema.columns
 WHERE table_schema = current_schema()
   AND table_name NOT IN ('schema_migrations', 'schema_contracts')
   AND NOT (table_name = 'activities' AND data_type = 'tsvector')`

const sqliteIndexesSQL = `
SELECT m.tbl_name || '.' || m.name || ' ' ||
       CASE WHEN il."unique" = 1 THEN 'unique' ELSE 'plain' END || ' ' ||
       CASE WHEN il.partial = 1 THEN 'partial' ELSE 'full' END
  FROM sqlite_master m JOIN pragma_index_list(m.tbl_name) il ON il.name = m.name
 WHERE m.type = 'index' AND m.name LIKE 'idx_%'`

const postgresIndexesSQL = `
SELECT t.relname || '.' || i.relname || ' ' ||
       CASE WHEN x.indisunique THEN 'unique' ELSE 'plain' END || ' ' ||
       CASE WHEN x.indpred IS NOT NULL THEN 'partial' ELSE 'full' END
  FROM pg_index x
  JOIN pg_class i ON i.oid = x.indexrelid
  JOIN pg_class t ON t.oid = x.indrelid
  JOIN pg_namespace n ON n.oid = t.relnamespace
 WHERE n.nspname = current_schema() AND i.relname LIKE 'idx_%'
   AND i.relname NOT LIKE 'idx_activities_search%' AND i.relname <> 'idx_host_command_history_command'`

const sqliteTriggersSQL = `
SELECT tbl_name || '.' || name FROM sqlite_master
 WHERE type = 'trigger' AND name NOT LIKE 'activities_fts_%'`

const postgresTriggersSQL = `
SELECT DISTINCT event_object_table || '.' || trigger_name
  FROM information_schema.triggers
 WHERE trigger_schema = current_schema() AND trigger_name NOT LIKE 'activities_search_vec_%'`

// diffLines lists the lines only in want (-) or only in got (+); both
// sorted.
func diffLines(want, got []string) string {
	in := func(s []string) map[string]bool {
		m := make(map[string]bool, len(s))
		for _, v := range s {
			m[v] = true
		}
		return m
	}
	w, g := in(want), in(got)
	var b strings.Builder
	for _, v := range want {
		if !g[v] {
			fmt.Fprintf(&b, "- %s\n", v)
		}
	}
	for _, v := range got {
		if !w[v] {
			fmt.Fprintf(&b, "+ %s\n", v)
		}
	}
	return b.String()
}
