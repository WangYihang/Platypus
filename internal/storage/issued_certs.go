package storage

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// IssuedCert is one row in issued_certs — the authoritative record of a
// certificate the project CA has signed. Append-only: revocation marks
// revoked_at, never deletes. The (project_id, serial) pair uniquely
// identifies a cert and is what appears in the CRL.
type IssuedCert struct {
	Serial        int64
	ProjectID     string
	AgentID       string
	CertPEM       string
	PubKeyPEM     string
	IssuedAt      time.Time
	NotBefore     time.Time
	NotAfter      time.Time
	IssuedReason  string // "enroll" | "rotation" | "reissue" | "admin"
	IssuedByUser  string
	RevokedAt     *time.Time
	RevokedByUser string
	RevokedReason string
}

// IsActive reports whether the cert is currently usable: not revoked
// and not past its expiry. Used by tests and by the /certs admin view.
func (c *IssuedCert) IsActive(now time.Time) bool {
	if c.RevokedAt != nil {
		return false
	}
	return c.NotAfter.After(now) && !c.NotBefore.After(now)
}

func (db *DB) IssuedCerts() *IssuedCertRepo { return &IssuedCertRepo{db: db.DB} }

type IssuedCertRepo struct {
	db *sql.DB
}

// InsertTx inserts a freshly-signed cert inside an existing transaction.
// The caller (enrollment.Service.IssueAgentCert) first calls
// ProjectCA.AllocateSerial to get a fresh serial, signs the cert, then
// calls this — all in one transaction so a failure between issue and
// persist doesn't leak out-of-band certs.
func (r *IssuedCertRepo) InsertTx(ctx context.Context, tx *sql.Tx, c *IssuedCert) error {
	_, err := tx.ExecContext(ctx, `
		INSERT INTO issued_certs (
			serial, project_id, agent_id, cert_pem, pubkey_pem,
			issued_at, not_before, not_after, issued_reason,
			issued_by_user, revoked_at, revoked_by_user, revoked_reason
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULL, NULL, NULL)`,
		c.Serial, c.ProjectID, nullableString(c.AgentID), c.CertPEM, c.PubKeyPEM,
		c.IssuedAt.UTC(), c.NotBefore.UTC(), c.NotAfter.UTC(),
		c.IssuedReason, nullableString(c.IssuedByUser),
	)
	return err
}

// ListByProject returns one page of a project's issued certs, newest
// (highest serial) first, and the cursor of the next page ("" on the
// last). Set activeOnly=true to filter out revoked + expired rows (hot
// path for the admin "active certs" view). Every issue and renewal
// adds a row, so the list is paged in SQL (#518).
func (r *IssuedCertRepo) ListByProject(ctx context.Context, projectID string, activeOnly bool, now time.Time, page PageOpts) ([]*IssuedCert, string, error) {
	q := `
		SELECT serial, project_id, agent_id, cert_pem, pubkey_pem,
		       issued_at, not_before, not_after, issued_reason,
		       issued_by_user, revoked_at, revoked_by_user, revoked_reason
		  FROM issued_certs WHERE project_id = ?`
	args := []any{projectID}
	if activeOnly {
		q += ` AND revoked_at IS NULL AND not_after > ?`
		args = append(args, now.UTC())
	}
	if page.Cursor != "" {
		key, err := decodeCursor(page.Cursor, 1)
		if err != nil {
			return nil, "", err
		}
		serial, err := keyInt(key[0])
		if err != nil {
			return nil, "", err
		}
		q += ` AND serial < ?`
		args = append(args, serial)
	}
	return queryPage(ctx, r.db, q+` ORDER BY serial DESC`, args, page.Size(), scanIssuedCert,
		func(c *IssuedCert) []string { return []string{intKey(c.Serial)} })
}

