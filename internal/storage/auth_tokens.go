package storage

import (
	"context"
	"database/sql"
	"encoding/hex"
	"errors"
	"slices"
	"time"

	"github.com/WangYihang/Platypus/internal/optoken"
	"github.com/WangYihang/Platypus/internal/user"
)

// PAT is a personal access token. It belongs to a user and not to a project;
// its scopes are limited by the user's role at each use.
type PAT struct {
	TokenID     string
	SecretHash  []byte
	UserID      string
	Name        string
	Description string
	Scopes      []string
	// Projects is where the token works. Creating one without any project
	// is an error; it has none once the last one was deleted.
	Projects TokenProjects
	// Addresses is where it may be used from, as optoken.ParseAddress reads
	// them; empty for anywhere.
	Addresses []string
	// Old is the secret before SecretHash, and when it was last used.
	Old       optoken.OldSecret
	OldUsedAt time.Time
	// MCPClient is the AI client that last connected with the token over
	// MCP: nil for an ordinary token, "" for one made for an AI agent that
	// has not connected yet (auth_tokens.mcp_client).
	MCPClient     *string
	CreatedAt     time.Time
	ExpiresAt     time.Time
	LastUsedAt    *time.Time
	LastUsedIP    string
	UserAgent     string
	Revoked       bool
	RevokedAt     *time.Time
	RevokedByUser string
	RevokedReason string
}

// UserSession is the typed view of an auth_tokens row with kind=
// 'user_session'. Roles / scopes are intentionally absent — sessions
// inherit them from the live users.role at verify time so a demoted
// admin sees the change on the next request rather than at the next
// logout.
type UserSession struct {
	TokenID    string
	SecretHash []byte
	UserID     string
	// Name and GivenBy are those of a sign-in for terminals
	// (optoken.ForTerminals): what its command line is called, and the session
	// that gave it.
	Name, GivenBy string
	UserAgent     string
	CreatedAt     time.Time
	ExpiresAt     time.Time
	IdleExpiresAt time.Time
	LastUsedAt    *time.Time
	LastUsedIP    string
	Revoked       bool
	RevokedAt     *time.Time
	RevokedByUser string
	RevokedReason string
}

// AuthTokens returns the repo accessor. Mirrors the (db *DB).EnrollmentTokens()
// pattern so callers don't learn about a different access shape per kind.
func (db *DB) AuthTokens() *AuthTokenRepo { return &AuthTokenRepo{db: db.Pool} }

type AuthTokenRepo struct {
	db *Pool
}

// CreatePAT inserts a row representing a freshly-minted user PAT. The
// caller has already hashed the secret. Validates the input shape
// against what the table CHECK requires so the error message points
// at the offending field instead of returning a generic CHECK failure.
func (r *AuthTokenRepo) CreatePAT(ctx context.Context, p *PAT) error {
	if err := validatePAT(p); err != nil {
		return err
	}
	tx, err := checkedTx(ctx, r.db)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	// scopes_enforced is for a server before v2.8.0 on the same database.
	_, err = tx.ExecContext(ctx, `
		INSERT INTO auth_tokens (
			token_id, kind, secret_hash, user_id,
			name, description,
			created_at, expires_at,
			scopes, scopes_enforced, mcp_client, all_projects, addresses
		) VALUES (?, 'pat', ?, ?, ?, ?, ?, ?, ?, 1, ?, ?, ?)`,
		p.TokenID,
		p.mark().Put(p.SecretHash),
		p.UserID,
		p.Name,
		nullableString(p.Description),
		p.CreatedAt.UTC(),
		p.ExpiresAt.UTC(),
		optoken.FormatList(p.Scopes),
		p.MCPClient,
		boolToInt(p.Projects.All),
		optoken.FormatList(p.Addresses),
	)
	if err != nil {
		return err
	}
	if err := insertTokenProjects(ctx, tx, p.TokenID, p.Projects); err != nil {
		return err
	}
	return tx.Commit()
}

// mark is the mark of its stored hash.
func (p *PAT) mark() optoken.Mark { return optoken.MarkFor(p.Projects.All, p.Addresses) }

