package storage

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"errors"
	"time"
)

// EnrollmentToken is a token to enroll agents with; SecretHash is all that
// is kept of the secret. The prefix `plt_` and the API (/pat-tokens) call it PAT for
// historical reasons, but it is not a user's personal access token.
type EnrollmentToken struct {
	TokenID      string
	SecretHash   []byte
	ProjectID    string
	IssuedByUser string
	IssuedAt     time.Time
	// ExpiresAt is nil when the token never expires.
	ExpiresAt *time.Time
	// MaxUses is nil when the token has no redemption cap.
	MaxUses *int
	Uses    int
	// BindingMachineID, when set, limits redemption to an agent that
	// reports this machine id. The agent reports it itself, so this
	// is no security boundary: it keeps a token meant for one machine
	// from being used on another by mistake, nothing more. Whoever
	// holds the token can report any machine id.
	BindingMachineID string
	BindingHostAlias string
	Description      string
	// AutoApprove makes the host that uses this token approved at once instead
	// of pending.
	AutoApprove   bool
	Revoked       bool
	RevokedAt     *time.Time
	RevokedByUser string
	RevokedReason string
}

// EnrollmentTokenOutcome is what became of a token in TryConsume.
type EnrollmentTokenOutcome string

const (
	EnrollmentOutcomeSuccess                EnrollmentTokenOutcome = "success"
	EnrollmentOutcomeUnknownToken           EnrollmentTokenOutcome = "unknown_token"
	EnrollmentOutcomeInvalidSecret          EnrollmentTokenOutcome = "invalid_secret"
	EnrollmentOutcomeExpired                EnrollmentTokenOutcome = "expired"
	EnrollmentOutcomeRevoked                EnrollmentTokenOutcome = "revoked"
	EnrollmentOutcomeMaxUsesReached         EnrollmentTokenOutcome = "max_uses_reached"
	EnrollmentOutcomeBindingMachineMismatch EnrollmentTokenOutcome = "binding_machine_mismatch"

	// Only of a join key.
	EnrollmentOutcomeJoinOff           EnrollmentTokenOutcome = "join_off"
	EnrollmentOutcomeNetworkNotAllowed EnrollmentTokenOutcome = "network_not_allowed"
	// EnrollmentOutcomeRepeated: the same request came a short while ago; no
	// second use was counted.
	EnrollmentOutcomeRepeated EnrollmentTokenOutcome = "repeated"
)

// EnrollmentStatus is a view-only value derived from EnrollmentToken at
// read time. We deliberately don't materialise this column in the
// database — keeping state in (revoked, expires_at, uses, max_uses)
// avoids any chance of drift between the derived value and the
// underlying facts.
type EnrollmentStatus string

const (
	EnrollmentStatusPending  EnrollmentStatus = "pending"
	EnrollmentStatusConsumed EnrollmentStatus = "consumed"
	EnrollmentStatusExpired  EnrollmentStatus = "expired"
	EnrollmentStatusRevoked  EnrollmentStatus = "revoked"
)

// Expired reports whether a finite expiry has passed. A nil ExpiresAt
// means the token never expires.
func (p *EnrollmentToken) Expired(now time.Time) bool {
	return p.ExpiresAt != nil && !p.ExpiresAt.After(now)
}

// UsesExhausted reports whether a finite max_uses cap has been reached.
// A nil MaxUses means unlimited uses.
func (p *EnrollmentToken) UsesExhausted() bool {
	return p.MaxUses != nil && p.Uses >= *p.MaxUses
}

// Status returns the derived status of the token as of `now`.
func (p *EnrollmentToken) Status(now time.Time) EnrollmentStatus {
	switch {
	case p.Revoked:
		return EnrollmentStatusRevoked
	case p.UsesExhausted():
		return EnrollmentStatusConsumed
	case p.Expired(now):
		return EnrollmentStatusExpired
	default:
		return EnrollmentStatusPending
	}
}