// Get fetches a specific cert by (project, serial). Returns ErrNotFound
// if missing.
func (r *IssuedCertRepo) Get(ctx context.Context, projectID string, serial int64) (*IssuedCert, error) {
	row := r.db.QueryRowContext(ctx, `
		SELECT serial, project_id, agent_id, cert_pem, pubkey_pem,
		       issued_at, not_before, not_after, issued_reason,
		       issued_by_user, revoked_at, revoked_by_user, revoked_reason
		  FROM issued_certs WHERE project_id = ? AND serial = ?`, projectID, serial)
	c, err := scanIssuedCert(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return c, err
}

// Revoke marks a cert revoked. Idempotent — revoking an already-revoked
// cert is a no-op. byUser is "" when the server itself revokes it.
func (r *IssuedCertRepo) Revoke(ctx context.Context, projectID string, serial int64, byUser, reason string, at time.Time) error {
	res, err := r.db.ExecContext(ctx, `
		UPDATE issued_certs
		   SET revoked_at = ?, revoked_by_user = ?, revoked_reason = ?
		 WHERE project_id = ? AND serial = ? AND revoked_at IS NULL`,
		at.UTC(), nullableString(byUser), nullableString(reason), projectID, serial)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		// Either missing or already revoked — disambiguate via a Get so
		// handlers can 404 correctly.
		if _, err := r.Get(ctx, projectID, serial); errors.Is(err, ErrNotFound) {
			return ErrNotFound
		}
	}
	return nil
}

// ErrCertSuperseded is LockActiveTx finding a newer unrevoked
// certificate of the same agent and key: the locked one has already
// been renewed.
var ErrCertSuperseded = errors.New("storage: certificate already renewed")