func validatePAT(p *PAT) error {
	switch {
	case p == nil:
		return errors.New("storage: PAT is nil")
	case p.TokenID == "":
		return errors.New("storage: PAT.TokenID empty")
	case p.UserID == "":
		return errors.New("storage: PAT.UserID empty")
	case p.Name == "":
		return errors.New("storage: PAT.Name empty (required by CHECK)")
	case len(p.Scopes) == 0:
		return errors.New("storage: PAT.Scopes empty (required by CHECK)")
	case len(p.SecretHash) == 0:
		return errors.New("storage: PAT.SecretHash empty")
	case p.CreatedAt.IsZero():
		return errors.New("storage: PAT.CreatedAt unset")
	case p.ExpiresAt.IsZero():
		return errors.New("storage: PAT.ExpiresAt unset")
	case !p.Projects.All && len(p.Projects.IDs) == 0:
		return errors.New("storage: PAT.Projects empty")
	}
	return nil
}

// GetPAT fetches a single PAT by id. ErrNotFound for missing rows;
// the kind filter rejects rows of any other kind so the typed accessor
// never silently leaks a session row as a PAT.
func (r *AuthTokenRepo) GetPAT(ctx context.Context, tokenID string) (*PAT, error) {
	row := r.db.QueryRowContext(ctx, baseSelect+` WHERE token_id = ? AND kind = 'pat'`, tokenID)
	rec, err := scanAuthTokenRow(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return rowToPAT(rec), nil
}

// ListPATsForUser returns the PATs a user owns, newest first. When
// includeRevoked is false, revoked rows are filtered server-side.
// Drives the Tokens tab on the /account page.
func (r *AuthTokenRepo) ListPATsForUser(ctx context.Context, userID string, includeRevoked bool) ([]*PAT, error) {
	q := baseSelect + ` WHERE kind = 'pat' AND user_id = ?`
	if !includeRevoked {
		q += ` AND revoked_at IS NULL`
	}
	q += ` ORDER BY created_at DESC`
	rows, err := r.db.QueryContext(ctx, q, userID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []*PAT
	for rows.Next() {
		rec, err := scanAuthTokenRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, rowToPAT(rec))
	}
	return out, rows.Err()
}

// CreateSession inserts an auth_tokens row with kind='user_session'.
// Validates the input shape against what the table CHECK requires —
// the DB will reject any inconsistency, but a Go-side check gives the
// caller a precise error message instead of a generic CHECK failure.
func (r *AuthTokenRepo) CreateSession(ctx context.Context, s *UserSession) error {
	return insertSession(ctx, r.db, s)
}

// CreateSessionIf is CreateSession for a user who has signed in with the
// password of this hash, or ErrPasswordChanged: a new password ends the
// sessions there are, and would miss this one.
func (r *AuthTokenRepo) CreateSessionIf(ctx context.Context, s *UserSession, passwordHash string) error {
	return r.CreateSessionWith(ctx, s, passwordHash, nil)
}

// ErrGiverEnded says that the session that gives a sign-in (UserSession.GivenBy)
// has been revoked.
var ErrGiverEnded = errors.New("storage: the session that gave the sign-in has ended")

// CreateSessionWith is CreateSessionIf for a user who has signed in with a
// passkey, unless with is nil. Its errors are those of PasskeyRepo.Use too, and
// ErrGiverEnded.
func (r *AuthTokenRepo) CreateSessionWith(ctx context.Context, s *UserSession, passwordHash string, with *PasskeyUse) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	same, err := txCount(ctx, tx, `SELECT COUNT(*) FROM users WHERE id = ? AND password_hash = ?`, s.UserID, passwordHash)
	if err != nil {
		return err
	}
	if same == 0 {
		return ErrPasswordChanged
	}
	if s.GivenBy != "" {
		// Its row is held until the end, so that who ends it sees s.
		live, err := execCount(ctx, tx, `UPDATE auth_tokens SET revoked_at = NULL WHERE token_id = ? AND revoked_at IS NULL`, s.GivenBy)
		if err != nil {
			return err
		}
		if live == 0 {
			return ErrGiverEnded
		}
	}
	if err := insertSession(ctx, tx, s); err != nil {
		return err
	}
	if with != nil {
		if err := usePasskey(ctx, tx, with); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO passkey_sessions (token_id, passkey_id) VALUES (?, ?)`, s.TokenID, with.Passkey.ID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func insertSession(ctx context.Context, db execer, s *UserSession) error {
	if err := validateSession(s); err != nil {
		return err
	}
	_, err := db.ExecContext(ctx, `
		INSERT INTO auth_tokens (
			token_id, kind, secret_hash, user_id,
			name, description, user_agent,
			created_at, expires_at, idle_expires_at
		) VALUES (?, 'user_session', ?, ?, ?, ?, ?, ?, ?, ?)`,
		s.TokenID,
		s.SecretHash,
		s.UserID,
		nullableString(s.Name), nullableString(s.GivenBy), nullableString(s.UserAgent),
		s.CreatedAt.UTC(),
		s.ExpiresAt.UTC(),
		s.IdleExpiresAt.UTC(),
	)
	return err
}

func validateSession(s *UserSession) error {
	switch {
	case s == nil:
		return errors.New("storage: UserSession is nil")
	case s.TokenID == "":
		return errors.New("storage: UserSession.TokenID empty")
	case s.UserID == "":
		return errors.New("storage: UserSession.UserID empty")
	case len(s.SecretHash) == 0:
		return errors.New("storage: UserSession.SecretHash empty")
	case s.CreatedAt.IsZero():
		return errors.New("storage: UserSession.CreatedAt unset")
	case s.ExpiresAt.IsZero():
		return errors.New("storage: UserSession.ExpiresAt unset")
	case s.IdleExpiresAt.IsZero():
		return errors.New("storage: UserSession.IdleExpiresAt unset")
	}
	return nil
}

// GetSession fetches a single user_session by id. ErrNotFound for
// missing rows; the kind filter rejects rows of any other kind so the
// typed accessor never silently leaks a non-session row.
func (r *AuthTokenRepo) GetSession(ctx context.Context, tokenID string) (*UserSession, error) {
	row := r.db.QueryRowContext(ctx, baseSelect+` WHERE token_id = ? AND kind = 'user_session'`, tokenID)
	rec, err := scanAuthTokenRow(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return rowToSession(rec), nil
}

// ListSessionsForUser returns active (non-revoked) sessions a user
// holds, newest first. Drives the "Active sessions" UI in account
// settings — revoked rows would only confuse a user looking at their
// live device list.
func (r *AuthTokenRepo) ListSessionsForUser(ctx context.Context, userID string) ([]*UserSession, error) {
	rows, err := r.db.QueryContext(ctx, baseSelect+`
		WHERE kind = 'user_session' AND user_id = ? AND revoked_at IS NULL
		ORDER BY created_at DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []*UserSession
	for rows.Next() {
		rec, err := scanAuthTokenRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, rowToSession(rec))
	}
	return out, rows.Err()
}