// ErrEnrollmentTokenAlreadyConsumed is returned by atomic redeem paths
// when a racing request successfully incremented uses first. It is NOT
// a CHECK failure on secret or binding — those have their own sentinel
// values.
var ErrEnrollmentTokenAlreadyConsumed = errors.New("storage: enrollment token already consumed")

func (db *DB) EnrollmentTokens() *EnrollmentTokenRepo { return &EnrollmentTokenRepo{db: db.DB} }

type EnrollmentTokenRepo struct {
	db *sql.DB
}

// Create inserts a row representing a freshly-minted enrollment token.
// The plaintext secret is hashed by the caller — we never want it
// materialised here.
func (r *EnrollmentTokenRepo) Create(ctx context.Context, p *EnrollmentToken) error {
	return inTx(ctx, r.db, func(tx *sql.Tx) error {
		if err := mayWrite(ctx, tx); err != nil {
			return err
		}
		return insertEnrollmentToken(ctx, tx, p)
	})
}

func insertEnrollmentToken(ctx context.Context, tx *sql.Tx, p *EnrollmentToken) error {
	var expiresAt any
	if p.ExpiresAt != nil {
		t := p.ExpiresAt.UTC()
		expiresAt = t
	}
	var maxUses any
	if p.MaxUses != nil {
		maxUses = *p.MaxUses
	}
	_, err := tx.ExecContext(ctx, `
		INSERT INTO enrollment_tokens (
			token_id, secret_hash, project_id, issued_by_user,
			issued_at, expires_at, max_uses, uses,
			binding_machine_id, binding_host_alias, description,
			auto_approve,
			revoked, revoked_at, revoked_by_user, revoked_reason
		) VALUES (?, ?, ?, ?, ?, ?, ?, 0, ?, ?, ?, ?, 0, NULL, NULL, NULL)`,
		p.TokenID, p.SecretHash, p.ProjectID, p.IssuedByUser,
		p.IssuedAt.UTC(), expiresAt, maxUses,
		nullableString(p.BindingMachineID),
		nullableString(p.BindingHostAlias),
		nullableString(p.Description),
		boolToInt(p.AutoApprove),
	)
	return err
}

// Get fetches an enrollment token by its token_id. Returns ErrNotFound if missing.
func (r *EnrollmentTokenRepo) Get(ctx context.Context, tokenID string) (*EnrollmentToken, error) {
	return r.scanOne(ctx, `
		SELECT token_id, secret_hash, project_id, issued_by_user, issued_at,
		       expires_at, max_uses, uses, binding_machine_id,
		       binding_host_alias, description, auto_approve, revoked, revoked_at,
		       revoked_by_user, revoked_reason
		  FROM enrollment_tokens WHERE token_id = ?`, tokenID)
}

// ListByProject returns one page of a project's enrollment tokens,
// newest first (then by id), and the cursor of the next page ("" on
// the last). includeInactive=false hides revoked rows (expired and
// used-up ones stay; callers filter by status in-app). Expired rows
// are kept, so the list is paged in SQL. Join keys have a list of their own.
func (r *EnrollmentTokenRepo) ListByProject(ctx context.Context, projectID string, includeInactive bool, page PageOpts) ([]*EnrollmentToken, string, error) {
	q := `
		SELECT token_id, secret_hash, project_id, issued_by_user, issued_at,
		       expires_at, max_uses, uses, binding_machine_id,
		       binding_host_alias, description, auto_approve, revoked, revoked_at,
		       revoked_by_user, revoked_reason
		  FROM enrollment_tokens WHERE project_id = ?
		   AND NOT EXISTS (SELECT 1 FROM join_keys j WHERE j.token_id = enrollment_tokens.token_id)`
	args := []any{projectID}
	if !includeInactive {
		q += ` AND revoked = 0`
	}
	after, afterArgs, err := afterTimeID(page.Cursor, "issued_at", "token_id")
	if err != nil {
		return nil, "", err
	}
	if after != "" {
		q += ` AND ` + after
		args = append(args, afterArgs...)
	}
	return queryPage(ctx, r.db, q+` ORDER BY issued_at DESC, token_id DESC`, args, page.Size(), scanEnrollmentToken,
		func(t *EnrollmentToken) []string { return []string{timeKey(t.IssuedAt), t.TokenID} })
}

