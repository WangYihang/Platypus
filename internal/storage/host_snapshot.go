package storage

import (
	"bytes"
	"compress/gzip"
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"maps"
	"strings"
)

// HostSnapshot is the latest snapshot of one inventory kind for a
// host. Payload is opaque JSON the server builds from a collector's
// pages; the store keeps it compressed and hands it back as plain
// JSON.
type HostSnapshot struct {
	HostID          string
	ProjectID       string
	CollectedAtUnix int64
	UpdatedAtUnix   int64
	Payload         []byte
	// ContentHash identifies the snapshot's content without its
	// collection time. When Save finds the stored row has the same
	// hash it only refreshes the timestamps. Empty disables that.
	ContentHash string
	// Unchanged is set by Save when the content matched the stored
	// row and the payload was not rewritten.
	Unchanged bool
}

// Payload encodings of a snapshot table's payload_encoding column.
const (
	snapshotEncodingPlain = ""
	snapshotEncodingGzip  = "gzip+base64"
	// snapshotCompressMin: smaller payloads are stored as they are.
	snapshotCompressMin = 512
)

// snapshotStore keeps one snapshot row per host in table, which has
// the columns of host_env_snapshots: host_id (primary key),
// project_id, collected_at_unix, updated_at_unix, payload,
// payload_encoding, content_hash and raw_bytes. A new snapshot kind
// creates such a table in its migration and wraps a snapshotStore, or is
// a kind in host_audits, which has one row per host and kind.
type snapshotStore struct {
	// db is the database, or a transaction save takes part in.
	db interface {
		ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
		QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
	}
	// table is a constant table name, never input.
	table string
	// kind is set for a table with a kind column.
	kind string
	// gzipReady reports whether every server sharing the database
	// reads compressed payloads in table. nil compresses always: right
	// for a table no older server knows of.
	gzipReady func(ctx context.Context) bool
}

// encodeSnapshotPayload stores raw compressed when it is large enough
// and compress is set. Otherwise it is stored as plain JSON.
func encodeSnapshotPayload(raw []byte, compress bool) (string, string, error) {
	if !compress || len(raw) < snapshotCompressMin {
		return string(raw), snapshotEncodingPlain, nil
	}
	return gzipPayload(raw)
}

func gzipPayload(raw []byte) (string, string, error) {
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write(raw); err != nil {
		return "", "", err
	}
	if err := zw.Close(); err != nil {
		return "", "", err
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes()), snapshotEncodingGzip, nil
}

// decodeSnapshotPayload reverses encodeSnapshotPayload. A row whose
// payload does not decode as its encoding says is returned as stored:
// an older server may have rewritten the payload in plain JSON without
// knowing the encoding column.
func decodeSnapshotPayload(stored, encoding string) []byte {
	if encoding != snapshotEncodingGzip {
		return []byte(stored)
	}
	gz, err := base64.StdEncoding.DecodeString(stored)
	if err != nil {
		return []byte(stored)
	}
	zr, err := gzip.NewReader(bytes.NewReader(gz))
	if err != nil {
		return []byte(stored)
	}
	defer func() { _ = zr.Close() }()
	raw, err := io.ReadAll(zr)
	if err != nil {
		return []byte(stored)
	}
	return raw
}

// save replaces the host's snapshot. One row per host keeps the table
// bounded across reconnects. A snapshot whose ContentHash matches the
// stored row only refreshes the row's timestamps.
func (s snapshotStore) save(ctx context.Context, snapshot *HostSnapshot) error {
	if snapshot == nil {
		return fmt.Errorf("%s: Save with nil snapshot", s.table)
	}
	if snapshot.HostID == "" || snapshot.ProjectID == "" {
		return fmt.Errorf("%s: host_id + project_id required", s.table)
	}
	snapshot.Unchanged = false
	if snapshot.ContentHash != "" {
		touch := "UPDATE " + s.table + //nolint:gosec // G202: constant table name, values bound
			` SET collected_at_unix = ?, updated_at_unix = ?
			 WHERE host_id = ? AND project_id = ? AND content_hash = ?`
		touch, args := equal(touch, []any{
			snapshot.CollectedAtUnix, snapshot.UpdatedAtUnix,
			snapshot.HostID, snapshot.ProjectID, snapshot.ContentHash,
		}, "kind", s.kind)
		res, err := s.db.ExecContext(ctx, touch, args...)
		if err != nil {
			return fmt.Errorf("%s: touch: %w", s.table, err)
		}
		if n, _ := res.RowsAffected(); n == 1 {
			snapshot.Unchanged = true
			return nil
		}
	}
	compress := len(snapshot.Payload) >= snapshotCompressMin && (s.gzipReady == nil || s.gzipReady(ctx))
	payload, encoding, err := encodeSnapshotPayload(snapshot.Payload, compress)
	if err != nil {
		return fmt.Errorf("%s: compress: %w", s.table, err)
	}
	key, value := "host_id", "?"
	args := []any{snapshot.HostID}
	if s.kind != "" {
		key, value, args = "host_id, kind", "?, ?", append(args, s.kind)
	}
	args = append(args, snapshot.ProjectID, snapshot.CollectedAtUnix, snapshot.UpdatedAtUnix,
		payload, encoding, snapshot.ContentHash, len(snapshot.Payload))
	upsert := "INSERT INTO " + s.table + //nolint:gosec // G202: constant names, values bound
		` (` + key + `, project_id, collected_at_unix, updated_at_unix, payload,
			payload_encoding, content_hash, raw_bytes
		) VALUES (` + value + `, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(` + key + `) DO UPDATE SET
			project_id        = excluded.project_id,
			collected_at_unix = excluded.collected_at_unix,
			updated_at_unix   = excluded.updated_at_unix,
			payload           = excluded.payload,
			payload_encoding  = excluded.payload_encoding,
			content_hash      = excluded.content_hash,
			raw_bytes         = excluded.raw_bytes`
	if _, err = s.db.ExecContext(ctx, upsert, args...); err != nil {
		return fmt.Errorf("%s: save: %w", s.table, err)
	}
	return nil
}