// RevokeAllSessionsForUser ends all sessions of a user and returns how many.
// Other tokens of the user stay valid. byUser is empty for a command on the server.
func (r *AuthTokenRepo) RevokeAllSessionsForUser(ctx context.Context, userID, byUser, reason string, at time.Time) (int, error) {
	return endSessionsOf(ctx, r.db, userID, byUser, reason, at)
}

func endSessionsOf(ctx context.Context, db execer, userID, byUser, reason string, at time.Time) (int, error) {
	ended := 0
	// Again for a sign-in that one of them gave while the first waited for its row
	// (CreateSessionWith): a statement does not see what is committed after it began.
	for range 2 {
		res, err := db.ExecContext(ctx, `
			UPDATE auth_tokens
			   SET revoked_at = ?, revoked_by_user = ?, revoked_reason = ?
			 WHERE kind = 'user_session'
			   AND user_id = ?
			   AND revoked_at IS NULL`,
			at.UTC(), nullableString(byUser), nullableString(reason), userID)
		if err != nil {
			return ended, err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return ended, err
		}
		ended += int(n)
	}
	return ended, nil
}

// RevokeAllSessions ends the sessions of everybody. Personal access tokens stay
// valid.
func (r *AuthTokenRepo) RevokeAllSessions(ctx context.Context, reason string, at time.Time) error {
	_, err := r.db.ExecContext(ctx, `
		UPDATE auth_tokens SET revoked_at = ?, revoked_reason = ?
		 WHERE kind = 'user_session' AND revoked_at IS NULL`, at.UTC(), reason)
	return err
}

