package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// Tunnel is one tunnel that may live. It ends when its row is gone.
type Tunnel struct {
	ID        string
	ProjectID string
	HostID    string
	UserID    string
	// TokenID is the browser session it was opened with or, with IsToken,
	// the personal access token.
	TokenID string
	IsToken bool
	// SecretID is the secret of the token it was opened with.
	SecretID string
	Mode     string
	// CodeHash is the hash of the code that connects it once, "" since.
	CodeHash        string
	CodeExpiresAtMs int64
	ReplicaID       string // holds it since it was connected
	CreatedAtMs     int64
	ConnectedAtMs   int64 // 0: not connected yet

	// Of List only.
	Username string
	Hostname string
}

// TunnelCounts are how many tunnels a user, a host and the server have.
type TunnelCounts struct{ User, Host, Server int }

// TunnelPolicy is what a project says about port forwarding.
type TunnelPolicy struct {
	Enabled bool
	Targets []string // in the form of forward.ParseTarget
}

// TunnelsRepo stores tunnels and the projects' policies for them.
type TunnelsRepo struct {
	db        *sql.DB
	replicaID string
}

func (db *DB) Tunnels() *TunnelsRepo { return &TunnelsRepo{db: db.DB, replicaID: db.ReplicaID} }

const tunnelCols = `t.id, t.project_id, t.host_id, t.user_id, t.token_id, t.is_token, t.secret_id, t.mode,
	t.code_hash, t.code_expires_at, t.replica_id, t.created_at, t.connected_at`

func scanTunnel(row rowScanner, more ...any) (*Tunnel, error) {
	var t Tunnel
	var isToken int
	err := row.Scan(append([]any{
		&t.ID, &t.ProjectID, &t.HostID, &t.UserID, &t.TokenID, &isToken, &t.SecretID, &t.Mode,
		&t.CodeHash, &t.CodeExpiresAtMs, &t.ReplicaID, &t.CreatedAtMs, &t.ConnectedAtMs,
	}, more...)...)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	t.IsToken = isToken != 0
	return &t, err
}

