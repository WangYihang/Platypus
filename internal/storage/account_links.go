package storage

import (
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"github.com/WangYihang/Platypus/internal/user"
)

// MaxAccountLinks is how many links may be open on a server.
const MaxAccountLinks = 200

// ErrTooManyAccountLinks refuses one more.
var ErrTooManyAccountLinks = errors.New("storage: too many open links")

// ErrSignedOut refuses a link of a caller whose session or token has ended.
var ErrSignedOut = errors.New("storage: the session or token has ended")

// AccountLink is a row of account_links: an invitation, or with UserID a link
// that sets the password of that user.
type AccountLink struct {
	ID         string
	SecretHash []byte
	UserID     string
	// Recipient is whom an invitation is for, as its maker wrote it.
	Recipient string
	Role      string
	Projects  []LinkProject
	MadeBy    string
	// TokenID is the access token that the maker used, if any.
	TokenID string
	// Confirmed: the maker gave password and code, as the user is an administrator.
	Confirmed bool
	CreatedAt time.Time
	ExpiresAt time.Time
}

// LinkProject is a role in a project that an invitation gives.
type LinkProject struct {
	ProjectID string `json:"project_id"`
	Role      string `json:"role"`
	// EndsAt is when the membership will end, not the link; zero for never.
	EndsAt time.Time `json:"ends_at,omitzero"`
}

// AccountLinkRepo stores links. Only the one who has the secret can use them.
type AccountLinkRepo struct{ db *sql.DB }

func (db *DB) AccountLinks() *AccountLinkRepo { return &AccountLinkRepo{db: db.DB} }

// Create stores l, in place of an open one for the same user. check may refuse
// the role that it gives, or that its user has. with is the session or token of
// the maker: once a reset has ended it, no link may follow those it deletes.
func (r *AccountLinkRepo) Create(ctx context.Context, l *AccountLink, with string, check RoleCheck) error {
	projects, err := json.Marshal(l.Projects)
	if err != nil {
		return err
	}
	return r.write(ctx, func(tx *sql.Tx) error {
		if err := holdToken(ctx, tx, with); err != nil {
			return err
		}
		if l.UserID != "" {
			err = check.ofUser(ctx, tx, l.UserID)
		} else {
			err = check.of(ctx, tx, l.Role)
		}
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM account_links WHERE expires_at <= ? OR user_id = ?`, l.CreatedAt.UnixMilli(), l.UserID); err != nil {
			return err
		}
		open, err := txCount(ctx, tx, `SELECT COUNT(*) FROM account_links`)
		if err != nil {
			return err
		}
		if open >= MaxAccountLinks {
			return ErrTooManyAccountLinks
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO account_links (`+accountLinkCols+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			l.ID, hex.EncodeToString(l.SecretHash), nullableString(l.UserID), l.Recipient, l.Role, string(projects),
			l.MadeBy, l.TokenID, boolToInt(l.Confirmed), l.CreatedAt.UnixMilli(), l.ExpiresAt.UnixMilli())
		return err
	})
}

// holdToken refuses a session or token that has ended, and lets nobody end it
// before the transaction is over. The update changes nothing, but on PostgreSQL
// a reset at the same time waits for the row.
func holdToken(ctx context.Context, tx *sql.Tx, id string) error {
	live, err := execCount(ctx, tx, `UPDATE auth_tokens SET revoked_at = revoked_at WHERE token_id = ? AND revoked_at IS NULL`, id)
	if err == nil && live == 0 {
		return ErrSignedOut
	}
	return err
}

// UseInvitation ends the link and creates u with the memberships, or does
// neither. ErrNotFound when the link is no longer there.
func (r *AccountLinkRepo) UseInvitation(ctx context.Context, l *AccountLink, now time.Time, u *user.User, check RoleCheck, memberships ...Membership) error {
	return r.use(ctx, l, now, func(tx *sql.Tx) error {
		if err := createUser(ctx, tx, u, check, memberships); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE users SET invited_by = ? WHERE id = ?`, l.MadeBy, u.ID)
		return err
	})
}

// UseForPassword ends the link and sets the password of its user, or does
// neither. ErrNotFound when the link is no longer there.
func (r *AccountLinkRepo) UseForPassword(ctx context.Context, l *AccountLink, now time.Time, hash string, check RoleCheck) error {
	return r.use(ctx, l, now, func(tx *sql.Tx) error { return setPassword(ctx, tx, l.UserID, hash, check) })
}

// use deletes the row first: of two uses at the same time, one finds none.
func (r *AccountLinkRepo) use(ctx context.Context, l *AccountLink, now time.Time, then func(*sql.Tx) error) error {
	return r.write(ctx, func(tx *sql.Tx) error {
		n, err := execCount(ctx, tx, `DELETE FROM account_links WHERE id = ? AND secret_hash = ? AND expires_at > ?`,
			l.ID, hex.EncodeToString(l.SecretHash), now.UnixMilli())
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrNotFound
		}
		return then(tx)
	})
}

func (r *AccountLinkRepo) write(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// Get is an open link, or ErrNotFound.
func (r *AccountLinkRepo) Get(ctx context.Context, id string, now time.Time) (*AccountLink, error) {
	l, err := scanAccountLink(r.db.QueryRowContext(ctx,
		`SELECT `+accountLinkCols+` FROM account_links WHERE id = ? AND expires_at > ?`, id, now.UnixMilli()))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return l, err
}

// List has the open links, the newest first.
func (r *AccountLinkRepo) List(ctx context.Context, now time.Time) ([]*AccountLink, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT `+accountLinkCols+` FROM account_links WHERE expires_at > ? ORDER BY created_at DESC, id`, now.UnixMilli())
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []*AccountLink
	for rows.Next() {
		l, err := scanAccountLink(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// Delete takes a link back. ErrNotFound when there is none.
func (r *AccountLinkRepo) Delete(ctx context.Context, id string) error {
	res, err := r.db.ExecContext(ctx, `DELETE FROM account_links WHERE id = ?`, id)
	if err != nil {
		return err
	}
	return expectOneRow(res)
}

// DeleteAll ends every link in the SQLite database of a backup. An older one
// has no such table.
func (r *AccountLinkRepo) DeleteAll(ctx context.Context) error {
	var exists bool
	err := r.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM sqlite_master WHERE type = 'table' AND name = 'account_links')`).Scan(&exists)
	if err != nil || !exists {
		return err
	}
	_, err = r.db.ExecContext(ctx, `DELETE FROM account_links`)
	return err
}

const accountLinkCols = `id, secret_hash, user_id, recipient, role, projects, made_by, token_id, confirmed, created_at, expires_at`

func scanAccountLink(s rowScanner) (*AccountLink, error) {
	var (
		l                AccountLink
		userID           sql.NullString
		hash, projects   string
		confirmed        int
		created, expires int64
	)
	if err := s.Scan(&l.ID, &hash, &userID, &l.Recipient, &l.Role, &projects, &l.MadeBy, &l.TokenID, &confirmed, &created, &expires); err != nil {
		return nil, err
	}
	l.UserID, l.Confirmed = userID.String, confirmed != 0
	l.CreatedAt, l.ExpiresAt = time.UnixMilli(created).UTC(), time.UnixMilli(expires).UTC()
	var err error
	if l.SecretHash, err = hex.DecodeString(hash); err != nil {
		return nil, err
	}
	return &l, json.Unmarshal([]byte(projects), &l.Projects)
}