// TokenUse is an attempt to use a token.
type TokenUse struct {
	TokenID   string
	Secret    []byte
	MachineID string
	Now       time.Time
	// What counts for a join key: where the request came from, and the hash of
	// the public key that is to get a certificate, for AgentID.
	IP      string
	KeyHash string
	AgentID string
}

// TryConsume checks a token and counts one use, in one statement, so that two
// attempts cannot both take the last one. The outcome goes to the logs. On
// success the returned token already has the new count; Join is set for a join
// key.
func (r *EnrollmentTokenRepo) TryConsume(ctx context.Context, u TokenUse) (*ConsumedToken, EnrollmentTokenOutcome, error) {
	// BEGIN IMMEDIATE grabs a RESERVED lock up-front in SQLite, forcing
	// concurrent writers to queue. This is how we make the
	// compare-then-update sequence atomic without FOR UPDATE.
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, "", err
	}
	defer func() { _ = tx.Rollback() }()

	p, err := scanEnrollmentTokenSingle(tx.QueryRowContext(ctx, `
		SELECT token_id, secret_hash, project_id, issued_by_user, issued_at,
		       expires_at, max_uses, uses, binding_machine_id,
		       binding_host_alias, description, auto_approve, revoked, revoked_at,
		       revoked_by_user, revoked_reason
		  FROM enrollment_tokens WHERE token_id = ?`, u.TokenID))
	if errors.Is(err, ErrNotFound) {
		return nil, EnrollmentOutcomeUnknownToken, nil
	}
	if err != nil {
		return nil, "", err
	}
	c := &ConsumedToken{EnrollmentToken: p}
	outcome, err := c.check(ctx, tx, u)
	if err != nil || outcome != EnrollmentOutcomeSuccess {
		return c, outcome, err
	}

	// Conditional UPDATE — double-guard against any lost race. If the row
	// state changed between our read and this write (impossible under
	// IMMEDIATE but cheap belt-and-braces), RowsAffected will be 0.
	n, err := execCount(ctx, tx, `
		UPDATE enrollment_tokens
		   SET uses = uses + 1
		 WHERE token_id = ?
		   AND revoked = 0
		   AND (expires_at IS NULL OR expires_at > ?)
		   AND (max_uses IS NULL OR uses < max_uses)`,
		u.TokenID, u.Now.UTC())
	if err != nil {
		return nil, "", err
	}
	if n == 0 {
		return c, EnrollmentOutcomeMaxUsesReached, nil
	}
	if c.Join != nil {
		if err := addJoinUse(ctx, tx, u); err != nil {
			return nil, "", err
		}
	}
	p.Uses++
	return c, EnrollmentOutcomeSuccess, tx.Commit()
}

// check says whether the token can be used, but for its count, which another
// attempt may change. Callers should give the agent one generic refusal. The
// order here only matters for the audit log.
func (c *ConsumedToken) check(ctx context.Context, tx *sql.Tx, u TokenUse) (EnrollmentTokenOutcome, error) {
	secretSum := sha256.Sum256(u.Secret)
	if subtle.ConstantTimeCompare(secretSum[:], c.SecretHash) != 1 {
		return EnrollmentOutcomeInvalidSecret, nil
	}
	var err error
	if c.Join, err = joinKeyOf(ctx, tx, c.TokenID); err != nil && !errors.Is(err, ErrNotFound) {
		return "", err
	}
	if c.Revoked {
		return EnrollmentOutcomeRevoked, nil
	}
	if c.Join != nil {
		if outcome, err := c.checkJoin(ctx, tx, u); err != nil || outcome != EnrollmentOutcomeSuccess {
			return outcome, err
		}
	}
	if c.Expired(u.Now) {
		return EnrollmentOutcomeExpired, nil
	}
	if c.UsesExhausted() {
		return EnrollmentOutcomeMaxUsesReached, nil
	}
	if c.BindingMachineID != "" && c.BindingMachineID != u.MachineID {
		return EnrollmentOutcomeBindingMachineMismatch, nil
	}
	return EnrollmentOutcomeSuccess, nil
}