// Create stores t, and forgets the tunnels nobody connected in time.
func (r *TunnelsRepo) Create(ctx context.Context, t *Tunnel) error {
	if _, err := r.db.ExecContext(ctx,
		`DELETE FROM tunnels WHERE connected_at = 0 AND code_expires_at <= ?`, t.CreatedAtMs); err != nil {
		return err
	}
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO tunnels (id, project_id, host_id, user_id, token_id, is_token, secret_id, mode,
			code_hash, code_expires_at, replica_id, created_at, connected_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, '', ?, 0)`,
		t.ID, t.ProjectID, t.HostID, t.UserID, t.TokenID, boolToInt(t.IsToken), t.SecretID, t.Mode,
		t.CodeHash, t.CodeExpiresAtMs, t.CreatedAtMs)
	return err
}

// Connect uses up the code of a tunnel, which this replica then holds.
// ErrNotFound: there is no such tunnel, or the code is another one, used or
// too old.
func (r *TunnelsRepo) Connect(ctx context.Context, id, codeHash string, now time.Time) (*Tunnel, error) {
	// A wrong code only reads: a write would hold up those of others.
	if t, err := r.Get(ctx, id); err != nil {
		return nil, err
	} else if t.CodeHash != codeHash {
		return nil, ErrNotFound
	}
	return scanTunnel(r.db.QueryRowContext(ctx, `
		UPDATE tunnels AS t SET code_hash = '', connected_at = ?, replica_id = ?
		 WHERE id = ? AND code_hash = ? AND code_hash <> '' AND code_expires_at > ?
		RETURNING id, project_id, host_id, user_id, token_id, is_token, secret_id, mode,
			code_hash, code_expires_at, replica_id, created_at, connected_at`,
		now.UnixMilli(), r.replicaID, id, codeHash, now.UnixMilli()))
}

// Get returns a tunnel, or ErrNotFound.
func (r *TunnelsRepo) Get(ctx context.Context, id string) (*Tunnel, error) {
	return scanTunnel(r.db.QueryRowContext(ctx, `SELECT `+tunnelCols+` FROM tunnels t WHERE t.id = ?`, id))
}

// Before counts the tunnels opened before t: those of its user, of its host
// and all. One nobody connected in time does not count.
func (r *TunnelsRepo) Before(ctx context.Context, t *Tunnel, now time.Time) (n TunnelCounts, err error) {
	err = r.db.QueryRowContext(ctx, `
		SELECT COALESCE(SUM(CASE WHEN user_id = ? THEN 1 ELSE 0 END), 0),
		       COALESCE(SUM(CASE WHEN host_id = ? THEN 1 ELSE 0 END), 0),
		       COUNT(*)
		  FROM tunnels
		 WHERE (connected_at > 0 OR code_expires_at > ?)
		   AND (created_at < ? OR (created_at = ? AND id < ?))`,
		t.UserID, t.HostID, now.UnixMilli(), t.CreatedAtMs, t.CreatedAtMs, t.ID).Scan(&n.User, &n.Host, &n.Server)
	return n, err
}

// List returns the connected tunnels of a project to hosts in reach, the oldest first; with
// userID only those of that user.
func (r *TunnelsRepo) List(ctx context.Context, reach HostReach, projectID, userID string) ([]*Tunnel, error) {
	reached, args := reach.where("t.project_id", "t.host_id")
	//nolint:gosec // G202: constant fragments, values bound
	rows, err := r.db.QueryContext(ctx, `
		SELECT `+tunnelCols+`, u.username, h.hostname
		  FROM tunnels t
		  JOIN users u ON u.id = t.user_id
		  JOIN hosts h ON h.id = t.host_id
		 WHERE t.project_id = ? AND (t.user_id = ? OR ? = '') AND t.connected_at > 0`+reached+`
		 ORDER BY t.created_at, t.id`, append([]any{projectID, userID, userID}, args...)...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []*Tunnel{}
	for rows.Next() {
		var username, hostname string
		t, err := scanTunnel(rows, &username, &hostname)
		if err != nil {
			return nil, err
		}
		t.Username, t.Hostname = username, hostname
		out = append(out, t)
	}
	return out, rows.Err()
}

// Delete ends a tunnel; ErrNotFound if it ended before.
func (r *TunnelsRepo) Delete(ctx context.Context, id string) error {
	res, err := r.db.ExecContext(ctx, `DELETE FROM tunnels WHERE id = ?`, id)
	if err != nil {
		return err
	}
	return expectOneRow(res)
}

// DeleteHeld forgets the tunnels a previous run of this server held.
func (r *TunnelsRepo) DeleteHeld(ctx context.Context) (int64, error) {
	return r.deleteWhere(ctx, `connected_at > 0`)
}

// DeleteReclaimable is DeleteHeld with several replicas: only the tunnels
// of this replica, and of those without a heartbeat after liveSince.
func (r *TunnelsRepo) DeleteReclaimable(ctx context.Context, liveSince time.Time) (int64, error) {
	return r.deleteWhere(ctx, `connected_at > 0 AND `+reclaimableOwnerClause, r.replicaID, liveSince.UTC())
}

// DeleteOfDeadReplicas forgets the tunnels of replicas without a heartbeat
// after liveSince.
func (r *TunnelsRepo) DeleteOfDeadReplicas(ctx context.Context, liveSince time.Time) (int64, error) {
	return r.deleteWhere(ctx, deadOwnerClause, liveSince.UTC())
}

func (r *TunnelsRepo) deleteWhere(ctx context.Context, where string, args ...any) (int64, error) {
	//nolint:gosec // G202: constant fragments, values bound
	res, err := r.db.ExecContext(ctx, `DELETE FROM tunnels WHERE `+where, args...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// Policy returns what a project says; ErrNotFound without the project.
func (r *TunnelsRepo) Policy(ctx context.Context, projectID string) (*TunnelPolicy, error) {
	var enabled int
	var targets string
	err := r.db.QueryRowContext(ctx,
		`SELECT tunnels_enabled, tunnel_targets FROM projects WHERE id = ?`, projectID).Scan(&enabled, &targets)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	p := &TunnelPolicy{Enabled: enabled != 0}
	return p, json.Unmarshal([]byte(targets), &p.Targets)
}

// SetPolicy stores a project's policy; ErrNotFound without the project.
func (r *TunnelsRepo) SetPolicy(ctx context.Context, projectID string, p *TunnelPolicy) error {
	targets, err := json.Marshal(append([]string{}, p.Targets...))
	if err != nil {
		return err
	}
	res, err := checkedExec(ctx, r.db, `UPDATE projects SET tunnels_enabled = ?, tunnel_targets = ? WHERE id = ?`,
		boolToInt(p.Enabled), string(targets), projectID)
	if err != nil {
		return err
	}
	return expectOneRow(res)
}
