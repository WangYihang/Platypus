package storage

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

// Multi-replica bookkeeping (#425): replica heartbeats, the agent
// presence table, named leases for leader election, shared WebSocket
// tickets and bulk upgrade batches. See docs/design/multi-replica.md.
//
// Every time is written by the Go side in UTC and compared against
// another Go time, so both backends order them the same way (SQLite
// keeps them as text in one format, PostgreSQL as TIMESTAMPTZ).

// Replica is one server_replicas row.
type Replica struct {
	ID           string
	BootID       string
	Addr         string
	Version      string
	ProtoVersion int
	Draining     bool
	StartedAt    time.Time
	HeartbeatAt  time.Time
	// Formats lists the on-disk formats the replica reads (#484). Read
	// back only when the replica's current boot wrote it: a row last
	// refreshed by an older server reads as none.
	Formats []string
}

// ReplicasRepo reads and writes server_replicas.
type ReplicasRepo struct{ db *sql.DB }

// Replicas returns the replica heartbeat repository.
func (db *DB) Replicas() *ReplicasRepo { return &ReplicasRepo{db: db.DB} }

// Heartbeat inserts or refreshes r's row.
func (r *ReplicasRepo) Heartbeat(ctx context.Context, rep Replica) error {
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO server_replicas
		  (id, boot_id, addr, version, proto_version, draining, started_at, heartbeat_at,
		   formats, formats_boot_id)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
		  boot_id = excluded.boot_id, addr = excluded.addr,
		  version = excluded.version, proto_version = excluded.proto_version,
		  draining = excluded.draining, started_at = excluded.started_at,
		  heartbeat_at = excluded.heartbeat_at,
		  formats = excluded.formats, formats_boot_id = excluded.formats_boot_id`,
		rep.ID, rep.BootID, rep.Addr, rep.Version, rep.ProtoVersion, rep.Draining,
		rep.StartedAt.UTC(), rep.HeartbeatAt.UTC(), strings.Join(rep.Formats, ","), rep.BootID)
	return err
}

// Delete removes a replica's row (clean shutdown).
func (r *ReplicasRepo) Delete(ctx context.Context, id string) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM server_replicas WHERE id = ?`, id)
	return err
}

// Live lists the replicas whose heartbeat is newer than since.
func (r *ReplicasRepo) Live(ctx context.Context, since time.Time) ([]Replica, error) {
	return r.list(ctx, `WHERE heartbeat_at > ? ORDER BY id`, since.UTC())
}

// All lists every replica row, live or not.
func (r *ReplicasRepo) All(ctx context.Context) ([]Replica, error) {
	return r.list(ctx, `ORDER BY id`)
}

// DeleteDead removes the rows whose heartbeat is older than before and
// returns their ids.
func (r *ReplicasRepo) DeleteDead(ctx context.Context, before time.Time) ([]string, error) {
	dead, err := r.list(ctx, `WHERE heartbeat_at <= ?`, before.UTC())
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(dead))
	for _, d := range dead {
		if _, err := r.db.ExecContext(ctx,
			`DELETE FROM server_replicas WHERE id = ? AND heartbeat_at <= ?`, d.ID, before.UTC()); err != nil {
			return ids, err
		}
		ids = append(ids, d.ID)
	}
	return ids, nil
}

func (r *ReplicasRepo) list(ctx context.Context, where string, args ...any) ([]Replica, error) {
	// where is a literal clause from this file; values are bound via args.
	q := `SELECT id, boot_id, addr, version, proto_version, draining, started_at, heartbeat_at, formats, formats_boot_id FROM server_replicas ` + where //nolint:gosec // G202: literal clause
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []Replica
	for rows.Next() {
		var (
			rep                    Replica
			formats, formatsBootID string
		)
		if err := rows.Scan(&rep.ID, &rep.BootID, &rep.Addr, &rep.Version, &rep.ProtoVersion,
			&rep.Draining, &rep.StartedAt, &rep.HeartbeatAt, &formats, &formatsBootID); err != nil {
			return nil, err
		}
		if formats != "" && formatsBootID == rep.BootID {
			rep.Formats = strings.Split(formats, ",")
		}
		out = append(out, rep)
	}
	return out, rows.Err()
}

// AgentPresence is where an agent's live link is held.
type AgentPresence struct {
	AgentID       string
	ReplicaID     string
	ReplicaAddr   string
	LinkSessionID string
	ConnectedAt   time.Time
}

// PresenceRepo reads and writes agent_link_presence.
type PresenceRepo struct{ db *sql.DB }

