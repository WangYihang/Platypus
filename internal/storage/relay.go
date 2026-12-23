package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// RelayHost is a host that may carry the connections of others (#595).
type RelayHost struct {
	AgentID string
	Addrs   []string // host:port where it carries others
	Next    string   // agent id of the host its link goes through, "" if none
	Never   bool     // a person said that it carries nobody
}

// RelayProject is what the hosts of a project are to know.
type RelayProject struct {
	Hosts []RelayHost // by agent id
	// Barred are agent ids that the server refuses, RevokedCerts serials:
	// both only while there is a certificate that has not expired.
	Barred       []string
	RevokedCerts []int64
}

// RelayRepo stores who carries others.
type RelayRepo struct{ db *sql.DB }

func (db *DB) Relay() *RelayRepo { return &RelayRepo{db: db.DB} }

// Enabled returns the project's switch; ErrNotFound without the project.
func (r *RelayRepo) Enabled(ctx context.Context, projectID string) (bool, error) {
	var on int
	err := r.db.QueryRowContext(ctx, `SELECT relay_enabled FROM projects WHERE id = ?`, projectID).Scan(&on)
	if errors.Is(err, sql.ErrNoRows) {
		return false, ErrNotFound
	}
	return on != 0, err
}

// SetEnabled sets the project's switch; ErrNotFound without the project.
func (r *RelayRepo) SetEnabled(ctx context.Context, projectID string, on bool) error {
	res, err := r.db.ExecContext(ctx, `UPDATE projects SET relay_enabled = ? WHERE id = ?`, boolToInt(on), projectID)
	if err != nil {
		return err
	}
	return expectOneRow(res)
}

// SetNever says whether a host carries nobody; ErrNotFound without the host.
func (r *RelayRepo) SetNever(ctx context.Context, hostID string, never bool) error {
	res, err := r.db.ExecContext(ctx, `
		INSERT INTO host_relay (host_id, never) SELECT id, ? FROM hosts WHERE id = ?
		ON CONFLICT (host_id) DO UPDATE SET never = excluded.never`, boolToInt(never), hostID)
	if err != nil {
		return err
	}
	return expectOneRow(res)
}

// NeverHosts returns the ids of the hosts that carry nobody.
func (r *RelayRepo) NeverHosts(ctx context.Context, projectID string) ([]string, error) {
	return relayColumn[string](ctx, r.db,
		`SELECT h.id FROM hosts h JOIN host_relay r ON r.host_id = h.id
		  WHERE h.project_id = ? AND r.never <> 0 AND h.archived_at IS NULL ORDER BY h.id`, projectID)
}

// SetReported stores what an agent said when it connected. It writes nothing
// if that is what is stored, as all agents connect at once after a restart.
func (r *RelayRepo) SetReported(ctx context.Context, agentID string, addrs []string, next string) error {
	b, err := json.Marshal(append([]string{}, addrs...))
	if err != nil {
		return err
	}
	_, err = r.db.ExecContext(ctx, `
		INSERT INTO host_relay (host_id, addrs, next_agent_id) SELECT id, ?, ? FROM hosts WHERE agent_id = ?
		ON CONFLICT (host_id) DO UPDATE SET addrs = excluded.addrs, next_agent_id = excluded.next_agent_id
		 WHERE host_relay.addrs <> excluded.addrs OR host_relay.next_agent_id <> excluded.next_agent_id`, string(b), next, agentID)
	return err
}

// Project returns the hosts seen since then, and who is not to be let in.
func (r *RelayRepo) Project(ctx context.Context, projectID string, since, now time.Time) (*RelayProject, error) {
	p := &RelayProject{}
	var err error
	if p.Hosts, err = r.hosts(ctx, projectID, since); err != nil {
		return nil, err
	}
	if p.Barred, err = relayColumn[string](ctx, r.db, `
		SELECT DISTINCT h.agent_id FROM hosts h
		  JOIN issued_certs c ON c.project_id = h.project_id AND c.agent_id = h.agent_id
		 WHERE h.project_id = ? AND (h.archived_at IS NOT NULL OR h.approval_status = 'rejected')
		   AND c.not_after > ? ORDER BY h.agent_id`, projectID, now.UTC()); err != nil {
		return nil, err
	}
	p.RevokedCerts, err = relayColumn[int64](ctx, r.db, `
		SELECT serial FROM issued_certs
		 WHERE project_id = ? AND revoked_at IS NOT NULL AND not_after > ? ORDER BY serial`, projectID, now.UTC())
	return p, err
}

func (r *RelayRepo) hosts(ctx context.Context, projectID string, since time.Time) ([]RelayHost, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT h.agent_id, r.addrs, r.next_agent_id, r.never FROM hosts h JOIN host_relay r ON r.host_id = h.id
		 WHERE h.project_id = ? AND h.archived_at IS NULL AND h.approval_status = 'approved'
		   AND h.agent_id IS NOT NULL AND h.agent_id <> '' AND h.last_seen_at > ? ORDER BY h.agent_id`, projectID, since.UTC())
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []RelayHost
	for rows.Next() {
		var h RelayHost
		var addrs string
		var never int
		if err := rows.Scan(&h.AgentID, &addrs, &h.Next, &never); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(addrs), &h.Addrs); err != nil {
			return nil, err
		}
		h.Never = never != 0
		out = append(out, h)
	}
	return out, rows.Err()
}

func relayColumn[T any](ctx context.Context, db *sql.DB, q string, args ...any) ([]T, error) {
	rows, err := db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []T
	for rows.Next() {
		var v T
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
