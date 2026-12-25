package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// Host annotations: a free-form note and a set of key/value
// tags an operator attaches to a host. Both live in side tables keyed
// by host_id and cascade on host delete, so a host that takes over a
// conflicting row (ReplaceWithConflicting keeps the target's id) keeps
// its annotations.

// HostNote is a host's note with who last wrote it and when (unix
// seconds). A host with no note reads as the zero value.
type HostNote struct {
	Note          string
	UpdatedBy     string
	UpdatedAtUnix int64
}

// HostTag is one key/value label on a host. Value is "" for a bare
// key.
type HostTag struct {
	Key           string
	Value         string
	CreatedBy     string
	CreatedAtUnix int64
}

// HostAnnotationRepo reads and writes host notes and tags.
type HostAnnotationRepo struct {
	db *sql.DB
}

// HostAnnotations returns the repo.
func (db *DB) HostAnnotations() *HostAnnotationRepo { return &HostAnnotationRepo{db: db.DB} }

// Note returns the host's note, or the zero value when it has none.
func (r *HostAnnotationRepo) Note(ctx context.Context, hostID string) (HostNote, error) {
	var n HostNote
	err := r.db.QueryRowContext(ctx,
		`SELECT note, updated_by, updated_at_unix FROM host_notes WHERE host_id = ?`, hostID).
		Scan(&n.Note, &n.UpdatedBy, &n.UpdatedAtUnix)
	if errors.Is(err, sql.ErrNoRows) {
		return HostNote{}, nil
	}
	if err != nil {
		return HostNote{}, fmt.Errorf("host_notes: get: %w", err)
	}
	return n, nil
}

// SetNote writes the host's note, overwriting any existing one. An
// empty note keeps the row (recording who cleared it); use it to show
// the note was deliberately emptied rather than never set.
func (r *HostAnnotationRepo) SetNote(ctx context.Context, hostID, projectID, note, by string, atUnix int64) error {
	if hostID == "" || projectID == "" {
		return errors.New("host_notes: host_id and project_id required")
	}
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO host_notes (host_id, project_id, note, updated_by, updated_at_unix)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(host_id) DO UPDATE SET
			note            = excluded.note,
			updated_by      = excluded.updated_by,
			updated_at_unix = excluded.updated_at_unix`,
		hostID, projectID, note, by, atUnix)
	if err != nil {
		return fmt.Errorf("host_notes: set: %w", err)
	}
	return nil
}

// Tags returns the host's tags, ordered by key.
func (r *HostAnnotationRepo) Tags(ctx context.Context, hostID string) ([]HostTag, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT key, value, created_by, created_at_unix FROM host_tags WHERE host_id = ? ORDER BY key`, hostID)
	if err != nil {
		return nil, fmt.Errorf("host_tags: list: %w", err)
	}
	defer func() { _ = rows.Close() }()
	tags := []HostTag{}
	for rows.Next() {
		var t HostTag
		if err := rows.Scan(&t.Key, &t.Value, &t.CreatedBy, &t.CreatedAtUnix); err != nil {
			return nil, fmt.Errorf("host_tags: scan: %w", err)
		}
		tags = append(tags, t)
	}
	return tags, rows.Err()
}

// SetTag adds or updates one tag. Re-tagging an existing key replaces
// its value and records the new author and time. As a tag may give access to
// the host, this and every other write of tags asks mayWrite.
func (r *HostAnnotationRepo) SetTag(ctx context.Context, hostID, projectID, key, value, by string, atUnix int64) error {
	if hostID == "" || projectID == "" || key == "" {
		return errors.New("host_tags: host_id, project_id and key required")
	}
	_, err := checkedExec(ctx, r.db, `
		INSERT INTO host_tags (host_id, project_id, key, value, created_by, created_at_unix)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(host_id, key) DO UPDATE SET
			value           = excluded.value,
			created_by      = excluded.created_by,
			created_at_unix = excluded.created_at_unix`,
		hostID, projectID, key, value, by, atUnix)
	if err != nil {
		return fmt.Errorf("host_tags: set: %w", err)
	}
	return nil
}