// AgentPresence returns the agent presence repository.
func (db *DB) AgentPresence() *PresenceRepo { return &PresenceRepo{db: db.DB} }

// Upsert records that replicaID now holds agentID's link. A reconnect
// to another replica takes the row over.
func (r *PresenceRepo) Upsert(ctx context.Context, p AgentPresence) error {
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO agent_link_presence (agent_id, replica_id, link_session_id, connected_at)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(agent_id) DO UPDATE SET
		  replica_id = excluded.replica_id,
		  link_session_id = excluded.link_session_id,
		  connected_at = excluded.connected_at`,
		p.AgentID, p.ReplicaID, p.LinkSessionID, p.ConnectedAt.UTC())
	return err
}

// Delete removes agentID's row only while it still names this
// replica's link session, so a late disconnect does not erase the row
// of a reconnect that already moved elsewhere.
func (r *PresenceRepo) Delete(ctx context.Context, agentID, replicaID, linkSessionID string) error {
	_, err := r.db.ExecContext(ctx, `
		DELETE FROM agent_link_presence
		 WHERE agent_id = ? AND replica_id = ? AND link_session_id = ?`,
		agentID, replicaID, linkSessionID)
	return err
}

// DeleteByReplica removes every row of replicaID (a replica starting
// up, whose previous instance's links are gone).
func (r *PresenceRepo) DeleteByReplica(ctx context.Context, replicaID string) (int64, error) {
	res, err := r.db.ExecContext(ctx, `DELETE FROM agent_link_presence WHERE replica_id = ?`, replicaID)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// SweepDead removes the rows of replicas without a heartbeat newer
// than liveSince.
func (r *PresenceRepo) SweepDead(ctx context.Context, liveSince time.Time) (int64, error) {
	res, err := r.db.ExecContext(ctx, `
		DELETE FROM agent_link_presence
		 WHERE replica_id NOT IN (SELECT id FROM server_replicas WHERE heartbeat_at > ?)`,
		liveSince.UTC())
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// Lookup returns agentID's presence when the replica holding it is
// live (heartbeat newer than liveSince).
func (r *PresenceRepo) Lookup(ctx context.Context, agentID string, liveSince time.Time) (*AgentPresence, error) {
	var p AgentPresence
	err := r.db.QueryRowContext(ctx, `
		SELECT p.agent_id, p.replica_id, s.addr, p.link_session_id, p.connected_at
		  FROM agent_link_presence p
		  JOIN server_replicas s ON s.id = p.replica_id
		 WHERE p.agent_id = ? AND s.heartbeat_at > ?`, agentID, liveSince.UTC()).
		Scan(&p.AgentID, &p.ReplicaID, &p.ReplicaAddr, &p.LinkSessionID, &p.ConnectedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}

// LiveRemote lists the presence rows of live replicas other than
// exceptReplica, with each replica's channel address.
func (r *PresenceRepo) LiveRemote(ctx context.Context, liveSince time.Time, exceptReplica string) ([]AgentPresence, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT p.agent_id, p.replica_id, s.addr, p.link_session_id, p.connected_at
		  FROM agent_link_presence p
		  JOIN server_replicas s ON s.id = p.replica_id
		 WHERE s.heartbeat_at > ? AND p.replica_id <> ?`, liveSince.UTC(), exceptReplica)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []AgentPresence
	for rows.Next() {
		var p AgentPresence
		if err := rows.Scan(&p.AgentID, &p.ReplicaID, &p.ReplicaAddr, &p.LinkSessionID, &p.ConnectedAt); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// DeadOwned lists the unfinished batches whose owner replica has no
// heartbeat after liveSince.
func (r *UpgradeBatchesRepo) DeadOwned(ctx context.Context, liveSince time.Time) ([]UpgradeBatch, error) {
	return r.list(ctx, `WHERE status <> ? AND owner_replica <> ''
		AND owner_replica NOT IN (SELECT id FROM server_replicas WHERE heartbeat_at > ?)`,
		UpgradeBatchDone, liveSince.UTC())
}

// Lease is one cluster_leases row.
type Lease struct {
	Name       string
	Holder     string
	Epoch      int64
	AcquiredAt time.Time
	ExpiresAt  time.Time
}

// LeasesRepo reads and writes cluster_leases.
type LeasesRepo struct{ db *sql.DB }

// Leases returns the lease repository.
func (db *DB) Leases() *LeasesRepo { return &LeasesRepo{db: db.DB} }

// Get returns the named lease, or ErrNotFound.
func (r *LeasesRepo) Get(ctx context.Context, name string) (*Lease, error) {
	var l Lease
	err := r.db.QueryRowContext(ctx, `
		SELECT name, holder, epoch, acquired_at, expires_at FROM cluster_leases WHERE name = ?`, name).
		Scan(&l.Name, &l.Holder, &l.Epoch, &l.AcquiredAt, &l.ExpiresAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &l, nil
}

// TryAcquire takes the named lease for holder until now+ttl when it is
// free, expired or already holder's. It returns the lease's epoch and
// whether holder has it. A write transaction serialises concurrent
// candidates on both backends.
func (r *LeasesRepo) TryAcquire(ctx context.Context, name, holder string, ttl time.Duration, now time.Time) (int64, bool, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, false, err
	}
	defer func() { _ = tx.Rollback() }()
	now = now.UTC()
	exp := now.Add(ttl)
	var cur Lease
	err = tx.QueryRowContext(ctx, `
		SELECT holder, epoch, expires_at FROM cluster_leases WHERE name = ?`, name).
		Scan(&cur.Holder, &cur.Epoch, &cur.ExpiresAt)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		cur.Epoch = 1
		_, err = tx.ExecContext(ctx, `
			INSERT INTO cluster_leases (name, holder, epoch, acquired_at, expires_at)
			VALUES (?, ?, ?, ?, ?)`, name, holder, cur.Epoch, now, exp)
	case err != nil:
		return 0, false, err
	case cur.Holder == holder:
		_, err = tx.ExecContext(ctx,
			`UPDATE cluster_leases SET expires_at = ? WHERE name = ?`, exp, name)
	case cur.ExpiresAt.After(now):
		return cur.Epoch, false, nil
	default:
		cur.Epoch++
		_, err = tx.ExecContext(ctx, `
			UPDATE cluster_leases SET holder = ?, epoch = ?, acquired_at = ?, expires_at = ?
			 WHERE name = ?`, holder, cur.Epoch, now, exp, name)
	}
	if err != nil {
		return 0, false, err
	}
	if err := tx.Commit(); err != nil {
		return 0, false, err
	}
	return cur.Epoch, true, nil
}