// get returns the host's latest snapshot, or ErrNotFound when the
// host has never been collected.
func (s snapshotStore) get(ctx context.Context, hostID string) (*HostSnapshot, error) {
	var (
		out               HostSnapshot
		payload, encoding string
	)
	query := `SELECT host_id, project_id, collected_at_unix, updated_at_unix, payload,
		       payload_encoding, content_hash FROM ` + s.table + //nolint:gosec // G202: constant table name, values bound
		` WHERE host_id = ?`
	query, args := equal(query, []any{hostID}, "kind", s.kind)
	err := s.db.QueryRowContext(ctx, query, args...).
		Scan(&out.HostID, &out.ProjectID, &out.CollectedAtUnix, &out.UpdatedAtUnix, &payload,
			&encoding, &out.ContentHash)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("%s: get: %w", s.table, err)
	}
	out.Payload = decodeSnapshotPayload(payload, encoding)
	return &out, nil
}

// contentHash returns the content hash of the host's snapshot, or
// ErrNotFound.
func (s snapshotStore) contentHash(ctx context.Context, hostID string) (string, error) {
	var hash string
	query, args := equal(`SELECT content_hash FROM `+s.table+` WHERE host_id = ?`, []any{hostID}, "kind", s.kind) //nolint:gosec // G202: constant table name, values bound
	err := s.db.QueryRowContext(ctx, query, args...).Scan(&hash)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return hash, err
}

// SnapshotStamp returns the content hash of the host's last collection of
// a kind that is a source of alerts, and when it was made, or ErrNotFound.
func (db *DB) SnapshotStamp(ctx context.Context, kind, hostID string) (hash string, at int64, err error) {
	store := findingStores[kind]
	switch kind {
	case InventoryKindSSHAudit:
		store.table = sshAuditTable
	case InventoryKindEnv:
		store.table = "host_env_snapshots"
	case InventoryKindDeveloperTools: // it has no findings
		store = auditStore(kind)
	}
	query, args := equal(`SELECT content_hash, collected_at_unix FROM `+store.table+` WHERE host_id = ?`, []any{hostID}, "kind", store.kind) //nolint:gosec // G202: constant table name, values bound
	err = db.QueryRowContext(ctx, query, args...).Scan(&hash, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return "", 0, ErrNotFound
	}
	return hash, at, err
}

// InventoryTimes says when each kind of inventory of a host, by its
// InventoryKind or HostList name, was last collected. A kind without
// data is left out.
func (db *DB) InventoryTimes(ctx context.Context, hostID string) (map[string]int64, error) {
	tables := map[string]string{
		InventoryKindEnv: "host_env_snapshots", InventoryKindSSHAudit: sshAuditTable, InventoryKindAutostart: autostartTable,
		InventoryKindContainers: containersTable,
	}
	maps.Copy(tables, hostListTables)
	parts := []string{
		`SELECT '` + InventoryKindHistory + `', MAX(last_seen_at_unix) FROM host_command_history WHERE host_id = ?`,
		`SELECT '` + InventoryKindAuthEvents + `', MAX(read_at_unix) FROM host_auth_sources WHERE host_id = ?`,
	}
	for kind, table := range tables {
		parts = append(parts, `SELECT '`+kind+`', collected_at_unix FROM `+table+` WHERE host_id = ?`)
	}
	parts = append(parts, `SELECT kind, collected_at_unix FROM host_audits WHERE host_id = ?`)
	args := make([]any, len(parts))
	for i := range args {
		args[i] = hostID
	}
	rows, err := db.QueryContext(ctx, strings.Join(parts, ` UNION ALL `), args...)
	if err != nil {
		return nil, fmt.Errorf("inventory times: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]int64{}
	for rows.Next() {
		var kind string
		var at sql.NullInt64
		if err := rows.Scan(&kind, &at); err != nil {
			return nil, fmt.Errorf("inventory times: %w", err)
		}
		if at.Int64 != 0 {
			out[kind] = at.Int64
		}
	}
	return out, rows.Err()
}