// DeleteTag removes one tag by key; it reports whether a row went.
// Deleting a missing tag is not an error.
func (r *HostAnnotationRepo) DeleteTag(ctx context.Context, hostID, key string) (bool, error) {
	res, err := checkedExec(ctx, r.db, `DELETE FROM host_tags WHERE host_id = ? AND key = ?`, hostID, key)
	if err != nil {
		return false, fmt.Errorf("host_tags: delete: %w", err)
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// SetTagOnHosts is SetTag for every one of hostIDs (no repeats), in one
// transaction, and returns how many hosts changed: one that has the tag
// with this value already keeps its author and time. Unless every id is
// a live host of the project nothing changes, and the error is
// ErrNotFound.
func (r *HostAnnotationRepo) SetTagOnHosts(ctx context.Context, projectID string, hostIDs []string, key, value, by string, atUnix int64) (int64, error) {
	return r.onHosts(ctx, projectID, hostIDs, func(tx *sql.Tx, in string, ids []any) (int64, error) {
		return execCount(ctx, tx, `
			INSERT INTO host_tags (host_id, project_id, key, value, created_by, created_at_unix)
			SELECT id, project_id, CAST(? AS TEXT), CAST(? AS TEXT), CAST(? AS TEXT), CAST(? AS BIGINT) FROM hosts WHERE id IN (`+in+`)
			ON CONFLICT(host_id, key) DO UPDATE SET
				value           = excluded.value,
				created_by      = excluded.created_by,
				created_at_unix = excluded.created_at_unix
			WHERE host_tags.value <> excluded.value`, append([]any{key, value, by, atUnix}, ids...)...)
	})
}

// DeleteTagOnHosts is DeleteTag for every one of hostIDs, as
// SetTagOnHosts, and returns how many hosts had the tag.
func (r *HostAnnotationRepo) DeleteTagOnHosts(ctx context.Context, projectID string, hostIDs []string, key string) (int64, error) {
	return r.onHosts(ctx, projectID, hostIDs, func(tx *sql.Tx, in string, ids []any) (int64, error) {
		return execCount(ctx, tx, `DELETE FROM host_tags WHERE key = ? AND host_id IN (`+in+`)`, append([]any{key}, ids...)...)
	})
}

// onHosts runs fn in a transaction in which every one of hostIDs is a
// live host of the project.
func (r *HostAnnotationRepo) onHosts(ctx context.Context, projectID string, hostIDs []string,
	fn func(tx *sql.Tx, in string, ids []any) (int64, error),
) (int64, error) {
	tx, err := checkedTx(ctx, r.db)
	if err != nil {
		return 0, fmt.Errorf("host_tags: bulk: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	in, ids := inList(hostIDs)
	var live int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM hosts WHERE project_id = ? AND archived_at IS NULL AND id IN (`+in+`)`,
		append([]any{projectID}, ids...)...).Scan(&live); err != nil {
		return 0, fmt.Errorf("host_tags: bulk: %w", err)
	}
	if missing := len(hostIDs) - live; missing > 0 {
		return 0, fmt.Errorf("%w: %d of %d hosts are archived or not in the project", ErrNotFound, missing, len(hostIDs))
	}
	n, err := fn(tx, in, ids)
	if err != nil {
		return 0, fmt.Errorf("host_tags: bulk: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("host_tags: bulk: commit: %w", err)
	}
	return n, nil
}

// HostIDsByTag returns the ids of the project's hosts carrying a tag.
// key is required; an empty value matches any value for that key, a
// non-empty value matches it exactly. Archived hosts are left out, as
// in every other host listing. Ids come back sorted.
func (r *HostAnnotationRepo) HostIDsByTag(ctx context.Context, projectID, key, value string) ([]string, error) {
	if projectID == "" || key == "" {
		return nil, errors.New("host_tags: project_id and key required")
	}
	q := `SELECT t.host_id FROM host_tags t
		JOIN hosts h ON h.id = t.host_id
		WHERE t.project_id = ? AND t.key = ? AND h.archived_at IS NULL`
	args := []any{projectID, key}
	if value != "" {
		q += ` AND t.value = ?`
		args = append(args, value)
	}
	q += ` ORDER BY t.host_id`
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("host_tags: by tag: %w", err)
	}
	defer func() { _ = rows.Close() }()
	ids := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("host_tags: scan id: %w", err)
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// TagFilter selects the hosts carrying a tag: Key with any value when
// Value is "", or Key with exactly Value. Keys and values are compared
// as stored (case-sensitive).
type TagFilter struct {
	Key   string
	Value string
}

// tagFilterSQL is the WHERE fragment (starting with " AND", or empty)
// that keeps the hosts rows carrying every tag in tags, and its args.
// One EXISTS per tag, so several tags mean all of them (AND).
func tagFilterSQL(tags []TagFilter) (string, []any) { return tagsOfHostSQL("hosts.id", tags) }

// tagsOfHostSQL is tagFilterSQL for a row that has the host's id in the column
// host.
func tagsOfHostSQL(host string, tags []TagFilter) (string, []any) {
	var b strings.Builder
	args := make([]any, 0, 2*len(tags))
	for _, t := range tags {
		b.WriteString(` AND EXISTS (SELECT 1 FROM host_tags ht WHERE ht.host_id = ` + host + ` AND ht.key = ?`)
		args = append(args, t.Key)
		if t.Value != "" {
			b.WriteString(` AND ht.value = ?`)
			args = append(args, t.Value)
		}
		b.WriteString(`)`)
	}
	return b.String(), args
}

// TagsByProject returns the tags of every host of the project, keyed
// by host id, each host's tags ordered by key. Hosts without tags are
// absent. One query, for host lists.
func (r *HostAnnotationRepo) TagsByProject(ctx context.Context, projectID string) (map[string][]HostTag, error) {
	return r.tagsWhere(ctx, `project_id = ?`, projectID)
}

// TagsByHosts is TagsByProject for the given hosts only: one query for
// a page of a host list.
func (r *HostAnnotationRepo) TagsByHosts(ctx context.Context, hostIDs []string) (map[string][]HostTag, error) {
	if len(hostIDs) == 0 {
		return map[string][]HostTag{}, nil
	}
	in, args := inList(hostIDs)
	return r.tagsWhere(ctx, `host_id IN (`+in+`)`, args...)
}

func (r *HostAnnotationRepo) tagsWhere(ctx context.Context, where string, args ...any) (map[string][]HostTag, error) {
	q := `SELECT host_id, key, value, created_by, created_at_unix FROM host_tags WHERE ` + where + ` ORDER BY host_id, key` //nolint:gosec // G202: constant fragments, values bound via args
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("host_tags: list: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string][]HostTag{}
	for rows.Next() {
		var id string
		var t HostTag
		if err := rows.Scan(&id, &t.Key, &t.Value, &t.CreatedBy, &t.CreatedAtUnix); err != nil {
			return nil, fmt.Errorf("host_tags: scan: %w", err)
		}
		out[id] = append(out[id], t)
	}
	return out, rows.Err()
}