// Renew extends the lease holder acquired at epoch to now+ttl. It
// reports false when the lease expired or changed hands meanwhile.
func (r *LeasesRepo) Renew(ctx context.Context, name, holder string, epoch int64, ttl time.Duration, now time.Time) (bool, error) {
	now = now.UTC()
	res, err := r.db.ExecContext(ctx, `
		UPDATE cluster_leases SET expires_at = ?
		 WHERE name = ? AND holder = ? AND epoch = ? AND expires_at > ?`,
		now.Add(ttl), name, holder, epoch, now)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// Release lets the lease expire at once when holder still has it at
// epoch, so another replica takes over without waiting for the TTL.
func (r *LeasesRepo) Release(ctx context.Context, name, holder string, epoch int64, now time.Time) error {
	_, err := r.db.ExecContext(ctx, `
		UPDATE cluster_leases SET expires_at = ?
		 WHERE name = ? AND holder = ? AND epoch = ?`,
		now.UTC().Add(-time.Millisecond), name, holder, epoch)
	return err
}

// WSTicketsRepo reads and writes the shared one-shot WebSocket tickets.
type WSTicketsRepo struct{ db *sql.DB }

// WSTickets returns the WebSocket ticket repository.
func (db *DB) WSTickets() *WSTicketsRepo { return &WSTicketsRepo{db: db.DB} }

// Insert stores a ticket (by hash) with the JSON principal it was
// issued to ("" for none).
func (r *WSTicketsRepo) Insert(ctx context.Context, hash, tokenID, userID, principal string, expires time.Time) error {
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO ws_tickets (ticket_hash, token_id, user_id, principal, expires_at)
		VALUES (?, ?, ?, ?, ?)`, hash, tokenID, userID, nullIfEmpty(principal), expires.UTC())
	return err
}

// Consume deletes the ticket and returns its principal JSON. ok is
// false for an unknown, already used or expired ticket.
func (r *WSTicketsRepo) Consume(ctx context.Context, hash string, now time.Time) (principal string, ok bool, err error) {
	var (
		p   sql.NullString
		exp time.Time
	)
	err = r.db.QueryRowContext(ctx, `
		DELETE FROM ws_tickets WHERE ticket_hash = ? RETURNING principal, expires_at`, hash).
		Scan(&p, &exp)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	if !now.Before(exp) {
		return "", false, nil
	}
	return p.String, true, nil
}

// DeleteByToken drops the tickets minted with tokenID.
func (r *WSTicketsRepo) DeleteByToken(ctx context.Context, tokenID string) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM ws_tickets WHERE token_id = ? AND token_id <> ''`, tokenID)
	return err
}

