package storage

import (
	"context"
	"database/sql"
	"errors"
	"slices"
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

func (db *DB) IssuedCerts() *IssuedCertRepo { return &IssuedCertRepo{db: db.Pool} }

type IssuedCertRepo struct {
	db *Pool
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
// adds a row, so the list is paged in SQL.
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

// LockActiveTx locks the unrevoked certificate serial of agentID inside tx, so
// that a revocation or renewal waits for its end, or makes this fail when it
// came first. ErrNotFound when there is none; ErrCertSuperseded when the same
// key has a newer one.
//
// An UPDATE that changes nothing is the row lock that both backends know. The
// check after it is a statement of its own, so that PostgreSQL shows a renewal
// committed while this one waited.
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

// RecordRenewed records c, a certificate this server issued to the agent and
// key of known but has no row of. False when it is recorded by now, or when
// its serial is another certificate's. ErrNotFound when known was revoked.
func (r *IssuedCertRepo) RecordRenewed(ctx context.Context, known, c *IssuedCert) (bool, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()
	// The lock makes a revocation of the key find c too.
	err = r.LockActiveTx(ctx, tx, known.ProjectID, known.Serial, known.AgentID)
	if errors.Is(err, ErrCertSuperseded) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var taken int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM issued_certs WHERE project_id = ? AND serial = ?`,
		c.ProjectID, c.Serial).Scan(&taken); err != nil || taken > 0 {
		return false, err
	}
	if err := r.InsertTx(ctx, tx, c); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

// RevokeKey revokes a certificate and every other one of the same agent and
// key in the project, in one transaction, and returns the serials, so that the
// caller can close their links. ErrNotFound when serial was never issued; one
// already revoked is no error, its siblings still go.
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
	revoked, err := revokeCerts(ctx, tx, projectID, match, args, byUser, reason, at)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	others := slices.DeleteFunc(revoked, func(s int64) bool { return s == serial })
	return append([]int64{serial}, others...), nil
}

// revokeCerts revokes the project's certificates that match, a literal
// condition with args, and returns their serials.
//
// The UPDATE repeats until it revokes nothing: on PostgreSQL a statement that
// waited for a renewal (LockActiveTx) does not see the certificate of that
// renewal, the next one does. One statement revokes all, so that two
// revocations lock the rows in the same order. A certificate issued after at
// is revoked at its issued_at, as revoked_at may not be earlier.
func revokeCerts(ctx context.Context, tx *sql.Tx, projectID, match string, args []any, byUser, reason string, at time.Time) ([]int64, error) {
	q := `
		UPDATE issued_certs
		   SET revoked_at = CASE WHEN issued_at > ? THEN issued_at ELSE ? END,
		       revoked_by_user = ?, revoked_reason = ?
		 WHERE project_id = ? AND revoked_at IS NULL AND ` + match + `
		RETURNING serial`
	args = append([]any{at.UTC(), at.UTC(), byUser, nullableString(reason), projectID}, args...)
	var revoked []int64
	for {
		more, err := updateReturningSerials(ctx, tx, q, args)
		if err != nil || len(more) == 0 {
			return revoked, err
		}
		revoked = append(revoked, more...)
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
