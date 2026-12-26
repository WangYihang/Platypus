package storage

import (
	"context"
	"fmt"
	"sync"
)

// expectedSchema caches the highest embedded migration version; the
// embedded set cannot change at runtime.
// The set of versions is identical across dialects (only bodies may
// differ), so the dialect is irrelevant for the highest-version query.
var expectedSchema = sync.OnceValues(func() (int64, error) { return highestVersion(migrationsFS) })

// ExpectedSchemaVersion is the schema version this binary migrates
// to: the highest embedded migration.
func ExpectedSchemaVersion() (int64, error) { return expectedSchema() }

// ExpectedSchemaRequires is the oldest schema a server must know to run on a
// database that this binary has migrated: the highest `requires` of its
// contract migrations.
func ExpectedSchemaRequires() (int64, error) {
	all, err := loadMigrations(0, dialectSQLite)
	if err != nil {
		return 0, err
	}
	var highest int64
	for _, m := range all {
		if v, ok := contractRequires(m); ok {
			highest = max(highest, v)
		}
	}
	return highest, nil
}

// SchemaVersion returns the highest migration recorded in
// schema_migrations, i.e. the version the database is at.
func (db *DB) SchemaVersion(ctx context.Context) (int64, error) { return schemaVersion(ctx, db, "") }

// schemaVersion is SchemaVersion in the bookkeeping with the suffix.
func schemaVersion(ctx context.Context, q rowQuerier, suffix string) (int64, error) {
	var v int64
	if err := q.QueryRowContext(ctx, `SELECT COALESCE(MAX(version), 0) FROM schema_migrations`+suffix).Scan(&v); err != nil {
		return 0, fmt.Errorf("read schema version: %w", err)
	}
	return v, nil
}

// SchemaRequires returns the oldest schema version a server must know
// to run on this database: the highest `requires` of the contract
// migrations applied so far, 0 when there are none.
func (db *DB) SchemaRequires(ctx context.Context) (int64, error) { return schemaRequires(ctx, db, "") }

// schemaRequires leaves out the mark of an edition, which editionOf checks.
func schemaRequires(ctx context.Context, q rowQuerier, suffix string) (int64, error) {
	var v int64
	if err := q.QueryRowContext(ctx,
		fmt.Sprintf(`SELECT COALESCE(MAX(requires), 0) FROM schema_contracts%s WHERE version <> %d`, suffix, editionMark),
	).Scan(&v); err != nil {
		return 0, fmt.Errorf("read schema contracts: %w", err)
	}
	return v, nil
}

// LabelCount is one row of a grouped count: the group's label values
// (in query order) and its row count.
type LabelCount struct {
	Labels []string
	Count  int64
}

// EnrolledAgentsByOSVersion counts non-archived hosts grouped by
// operating system and agent build version. Empty values come back
// as "unknown". Callers bound the label sets themselves.
func (db *DB) EnrolledAgentsByOSVersion(ctx context.Context) ([]LabelCount, error) {
	return db.groupCount(ctx, `
		SELECT COALESCE(NULLIF(os, ''), 'unknown'),
		       COALESCE(NULLIF(build_version, ''), 'unknown'),
		       COUNT(*)
		  FROM hosts
		 WHERE archived_at IS NULL
		 GROUP BY 1, 2`, 2)
}

// ResumableJobsByState counts resumable jobs grouped by state.
func (db *DB) ResumableJobsByState(ctx context.Context) ([]LabelCount, error) {
	return db.groupCount(ctx, `SELECT state, COUNT(*) FROM resumable_jobs GROUP BY state`, 1)
}

// groupCount runs a query whose rows are nLabels TEXT columns then a
// COUNT, and collects them.
func (db *DB) groupCount(ctx context.Context, q string, nLabels int) ([]LabelCount, error) {
	rows, err := db.QueryContext(ctx, q)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []LabelCount
	for rows.Next() {
		lc := LabelCount{Labels: make([]string, nLabels)}
		dest := make([]any, 0, nLabels+1)
		for i := range lc.Labels {
			dest = append(dest, &lc.Labels[i])
		}
		dest = append(dest, &lc.Count)
		if err := rows.Scan(dest...); err != nil {
			return nil, err
		}
		out = append(out, lc)
	}
	return out, rows.Err()
}