// LockActiveTx locks, inside tx, the unrevoked certificate serial of
// agentID in projectID, so a concurrent revocation or renewal waits for
// tx to end (or, having run first, makes this fail). Returns
// ErrNotFound when there is no such certificate: unknown, issued to
// another agent, or revoked; ErrCertSuperseded when a newer unrevoked
// certificate of the same key exists (serials only grow). The no-op
// UPDATE is the row lock both backends understand (SQLite holds the
// database write lock anyway); the check after it is a new statement,
// so on PostgreSQL it sees a renewal committed while this one waited.
func (r *IssuedCertRepo) LockActiveTx(ctx context.Context, tx *sql.Tx, projectID string, serial int64, agentID string) error {
	res, err := tx.ExecContext(ctx, `
		UPDATE issued_certs SET serial = serial
		 WHERE project_id = ? AND serial = ? AND agent_id = ? AND revoked_at IS NULL`,
		projectID, serial, agentID)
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
	var newer int
	if err := tx.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM issued_certs n
		  JOIN issued_certs p ON n.project_id = p.project_id AND n.agent_id = p.agent_id AND n.pubkey_pem = p.pubkey_pem
		 WHERE p.project_id = ? AND p.serial = ? AND p.pubkey_pem <> ''
		   AND n.serial > p.serial AND n.revoked_at IS NULL`,
		projectID, serial).Scan(&newer); err != nil {
		return err
	}
	if newer > 0 {
		return ErrCertSuperseded
	}
	return nil
}

// LatestActiveForKey returns the newest unrevoked certificate (highest
// serial) of agentID for the public key pubKeyPEM in projectID,
// expired or not: the one a renewal of that key extends. ErrNotFound
// when there is none.
func (r *IssuedCertRepo) LatestActiveForKey(ctx context.Context, projectID, agentID, pubKeyPEM string) (*IssuedCert, error) {
	row := r.db.QueryRowContext(ctx, `
		SELECT serial, project_id, agent_id, cert_pem, pubkey_pem,
		       issued_at, not_before, not_after, issued_reason,
		       issued_by_user, revoked_at, revoked_by_user, revoked_reason
		  FROM issued_certs
		 WHERE project_id = ? AND agent_id = ? AND pubkey_pem = ? AND revoked_at IS NULL
		 ORDER BY serial DESC LIMIT 1`, projectID, agentID, pubKeyPEM)
	c, err := scanIssuedCert(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return c, err
}

// RevokeKey revokes a certificate and every other unrevoked
// certificate of the same agent and public key in the project (the
// renewals of one key: revoking any of them revokes the key), in one
// transaction. It returns serial plus the serials it revoked besides,
// so the caller can close the links that proved any of them. Revoking
// an already revoked certificate is not an error: its siblings are
// still swept. ErrNotFound when serial was never issued.
//
// The UPDATE repeats until it revokes nothing: on PostgreSQL a
// statement that waited for a renewal's lock on its parent
// (LockActiveTx) does not see the certificate that renewal then
// committed; the next statement does. A renewal that has not locked
// its parent yet finds it revoked. Target and siblings are revoked by
// the same statement, so two revocations of one key lock its rows in
// the same order. A renewal committed after at was taken is revoked
// at its own issued_at (revoked_at may not precede issued_at).
func (r *IssuedCertRepo) RevokeKey(ctx context.Context, projectID string, serial int64, byUser, reason string, at time.Time) ([]int64, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	var (
		agentID sql.NullString
		pubKey  string
	)
	err = tx.QueryRowContext(ctx, `
		SELECT agent_id, pubkey_pem FROM issued_certs
		 WHERE project_id = ? AND serial = ?`, projectID, serial).Scan(&agentID, &pubKey)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	match, args := `serial = ?`, []any{serial}
	// A row without an agent or a key names no key to sweep.
	if agentID.String != "" && pubKey != "" {
		match, args = `(serial = ? OR (agent_id = ? AND pubkey_pem = ?))`, []any{serial, agentID.String, pubKey}
	}
	q := `
		UPDATE issued_certs
		   SET revoked_at = CASE WHEN issued_at > ? THEN issued_at ELSE ? END,
		       revoked_by_user = ?, revoked_reason = ?
		 WHERE project_id = ? AND revoked_at IS NULL AND ` + match + `
		RETURNING serial`
	args = append([]any{at.UTC(), at.UTC(), byUser, nullableString(reason), projectID}, args...)
	revoked, err := revokeUntilNone(ctx, tx, q, args, serial)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return revoked, nil
}

// revokeUntilNone repeats the revoking UPDATE q until it revokes
// nothing, and returns serial followed by the other serials revoked.
func revokeUntilNone(ctx context.Context, tx *sql.Tx, q string, args []any, serial int64) ([]int64, error) {
	revoked := []int64{serial}
	for {
		more, err := updateReturningSerials(ctx, tx, q, args)
		if err != nil || len(more) == 0 {
			return revoked, err
		}
		for _, s := range more {
			if s != serial {
				revoked = append(revoked, s)
			}
		}
	}
}

// updateReturningSerials runs an UPDATE ... RETURNING serial in tx.
func updateReturningSerials(ctx context.Context, tx *sql.Tx, q string, args []any) ([]int64, error) {
	rows, err := tx.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []int64
	for rows.Next() {
		var s int64
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// ListRevokedLive returns certs that are revoked AND still within their
// not_after window — i.e. the entries that actually belong in a CRL.
// Rows whose not_after has passed are redundant (natural expiry) and
// get dropped from the CRL automatically.
func (r *IssuedCertRepo) ListRevokedLive(ctx context.Context, projectID string, now time.Time) ([]*IssuedCert, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT serial, project_id, agent_id, cert_pem, pubkey_pem,
		       issued_at, not_before, not_after, issued_reason,
		       issued_by_user, revoked_at, revoked_by_user, revoked_reason
		  FROM issued_certs
		 WHERE project_id = ? AND revoked_at IS NOT NULL AND not_after > ?
		 ORDER BY serial DESC`, projectID, now.UTC())
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []*IssuedCert
	for rows.Next() {
		c, err := scanIssuedCert(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func scanIssuedCert(row rowScanner) (*IssuedCert, error) {
	var (
		c         IssuedCert
		agentID   sql.NullString
		issuedBy  sql.NullString
		revAt     sql.NullTime
		revBy     sql.NullString
		revReason sql.NullString
	)
	err := row.Scan(
		&c.Serial, &c.ProjectID, &agentID, &c.CertPEM, &c.PubKeyPEM,
		&c.IssuedAt, &c.NotBefore, &c.NotAfter, &c.IssuedReason,
		&issuedBy, &revAt, &revBy, &revReason,
	)
	if err != nil {
		return nil, err
	}
	c.AgentID = agentID.String
	c.IssuedByUser = issuedBy.String
	if revAt.Valid {
		t := revAt.Time
		c.RevokedAt = &t
	}
	c.RevokedByUser = revBy.String
	c.RevokedReason = revReason.String
	return &c, nil
}
