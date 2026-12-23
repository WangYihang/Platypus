package storage

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// maskBatch is how many stored results MaskStored handles in a transaction.
const maskBatch = 200

// MaskStored masks the results that were stored before the server did so on
// receipt: text is for a finding's place and match, result for the JSON
// answer that a job keeps. It returns how many it changed. What it handled is
// off the list of migration 000106, so it goes on where it was interrupted,
// and does nothing the next time.
func (r *ConfigAuditsRepo) MaskStored(ctx context.Context, text func(string) string, result func([]byte) []byte) (int, error) {
	changed := 0
	for {
		listed, n, err := r.maskBatch(ctx, text, result)
		if err != nil {
			return changed, fmt.Errorf("config_audits: mask stored: %w", err)
		}
		changed += n
		if listed == 0 {
			return changed, nil
		}
	}
}

func (r *ConfigAuditsRepo) maskBatch(ctx context.Context, text func(string) string, result func([]byte) []byte) (listed, changed int, err error) {
	type row struct{ source, id string }
	list, err := queryRows(ctx, r.db, `SELECT source, id FROM config_audit_unmasked ORDER BY source, id LIMIT ?`, []any{maskBatch}, maskBatch,
		func(s rowScanner) (u row, err error) { return u, s.Scan(&u.source, &u.id) })
	if err != nil || len(list) == 0 {
		return 0, 0, err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, 0, err
	}
	defer func() { _ = tx.Rollback() }()
	for _, u := range list {
		// First, so that the transaction starts as a writer.
		if _, err := tx.ExecContext(ctx, `DELETE FROM config_audit_unmasked WHERE source = ? AND id = ?`, u.source, u.id); err != nil {
			return 0, 0, err
		}
		var did bool
		if u.source == "job" {
			did, err = maskJobResult(ctx, tx, u.id, result)
		} else {
			did, err = maskLeak(ctx, tx, u.id, text)
		}
		// A result that is gone by now needs nothing.
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return 0, 0, err
		}
		if did {
			changed++
		}
	}
	return len(list), changed, tx.Commit()
}

func maskLeak(ctx context.Context, tx *sql.Tx, id string, mask func(string) string) (bool, error) {
	var location, match string
	err := tx.QueryRowContext(ctx, `SELECT location, match_redacted FROM host_config_leaks WHERE id = ?`, id).Scan(&location, &match)
	if err != nil || mask(location) == location && mask(match) == match {
		return false, err
	}
	_, err = tx.ExecContext(ctx, `UPDATE host_config_leaks SET location = ?, match_redacted = ? WHERE id = ?`, mask(location), mask(match), id)
	return err == nil, err
}

func maskJobResult(ctx context.Context, tx *sql.Tx, id string, mask func([]byte) []byte) (bool, error) {
	var stored []byte
	if err := tx.QueryRowContext(ctx, `SELECT result FROM resumable_jobs WHERE id = ?`, id).Scan(&stored); err != nil {
		return false, err
	}
	masked := mask(stored)
	if bytes.Equal(masked, stored) {
		return false, nil
	}
	_, err := tx.ExecContext(ctx, `UPDATE resumable_jobs SET result = ? WHERE id = ?`, masked, id)
	return err == nil, err
}
