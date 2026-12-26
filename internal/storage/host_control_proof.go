package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// HostControlProof is the persisted per-host home control proof state.
// Token is stable until an operator rotates it; IssuedAt and WrittenAt
// are RFC3339 timestamps replicated into ~/.platypus/proof.json.
type HostControlProof struct {
	HostID        string `json:"host_id"`
	ProjectID     string `json:"project_id"`
	Token         string `json:"token"`
	Path          string `json:"path"`
	IssuedAt      string `json:"issued_at"`
	WrittenAt     string `json:"written_at"`
	LastError     string `json:"last_error"`
	CreatedAtUnix int64  `json:"created_at_unix"`
	UpdatedAtUnix int64  `json:"updated_at_unix"`
}

func (db *DB) HostControlProofs() *HostControlProofRepo {
	return &HostControlProofRepo{db: db.Pool}
}

type HostControlProofRepo struct {
	db *Pool
}

// Get returns the host's proof state or ErrNotFound before the first
// token has been issued.
func (r *HostControlProofRepo) Get(ctx context.Context, hostID string) (*HostControlProof, error) {
	var p HostControlProof
	err := r.db.QueryRowContext(ctx, `
		SELECT host_id, project_id, token, path, issued_at, written_at,
		       last_error, created_at_unix, updated_at_unix
		  FROM host_control_proofs
		 WHERE host_id = ?`, hostID).
		Scan(&p.HostID, &p.ProjectID, &p.Token, &p.Path, &p.IssuedAt,
			&p.WrittenAt, &p.LastError, &p.CreatedAtUnix, &p.UpdatedAtUnix)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("host_control_proofs: get: %w", err)
	}
	return &p, nil
}

// Upsert replaces the host's proof state, preserving CreatedAtUnix
// from the existing row when the caller leaves it zero.
func (r *HostControlProofRepo) Upsert(ctx context.Context, p *HostControlProof) error {
	if p == nil {
		return errors.New("host_control_proofs: Upsert with nil proof")
	}
	if p.HostID == "" || p.ProjectID == "" || p.Token == "" || p.IssuedAt == "" {
		return errors.New("host_control_proofs: host_id, project_id, token and issued_at are required")
	}
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO host_control_proofs (
			host_id, project_id, token, path, issued_at, written_at,
			last_error, created_at_unix, updated_at_unix
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(host_id) DO UPDATE SET
			project_id      = excluded.project_id,
			token           = excluded.token,
			path            = excluded.path,
			issued_at       = excluded.issued_at,
			written_at      = excluded.written_at,
			last_error      = excluded.last_error,
			updated_at_unix = excluded.updated_at_unix`,
		p.HostID, p.ProjectID, p.Token, p.Path, p.IssuedAt, p.WrittenAt,
		p.LastError, p.CreatedAtUnix, p.UpdatedAtUnix,
	)
	if err != nil {
		return fmt.Errorf("host_control_proofs: upsert: %w", err)
	}
	return nil
}

// CreateIfAbsent inserts the proof row when the host has none yet and
// leaves an existing token untouched otherwise. Callers re-read with
// Get to observe the winning token.
func (r *HostControlProofRepo) CreateIfAbsent(ctx context.Context, p *HostControlProof) error {
	if p == nil {
		return errors.New("host_control_proofs: CreateIfAbsent with nil proof")
	}
	if p.HostID == "" || p.ProjectID == "" || p.Token == "" || p.IssuedAt == "" {
		return errors.New("host_control_proofs: host_id, project_id, token and issued_at are required")
	}
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO host_control_proofs (
			host_id, project_id, token, path, issued_at, written_at,
			last_error, created_at_unix, updated_at_unix
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(host_id) DO NOTHING`,
		p.HostID, p.ProjectID, p.Token, p.Path, p.IssuedAt, p.WrittenAt,
		p.LastError, p.CreatedAtUnix, p.UpdatedAtUnix,
	)
	if err != nil {
		return fmt.Errorf("host_control_proofs: create if absent: %w", err)
	}
	return nil
}

// UpdateWriteResult records the outcome of one plugin write attempt
// without changing the token or issue time. Returns ErrNotFound when
// no token has been issued for the host.
func (r *HostControlProofRepo) UpdateWriteResult(
	ctx context.Context, hostID, path, writtenAt, lastError string, updatedAtUnix int64,
) error {
	res, err := r.db.ExecContext(ctx, `
		UPDATE host_control_proofs
		   SET path = ?, written_at = ?, last_error = ?, updated_at_unix = ?
		 WHERE host_id = ?`,
		path, writtenAt, lastError, updatedAtUnix, hostID,
	)
	if err != nil {
		return fmt.Errorf("host_control_proofs: update write result: %w", err)
	}
	n, err := res.RowsAffected()
	if err == nil && n == 0 {
		return ErrNotFound
	}
	return nil
}