// GiveBack takes back the use that TryConsume counted for agentID, whose
// enrollment then failed.
func (r *EnrollmentTokenRepo) GiveBack(ctx context.Context, tokenID, agentID string) error {
	return inTx(ctx, r.db, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM join_uses WHERE token_id = ? AND agent_id = ?`, tokenID, agentID); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE enrollment_tokens SET uses = uses - 1 WHERE token_id = ? AND uses > 0`, tokenID)
		return err
	})
}

// Revoke marks a token revoked. Idempotent — revoking twice is a no-op.
func (r *EnrollmentTokenRepo) Revoke(ctx context.Context, tokenID, byUser, reason string, at time.Time) error {
	res, err := r.db.ExecContext(ctx, `
		UPDATE enrollment_tokens
		   SET revoked = 1, revoked_at = ?, revoked_by_user = ?, revoked_reason = ?
		 WHERE token_id = ? AND revoked = 0`,
		at.UTC(), byUser, nullableString(reason), tokenID)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		// Either the row doesn't exist or it was already revoked. Use a
		// follow-up lookup to distinguish so the handler can return 404
		// vs 200 correctly.
		if _, err := r.Get(ctx, tokenID); errors.Is(err, ErrNotFound) {
			return ErrNotFound
		}
	}
	return nil
}

// scanOne runs q, scans a single row, and returns ErrNotFound on empty.
func (r *EnrollmentTokenRepo) scanOne(ctx context.Context, q string, args ...any) (*EnrollmentToken, error) {
	return scanEnrollmentTokenSingle(r.db.QueryRowContext(ctx, q, args...))
}

func scanEnrollmentTokenSingle(row rowScanner) (*EnrollmentToken, error) {
	p, err := scanEnrollmentToken(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return p, err
}

func scanEnrollmentToken(row rowScanner) (*EnrollmentToken, error) {
	var (
		p           EnrollmentToken
		bindMid     sql.NullString
		bindAlia    sql.NullString
		desc        sql.NullString
		autoApprove int
		expiresAt   sql.NullTime
		maxUses     sql.NullInt64
		revokAt     sql.NullTime
		revokBy     sql.NullString
		revokRes    sql.NullString
		revoked     int
	)
	err := row.Scan(
		&p.TokenID, &p.SecretHash, &p.ProjectID, &p.IssuedByUser,
		&p.IssuedAt, &expiresAt, &maxUses, &p.Uses,
		&bindMid, &bindAlia, &desc, &autoApprove,
		&revoked, &revokAt, &revokBy, &revokRes,
	)
	if err != nil {
		return nil, err
	}
	if expiresAt.Valid {
		t := expiresAt.Time
		p.ExpiresAt = &t
	}
	if maxUses.Valid {
		v := int(maxUses.Int64)
		p.MaxUses = &v
	}
	p.BindingMachineID = bindMid.String
	p.BindingHostAlias = bindAlia.String
	p.Description = desc.String
	p.AutoApprove = autoApprove == 1
	p.Revoked = revoked == 1
	if revokAt.Valid {
		t := revokAt.Time
		p.RevokedAt = &t
	}
	p.RevokedByUser = revokBy.String
	p.RevokedReason = revokRes.String
	return &p, nil
}

// nullableString maps "" → nil for columns we explicitly want NULL-free
// in the "unset" case. Keeps semantics crisp (binding_machine_id IS NULL
// vs binding_machine_id = ”).
func nullableString(s string) any {
	if s == "" {
		return nil
	}
	return s
}
