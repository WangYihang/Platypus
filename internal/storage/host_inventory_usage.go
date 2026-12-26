package storage

import (
	"context"
	"fmt"
	"strings"
)

// InventoryUsage is what the inventory tables hold, for metrics.
type InventoryUsage struct {
	EnvSnapshots        int64
	EnvStoredBytes      int64 // payload bytes as stored (compressed)
	EnvRawBytes         int64 // payload bytes uncompressed
	HistoryEntries      int64
	HistoryStoredBytes  int64 // command text bytes
	SSHAudits           int64
	SSHAuditBytes       int64 // payload bytes as stored (compressed)
	SSHKeys             int64
	SSHKeyBytes         int64 // comment and option text bytes
	AuthEvents          int64
	AuthEventBytes      int64 // user name and detail text bytes
	AutostartEntries    int64
	AutostartEntryBytes int64 // command and detail text bytes
	Containers          int64
	ContainerBytes      int64 // command and detail text bytes
	ContainerImages     int64
	ContainerImageBytes int64 // tag and detail text bytes
	// AuditItems are those of host_audit_items by kind.
	AuditItems map[string]StoredRows
}

// StoredRows counts rows and the bytes of their names and details.
type StoredRows struct{ Rows, Bytes int64 }

// InventoryUsage sums the inventory tables. It scans them, so callers
// run it from a background loop, not per request.
func (db *DB) InventoryUsage(ctx context.Context) (*InventoryUsage, error) {
	var u InventoryUsage
	err := db.QueryRowContext(ctx, `
		SELECT COUNT(*), COALESCE(SUM(LENGTH(payload)), 0),
		       COALESCE(SUM(CASE WHEN raw_bytes > 0 THEN raw_bytes ELSE LENGTH(payload) END), 0)
		  FROM host_env_snapshots`).Scan(&u.EnvSnapshots, &u.EnvStoredBytes, &u.EnvRawBytes)
	if err != nil {
		return nil, fmt.Errorf("inventory usage: env: %w", err)
	}
	u.HistoryEntries, u.HistoryStoredBytes, err = db.largeUsage(ctx, "host_command_history", "command")
	if err != nil {
		return nil, fmt.Errorf("inventory usage: history: %w", err)
	}
	err = db.QueryRowContext(ctx, `
		SELECT a.n, a.b, k.n, k.b FROM
		       (SELECT COUNT(*) AS n, COALESCE(SUM(LENGTH(payload)), 0) AS b FROM host_ssh_audits) a,
		       (SELECT COUNT(*) AS n, COALESCE(SUM(LENGTH(comment) + LENGTH(options)), 0) AS b FROM host_ssh_keys) k`).
		Scan(&u.SSHAudits, &u.SSHAuditBytes, &u.SSHKeys, &u.SSHKeyBytes)
	if err != nil {
		return nil, fmt.Errorf("inventory usage: ssh audit: %w", err)
	}
	u.AuthEvents, u.AuthEventBytes, err = db.largeUsage(ctx, "host_auth_events", "username", "details")
	if err != nil {
		return nil, fmt.Errorf("inventory usage: auth events: %w", err)
	}
	err = db.QueryRowContext(ctx, `
		SELECT COUNT(*), COALESCE(SUM(LENGTH(commands) + LENGTH(details)), 0) FROM host_autostart_entries`).
		Scan(&u.AutostartEntries, &u.AutostartEntryBytes)
	if err != nil {
		return nil, fmt.Errorf("inventory usage: autostart: %w", err)
	}
	err = db.QueryRowContext(ctx, `
		SELECT c.n, c.b, i.n, i.b FROM
		       (SELECT COUNT(*) AS n, COALESCE(SUM(LENGTH(command) + LENGTH(details)), 0) AS b FROM host_container_items) c,
		       (SELECT COUNT(*) AS n, COALESCE(SUM(LENGTH(tags) + LENGTH(details)), 0) AS b FROM host_container_images) i`).
		Scan(&u.Containers, &u.ContainerBytes, &u.ContainerImages, &u.ContainerImageBytes)
	if err != nil {
		return nil, fmt.Errorf("inventory usage: containers: %w", err)
	}
	u.AuditItems, err = db.auditUsage(ctx)
	return &u, err
}

// largeUsage counts the rows of a table and the bytes in columns. For a large
// one PostgreSQL has estimates, a few percent off: to read it all takes seconds,
// and pushes what others need out of the memory of the database.
func (db *DB) largeUsage(ctx context.Context, table string, columns ...string) (rows, bytes int64, err error) {
	if dialectOf(db) == dialectPostgres {
		in, args := inList(columns)
		err = db.QueryRowContext(ctx, `SELECT CAST(c.reltuples AS BIGINT), CAST(c.reltuples * (SELECT COALESCE(SUM(s.avg_width), 0)
			FROM pg_stats s WHERE s.schemaname = current_schema() AND s.tablename = c.relname AND s.attname IN (`+in+`)) AS BIGINT)
			FROM pg_class c WHERE c.oid = to_regclass(?)`, append(args, table)...).Scan(&rows, &bytes)
		if err != nil || rows >= exactRows {
			return rows, bytes, err
		}
	}
	//nolint:gosec // G202: constant names
	err = db.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(LENGTH(`+strings.Join(columns, `) + LENGTH(`)+`)), 0) FROM `+table).Scan(&rows, &bytes)
	return rows, bytes, err
}

// exactRows is how many rows are counted one by one.
const exactRows = 100_000
