package storage

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// HostApprovalStatus is the host-level approval state. See migration
// 000022 for the lifecycle semantics.
type HostApprovalStatus string

const (
	HostApprovalPending  HostApprovalStatus = "pending"
	HostApprovalApproved HostApprovalStatus = "approved"
	HostApprovalRejected HostApprovalStatus = "rejected"
)

// Approve makes a pending or rejected host approved and records who did it.
// One that conflicts with another host becomes a host of its own and loses the
// mark. ErrNotFound for an unknown id.
func (r *HostRepo) Approve(ctx context.Context, id, byUser, reason string, at time.Time) error {
	return inTx(ctx, r.db, func(tx *sql.Tx) error {
		if err := mayWrite(ctx, tx); err != nil {
			return err
		}
		// First, so its row lock has one of two at once tell of it.
		changed, err := execCount(ctx, tx, `UPDATE hosts SET approval_status = 'approved' WHERE id = ? AND approval_status <> 'approved'`, id)
		if err != nil {
			return err
		}
		n, err := execCount(ctx, tx, `
			UPDATE hosts
			   SET approval_decided_at = ?,
			       approval_decided_by = ?,
			       approval_reason = ?,
			       -- Approving a conflicting row makes it a host of
			       -- its own: the conflict is decided, for good.
			       conflict_kept_field = CASE WHEN conflict_field IN ('hardware_id', 'serial_number') THEN conflict_field
			                                  WHEN conflict_field = 'machine_id' THEN NULL ELSE conflict_kept_field END,
			       conflict_kept_host_id = CASE WHEN conflict_field IN ('machine_id', 'hardware_id', 'serial_number')
			                                    THEN conflict_host_id ELSE conflict_kept_host_id END,
			       conflict_host_id = NULL,
			       conflict_field = NULL
			 WHERE id = ?`,
			at.UTC(), byUser, nullIfEmpty(reason), id)
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrNotFound
		}
		if changed == 0 {
			return nil
		}
		return noteApproved(ctx, tx, id, byUser, at)
	})
}

// Reject transitions a host to `rejected`. Same shape as Approve.
// Callers should also revoke any cert linked to this host so the
// agent can't re-link by simply retrying — Reject only updates the
// approval flag.
func (r *HostRepo) Reject(ctx context.Context, id, byUser, reason string, at time.Time) error {
	res, err := checkedExec(ctx, r.db, `
		UPDATE hosts
		   SET approval_status = 'rejected',
		       hardware_uuid = NULL, hardware_serial = NULL, hardware_model = NULL, hardware_key = NULL,
		       approval_decided_at = ?,
		       approval_decided_by = ?,
		       approval_reason = ?
		 WHERE id = ?`,
		at.UTC(), byUser, nullIfEmpty(reason), id)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// ListPendingByProject returns every host in reach in a project still awaiting
// admin approval, oldest first so the operator works through the
// queue in arrival order. Drives the per-project approval drawer
// + the badge count on the top-bar.
func (r *HostRepo) ListPendingByProject(ctx context.Context, reach HostReach, projectID string) ([]*Host, error) {
	reached, args := reach.ofHosts()
	return r.query(ctx, `SELECT `+hostAllCols+` FROM hosts
		 WHERE project_id = ? AND approval_status = 'pending' AND archived_at IS NULL`+reached+`
		 ORDER BY first_seen_at ASC`, append([]any{projectID}, args...)...) //nolint:gosec // G202: constant fragments, values bound via args
}

// CountPendingByProject is a cheap COUNT(*) for the pending-approvals
// badge — avoids transferring all the rich-info columns when the UI
// only wants a number.
func (r *HostRepo) CountPendingByProject(ctx context.Context, reach HostReach, projectID string) (int, error) {
	var n int
	reached, args := reach.ofHosts()
	if err := r.db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM hosts
		 WHERE project_id = ? AND approval_status = 'pending'
		   AND archived_at IS NULL`+reached, append([]any{projectID}, args...)...).Scan(&n); err != nil {
		return 0, err
	}
	return n, nil
}

// Archive hides a host from the lists and keeps its row and everything that
// belongs to it, such as recordings and scans. It is the only "delete" of a
// host: whoever clears a list does not decide to destroy evidence. Restore
// undoes it.
func (r *HostRepo) Archive(ctx context.Context, id, byUser, reason string, at time.Time) error {
	res, err := checkedExec(ctx, r.db, `
		UPDATE hosts
		   SET archived_at = ?,
		       archived_by_user = ?,
		       archived_reason = ?
		 WHERE id = ? AND archived_at IS NULL`,
		at.UTC(), nullIfEmpty(byUser), nullIfEmpty(reason), id)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		// Either no such host, or it was already archived. Both are
		// "nothing to do" for the caller; the handler distinguishes
		// them with a Get when it needs to.
		return ErrNotFound
	}
	return nil
}

// Remove archives a host and revokes every certificate of its agent, in one
// transaction. A host that is archived already only loses the certificates.
func (r *HostRepo) Remove(ctx context.Context, id, byUser, reason string, at time.Time) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	h, err := scanHostSingle(tx.QueryRowContext(ctx, `SELECT `+hostAllCols+` FROM hosts WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE hosts
		   SET archived_at = ?, archived_by_user = ?, archived_reason = ?
		 WHERE id = ? AND archived_at IS NULL`,
		at.UTC(), nullIfEmpty(byUser), nullIfEmpty(reason), id); err != nil {
		return err
	}
	if _, err := revokeAgentCerts(ctx, tx, h.ProjectID, h.AgentID, byUser, "host removed", at.UTC()); err != nil {
		return err
	}
	// Gone for good: a working host is not offered to replace it.
	if _, err := tx.ExecContext(ctx, `
		UPDATE hosts SET conflict_host_id = NULL, conflict_field = NULL
		 WHERE conflict_host_id = ? AND approval_status = 'approved'`, id); err != nil {
		return err
	}
	return tx.Commit()
}

// Restore brings an archived host back into the fleet list, clearing
// the archive metadata so a later archive records its own actor and
// reason rather than inheriting the previous one.
func (r *HostRepo) Restore(ctx context.Context, id string) error {
	res, err := checkedExec(ctx, r.db, `
		UPDATE hosts
		   SET archived_at = NULL,
		       archived_by_user = NULL,
		       archived_reason = NULL
		 WHERE id = ? AND archived_at IS NOT NULL`, id)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// ListArchivedByProject returns one page of the project's archived
// hosts, most recently archived first (then by id), and the cursor of
// the next page ("" on the last). Backs the "show archived" view an
// operator uses to find something to restore.
func (r *HostRepo) ListArchivedByProject(ctx context.Context, reach HostReach, projectID string, page PageOpts) ([]*Host, string, error) {
	reached, args := reach.ofHosts()
	q := `SELECT ` + hostAllCols + ` FROM hosts WHERE project_id = ? AND archived_at IS NOT NULL` + reached
	args = append([]any{projectID}, args...)
	after, afterArgs, err := afterTimeID(page.Cursor, "archived_at", "id")
	if err != nil {
		return nil, "", err
	}
	if after != "" {
		q += ` AND ` + after
		args = append(args, afterArgs...)
	}
	return queryPage(ctx, r.db, q+` ORDER BY archived_at DESC, id DESC`, args, page.Size(), scanHostRow,
		func(h *Host) []string { return []string{timeKey(*h.ArchivedAt), h.ID} })
}

const hostNameExpr = `COALESCE(NULLIF(primary_alias, ''), hostname, '')`
