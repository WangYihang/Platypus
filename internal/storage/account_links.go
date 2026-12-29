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
	// RemovePasskeys goes with a new password.
	RemovePasskeys bool
	CreatedAt      time.Time
	ExpiresAt      time.Time
}

// LinkProject is a role in a project that an invitation gives.
type LinkProject struct {
	ProjectID string `json:"project_id"`
	Role      string `json:"role"`
	// EndsAt is when the membership will end, not the link; zero for never.
	EndsAt time.Time `json:"ends_at,omitzero"`
	// Hosts are the tags of the hosts that the member will see, none for all.
	Hosts HostLimit `json:"host_tags,omitempty"`
}

// AccountLinkRepo stores links. Only the one who has the secret can use them.
type AccountLinkRepo struct{ db *Pool }

func (db *DB) AccountLinks() *AccountLinkRepo { return &AccountLinkRepo{db: db.Pool} }

// Create stores l, in place of an open one for the same user. check may refuse
// the role that it gives, or that its user has.
func (r *AccountLinkRepo) Create(ctx context.Context, l *AccountLink, check RoleCheck) error {
	projects, err := json.Marshal(l.Projects)
	if err != nil {
		return err
	}
	return r.write(ctx, func(tx *sql.Tx) error {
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
		_, err = tx.ExecContext(ctx, `INSERT INTO account_links (`+accountLinkCols+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			l.ID, hex.EncodeToString(l.SecretHash), nullableString(l.UserID), l.Recipient, l.Role, string(projects),
			l.MadeBy, l.TokenID, boolToInt(l.Confirmed), l.CreatedAt.UnixMilli(), l.ExpiresAt.UnixMilli(), boolToInt(l.RemovePasskeys))
		return err
	})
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

// UseForPassword ends the link and does p, or does neither. ErrNotFound when the
// link is no longer there.
func (r *AccountLinkRepo) UseForPassword(ctx context.Context, l *AccountLink, now time.Time, p PasswordReset, check RoleCheck) (done ResetDone, err error) {
	err = r.use(ctx, l, now, func(tx *sql.Tx) error {
		done, err = resetPassword(ctx, tx, p, check)
		return err
	})
	return done, err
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
	tx, err := checkedTx(ctx, r.db)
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
	return deleteAllFrom(ctx, r.db, "account_links")
}

const accountLinkCols = `id, secret_hash, user_id, recipient, role, projects, made_by, token_id, confirmed, created_at, expires_at, remove_passkeys`

func scanAccountLink(s rowScanner) (*AccountLink, error) {
	var (
		l                AccountLink
		userID           sql.NullString
		hash, projects   string
		confirmed        int
		passkeys         int
		created, expires int64
	)
	if err := s.Scan(&l.ID, &hash, &userID, &l.Recipient, &l.Role, &projects, &l.MadeBy, &l.TokenID, &confirmed, &created, &expires, &passkeys); err != nil {
		return nil, err
	}
	l.UserID, l.Confirmed, l.RemovePasskeys = userID.String, confirmed != 0, passkeys != 0
	l.CreatedAt, l.ExpiresAt = time.UnixMilli(created).UTC(), time.UnixMilli(expires).UTC()
	var err error
	if l.SecretHash, err = hex.DecodeString(hash); err != nil {
		return nil, err
	}
	return &l, json.Unmarshal([]byte(projects), &l.Projects)
}