// RevokeAllPATsForUser revokes every live personal access token of a
// user in one statement and returns their ids, for cache invalidation.
// Called by an admin password reset, and by a password change that
// asks for it. The links that the user made end too, for people and for
// displays: whoever had the account could come back with one.
func (r *AuthTokenRepo) RevokeAllPATsForUser(ctx context.Context, userID, byUser, reason string, at time.Time) ([]string, error) {
	for _, q := range []string{`DELETE FROM account_links WHERE made_by = ?`, `DELETE FROM displays WHERE made_by = ?`} {
		if _, err := r.db.ExecContext(ctx, q, userID); err != nil {
			return nil, err
		}
	}
	rows, err := r.db.QueryContext(ctx, `
		UPDATE auth_tokens
		   SET revoked_at = ?, revoked_by_user = ?, revoked_reason = ?
		 WHERE kind = 'pat'
		   AND user_id = ?
		   AND revoked_at IS NULL
		RETURNING token_id`,
		at.UTC(), byUser, nullableString(reason), userID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	ids := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// Verify looks a token up; the API does so on every authenticated request. The
// query asks for id and kind together, so a token of one kind can never pass
// as another. The reason goes to the logs: "success", "unknown",
// "invalid_secret", "expired", "idle_expired" (sessions only) or "revoked".
func (r *AuthTokenRepo) Verify(ctx context.Context, tokenID string, secret []byte, expectedKind optoken.Kind, now time.Time) (*optoken.Verified, string, error) {
	row := r.db.QueryRowContext(ctx, baseSelect+` WHERE token_id = ? AND kind = ?`, tokenID, string(expectedKind))
	rec, err := scanAuthTokenRow(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, "unknown", nil
	}
	if err != nil {
		return nil, "", err
	}
	// Order: secret check first to keep timing equivalent across
	// success and the "row exists but wrong secret" path. Other checks
	// (revoked, expired) are fine to run after — they don't reveal
	// per-token timing.
	verified := rowToVerified(rec)
	if _, _, ok := verified.Match(secret, now); !ok {
		return nil, "invalid_secret", nil
	}
	if rec.revokedAt.Valid {
		return nil, "revoked", nil
	}
	if !rec.expiresAt.After(now) {
		return nil, "expired", nil
	}
	if expectedKind == optoken.KindUserSession {
		if !rec.idleExpiresAt.Valid || !rec.idleExpiresAt.Time.After(now) {
			return nil, "idle_expired", nil
		}
	}
	return verified, "success", nil
}

// Revoke marks a token revoked. Idempotent: re-revoking a revoked
// token is a no-op (no error, original revoked metadata preserved).
// Returns ErrNotFound if no row matches the id at all.
func (r *AuthTokenRepo) Revoke(ctx context.Context, tokenID, byUser, reason string, at time.Time) error {
	res, err := r.db.ExecContext(ctx, `
		UPDATE auth_tokens
		   SET revoked_at = ?, revoked_by_user = ?, revoked_reason = ?
		 WHERE token_id = ? AND revoked_at IS NULL`,
		at.UTC(), byUser, nullableString(reason), tokenID)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		// Either the row doesn't exist or it was already revoked. The
		// existence check distinguishes 404 from "already revoked".
		var exists int
		err := r.db.QueryRowContext(ctx,
			`SELECT 1 FROM auth_tokens WHERE token_id = ? LIMIT 1`, tokenID).Scan(&exists)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		// Row exists and was already revoked — caller treats as success.
	}
	return nil
}

// TouchLastUsed records the latest authenticated use of a token. Best
// effort — callers run this asynchronously off the request hot path.
// idleExpiresAt is honored only for user_session rows (the CHECK
// constraint already enforces it must stay NULL for other kinds);
// pass nil for non-session touches. An empty ua keeps the one there is. Two
// uses may arrive here in the wrong order: the later one stays.
func (r *AuthTokenRepo) TouchLastUsed(ctx context.Context, tokenID, ip, ua string, idleExpiresAt *time.Time, at time.Time) error {
	if idleExpiresAt != nil {
		_, err := r.db.ExecContext(ctx, `
			UPDATE auth_tokens
			   SET last_used_at = ?, last_used_ip = ?, user_agent = COALESCE(?, user_agent), idle_expires_at = ?
			 WHERE token_id = ? AND (last_used_at IS NULL OR last_used_at <= ?)`,
			at.UTC(), nullableString(ip), nullableString(ua), idleExpiresAt.UTC(), tokenID, at.UTC())
		return err
	}
	_, err := r.db.ExecContext(ctx, `
		UPDATE auth_tokens
		   SET last_used_at = ?, last_used_ip = ?, user_agent = COALESCE(?, user_agent)
		 WHERE token_id = ? AND (last_used_at IS NULL OR last_used_at <= ?)`,
		at.UTC(), nullableString(ip), nullableString(ua), tokenID, at.UTC())
	return err
}

// KeepSignedIn moves the idle end of a session that is in use to idle, at most
// once in ten minutes. It wakes none that was revoked or has ended.
func (r *AuthTokenRepo) KeepSignedIn(ctx context.Context, tokenID string, idle, at time.Time) error {
	_, err := r.db.ExecContext(ctx, `
		UPDATE auth_tokens SET idle_expires_at = ?, last_used_at = ?
		 WHERE token_id = ? AND kind = 'user_session' AND revoked_at IS NULL
		   AND expires_at > ? AND idle_expires_at > ? AND idle_expires_at < ?`,
		idle.UTC(), at.UTC(), tokenID, at.UTC(), at.UTC(), idle.Add(-10*time.Minute).UTC())
	return err
}

// SetMCPClient records the AI client that connected with a personal
// access token. With onlyFirst it is kept only while the token has none:
// for a name that is a guess.
func (r *AuthTokenRepo) SetMCPClient(ctx context.Context, tokenID, client string, onlyFirst bool) error {
	q := `
		UPDATE auth_tokens SET mcp_client = ?
		 WHERE token_id = ? AND kind = 'pat' AND COALESCE(mcp_client, '') <> ?`
	other := client
	if onlyFirst {
		q = `
		UPDATE auth_tokens SET mcp_client = ?
		 WHERE token_id = ? AND kind = 'pat' AND COALESCE(mcp_client, '') = ?`
		other = ""
	}
	_, err := r.db.ExecContext(ctx, q, client, tokenID, other)
	return err
}

// baseSelect is shared by Get / Verify / List paths so column order
// stays in lockstep across queries — scanAuthTokenRow assumes this
// exact ordering.
// The projects of a token come with its row: read after it, a token that is
// changed in between would have its old permissions in its new projects.
const baseSelect = `
	SELECT token_id, kind, secret_hash, user_id,
	       name, description,
	       created_at, expires_at,
	       last_used_at, last_used_ip, user_agent,
	       revoked_at, revoked_by_user, revoked_reason,
	       project_id, role, scopes,
	       idle_expires_at, mcp_client, all_projects, addresses,
	       old_secret_hash, old_secret_until, old_secret_used_at,
	       (SELECT string_agg(project_id, ' ') FROM token_projects WHERE token_projects.token_id = auth_tokens.token_id)
	  FROM auth_tokens`

// authTokenRow is the unified internal row. Typed views (UserSession
// today, future scoped tokens tomorrow) are built from it. Private —
// the layer above this (api) deals only with typed views.
type authTokenRow struct {
	tokenID                       string
	kind                          string
	secretHash                    []byte
	userID                        string
	name                          sql.NullString
	description                   sql.NullString
	createdAt                     time.Time
	expiresAt                     time.Time
	lastUsedAt                    sql.NullTime
	lastUsedIP                    sql.NullString
	userAgent                     sql.NullString
	revokedAt                     sql.NullTime
	revokedByUser                 sql.NullString
	revokedReason                 sql.NullString
	projectID, roleStr, scopesStr sql.NullString
	idleExpiresAt                 sql.NullTime
	mcpClient                     sql.NullString
	allProjects                   bool
	addresses                     string
	oldHash                       string // hex
	oldUntil, oldUsedAt           int64  // milliseconds
	projects                      sql.NullString
}

func scanAuthTokenRow(s rowScanner) (*authTokenRow, error) {
	var r authTokenRow
	err := s.Scan(
		&r.tokenID, &r.kind, &r.secretHash, &r.userID,
		&r.name, &r.description,
		&r.createdAt, &r.expiresAt,
		&r.lastUsedAt, &r.lastUsedIP, &r.userAgent,
		&r.revokedAt, &r.revokedByUser, &r.revokedReason,
		&r.projectID, &r.roleStr, &r.scopesStr,
		&r.idleExpiresAt, &r.mcpClient, &r.allProjects, &r.addresses,
		&r.oldHash, &r.oldUntil, &r.oldUsedAt, &r.projects,
	)
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// projectIDs are the projects of a limited token, in order.
func (r *authTokenRow) projectIDs() []string {
	ids := optoken.ParseList(r.projects.String)
	slices.Sort(ids)
	return ids
}

// oldSecret is the secret before the current one. A hash that cannot be read
// matches nothing, but the token has had another secret.
func (r *authTokenRow) oldSecret() optoken.OldSecret {
	if r.oldHash == "" {
		return optoken.OldSecret{}
	}
	hash, err := hex.DecodeString(r.oldHash)
	if err != nil {
		hash = []byte(r.oldHash)
	}
	return optoken.OldSecret{Hash: hash, Until: time.UnixMilli(r.oldUntil).UTC()}
}

func rowToPAT(r *authTokenRow) *PAT {
	p := &PAT{
		TokenID:       r.tokenID,
		SecretHash:    r.secretHash,
		UserID:        r.userID,
		Name:          r.name.String,
		Description:   r.description.String,
		Scopes:        optoken.ParseList(r.scopesStr.String),
		Projects:      TokenProjects{All: r.allProjects, IDs: r.projectIDs()},
		Addresses:     optoken.ParseList(r.addresses),
		Old:           r.oldSecret(),
		CreatedAt:     r.createdAt,
		ExpiresAt:     r.expiresAt,
		LastUsedIP:    r.lastUsedIP.String,
		UserAgent:     r.userAgent.String,
		Revoked:       r.revokedAt.Valid,
		RevokedByUser: r.revokedByUser.String,
		RevokedReason: r.revokedReason.String,
	}
	if r.oldUsedAt > 0 {
		p.OldUsedAt = time.UnixMilli(r.oldUsedAt).UTC()
	}
	if r.mcpClient.Valid {
		p.MCPClient = &r.mcpClient.String
	}
	if r.lastUsedAt.Valid {
		t := r.lastUsedAt.Time
		p.LastUsedAt = &t
	}
	if r.revokedAt.Valid {
		t := r.revokedAt.Time
		p.RevokedAt = &t
	}
	return p
}

func rowToSession(r *authTokenRow) *UserSession {
	s := &UserSession{
		TokenID:       r.tokenID,
		SecretHash:    r.secretHash,
		UserID:        r.userID,
		Name:          r.name.String,
		GivenBy:       r.description.String,
		UserAgent:     r.userAgent.String,
		CreatedAt:     r.createdAt,
		ExpiresAt:     r.expiresAt,
		LastUsedIP:    r.lastUsedIP.String,
		Revoked:       r.revokedAt.Valid,
		RevokedByUser: r.revokedByUser.String,
		RevokedReason: r.revokedReason.String,
	}
	if r.idleExpiresAt.Valid {
		s.IdleExpiresAt = r.idleExpiresAt.Time
	}
	if r.lastUsedAt.Valid {
		t := r.lastUsedAt.Time
		s.LastUsedAt = &t
	}
	if r.revokedAt.Valid {
		t := r.revokedAt.Time
		s.RevokedAt = &t
	}
	return s
}

// rowToVerified projects an authTokenRow into the cache-ready
// optoken.Verified shape. The verifier in api uses the result both as
// a Principal source and as a cache value.
func rowToVerified(r *authTokenRow) *optoken.Verified {
	v := &optoken.Verified{
		TokenID:     r.tokenID,
		Kind:        optoken.Kind(r.kind),
		Hash:        r.secretHash,
		Old:         r.oldSecret(),
		UserID:      r.userID,
		Role:        user.Role(r.roleStr.String),
		Scopes:      optoken.ParseList(r.scopesStr.String),
		ProjectID:   r.projectID.String,
		ExpiresAt:   r.expiresAt,
		AllProjects: r.allProjects,
		Addresses:   optoken.ParseList(r.addresses),
		ProjectIDs:  r.projectIDs(),
	}
	if r.idleExpiresAt.Valid {
		v.IdleExpiresAt = r.idleExpiresAt.Time
	}
	return v
}
