package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// Inventory policy modes (#460).
const (
	// InventoryModeFull collects the inventory and shows values to
	// callers allowed to see them. The default.
	InventoryModeFull = "full"
	// InventoryModeMasked collects the inventory and masks values that
	// match the policy's name patterns or a secret detector, for every
	// caller.
	InventoryModeMasked = "masked"
	// InventoryModeDisabled stops collection (on connect and on
	// demand). Stored data stays readable.
	InventoryModeDisabled = "disabled"
)

// ValidInventoryMode reports whether m is a known mode.
func ValidInventoryMode(m string) bool {
	switch m {
	case InventoryModeFull, InventoryModeMasked, InventoryModeDisabled:
		return true
	}
	return false
}

// InventoryPolicy is the collection and redaction policy of a project
// (HostID empty) or of one host, overriding its project's.
type InventoryPolicy struct {
	ProjectID      string
	HostID         string
	Mode           string
	RedactPatterns []string
	UpdatedAtUnix  int64
	UpdatedBy      string
}

// InventoryPolicies returns the repo handle.
func (db *DB) InventoryPolicies() *InventoryPolicyRepo {
	return &InventoryPolicyRepo{db: db.DB}
}

// InventoryPolicyRepo stores inventory_policies rows.
type InventoryPolicyRepo struct {
	db *sql.DB
}

// Patterns are stored one per line; a pattern never contains a
// newline (the operation layer validates them).
func joinPatterns(p []string) string { return strings.Join(p, "\n") }

func splitPatterns(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

// Get returns the policy row for (projectID, hostID); hostID "" is the
// project's own. ErrNotFound when none was set.
func (r *InventoryPolicyRepo) Get(ctx context.Context, projectID, hostID string) (*InventoryPolicy, error) {
	var (
		p        InventoryPolicy
		patterns string
	)
	err := r.db.QueryRowContext(ctx, `
		SELECT project_id, host_id, mode, redact_patterns, updated_at_unix, updated_by
		  FROM inventory_policies
		 WHERE project_id = ? AND host_id = ?`, projectID, hostID).
		Scan(&p.ProjectID, &p.HostID, &p.Mode, &patterns, &p.UpdatedAtUnix, &p.UpdatedBy)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("inventory_policies: get: %w", err)
	}
	p.RedactPatterns = splitPatterns(patterns)
	return &p, nil
}

// Effective returns the policy that applies to a host: its own row,
// else its project's, else nil (the default policy).
func (r *InventoryPolicyRepo) Effective(ctx context.Context, projectID, hostID string) (*InventoryPolicy, error) {
	if hostID != "" {
		p, err := r.Get(ctx, projectID, hostID)
		if err == nil || !errors.Is(err, ErrNotFound) {
			return p, err
		}
	}
	p, err := r.Get(ctx, projectID, "")
	if errors.Is(err, ErrNotFound) {
		return nil, nil
	}
	return p, err
}

// Put creates or replaces a policy row.
func (r *InventoryPolicyRepo) Put(ctx context.Context, p *InventoryPolicy) error {
	if p == nil || p.ProjectID == "" {
		return errors.New("inventory_policies: project_id required")
	}
	if !ValidInventoryMode(p.Mode) {
		return fmt.Errorf("inventory_policies: invalid mode %q", p.Mode)
	}
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO inventory_policies (
			project_id, host_id, mode, redact_patterns, updated_at_unix, updated_by
		) VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(project_id, host_id) DO UPDATE SET
			mode            = excluded.mode,
			redact_patterns = excluded.redact_patterns,
			updated_at_unix = excluded.updated_at_unix,
			updated_by      = excluded.updated_by`,
		p.ProjectID, p.HostID, p.Mode, joinPatterns(p.RedactPatterns), p.UpdatedAtUnix, p.UpdatedBy)
	if err != nil {
		return fmt.Errorf("inventory_policies: put: %w", err)
	}
	return nil
}

// Delete removes a policy row; deleting a host's row makes it inherit
// its project's policy again. Deleting a missing row is not an error.
func (r *InventoryPolicyRepo) Delete(ctx context.Context, projectID, hostID string) error {
	_, err := r.db.ExecContext(ctx,
		`DELETE FROM inventory_policies WHERE project_id = ? AND host_id = ?`, projectID, hostID)
	if err != nil {
		return fmt.Errorf("inventory_policies: delete: %w", err)
	}
	return nil
}