// DeleteByUser drops the tickets minted for userID.
func (r *WSTicketsRepo) DeleteByUser(ctx context.Context, userID string) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM ws_tickets WHERE user_id = ? AND user_id <> ''`, userID)
	return err
}

// DeleteExpired drops tickets that expired before now.
func (r *WSTicketsRepo) DeleteExpired(ctx context.Context, now time.Time) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM ws_tickets WHERE expires_at <= ?`, now.UTC())
	return err
}

// Upgrade batch statuses.
const (
	UpgradeBatchQueued  = "queued"
	UpgradeBatchRunning = "running"
	UpgradeBatchDone    = "done"
)

// UpgradeBatch is one agent_upgrade_batches row; State is the batch's
// API JSON.
type UpgradeBatch struct {
	ID           string
	ProjectID    string
	OwnerReplica string
	Status       string
	State        string
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// UpgradeBatchesRepo reads and writes agent_upgrade_batches.
type UpgradeBatchesRepo struct{ db *sql.DB }

// UpgradeBatches returns the bulk upgrade batch repository.
func (db *DB) UpgradeBatches() *UpgradeBatchesRepo { return &UpgradeBatchesRepo{db: db.DB} }

// Create inserts a batch.
func (r *UpgradeBatchesRepo) Create(ctx context.Context, b UpgradeBatch) error {
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO agent_upgrade_batches (id, project_id, owner_replica, status, state, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		b.ID, b.ProjectID, b.OwnerReplica, b.Status, b.State, b.CreatedAt.UTC(), b.UpdatedAt.UTC())
	return err
}

// Update replaces a batch's status and state.
func (r *UpgradeBatchesRepo) Update(ctx context.Context, id, status, state string, at time.Time) error {
	_, err := r.db.ExecContext(ctx, `
		UPDATE agent_upgrade_batches SET status = ?, state = ?, updated_at = ? WHERE id = ?`,
		status, state, at.UTC(), id)
	return err
}

// Get returns one batch, or ErrNotFound.
func (r *UpgradeBatchesRepo) Get(ctx context.Context, id string) (*UpgradeBatch, error) {
	rows, err := r.list(ctx, `WHERE id = ?`, id)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, ErrNotFound
	}
	return &rows[0], nil
}

// Unfinished lists queued and running batches, oldest first.
func (r *UpgradeBatchesRepo) Unfinished(ctx context.Context) ([]UpgradeBatch, error) {
	return r.list(ctx, `WHERE status <> ? ORDER BY created_at`, UpgradeBatchDone)
}

// DeleteFinishedBefore drops finished batches last updated before t.
func (r *UpgradeBatchesRepo) DeleteFinishedBefore(ctx context.Context, t time.Time) error {
	_, err := r.db.ExecContext(ctx, `
		DELETE FROM agent_upgrade_batches WHERE status = ? AND updated_at < ?`, UpgradeBatchDone, t.UTC())
	return err
}

func (r *UpgradeBatchesRepo) list(ctx context.Context, where string, args ...any) ([]UpgradeBatch, error) {
	// where is a literal clause from this file; values are bound via args.
	q := `SELECT id, project_id, owner_replica, status, state, created_at, updated_at FROM agent_upgrade_batches ` + where //nolint:gosec // G202: literal clause
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []UpgradeBatch
	for rows.Next() {
		var b UpgradeBatch
		if err := rows.Scan(&b.ID, &b.ProjectID, &b.OwnerReplica, &b.Status, &b.State, &b.CreatedAt, &b.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// deadOwnerClause is the predicate "this row's replica_id names a
// replica without a recent heartbeat". Rows without an owner are left
// alone: during a rolling upgrade from a single-replica build they may
// belong to a live replica that does not stamp them.
const deadOwnerClause = `(replica_id IS NOT NULL AND replica_id <> ''
	AND replica_id NOT IN (SELECT id FROM server_replicas WHERE heartbeat_at > ?))`

// reclaimableOwnerClause is the predicate "this row's replica_id names this
// replica, no replica (single-replica rows) or a replica without a
// recent heartbeat": the rows a starting replica may close.
const reclaimableOwnerClause = `(replica_id IS NULL OR replica_id = '' OR replica_id = ?
	OR replica_id NOT IN (SELECT id FROM server_replicas WHERE heartbeat_at > ?))`
