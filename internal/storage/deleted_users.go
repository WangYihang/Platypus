package storage

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"regexp"
	"time"

	"github.com/WangYihang/Platypus/internal/user"
)

// A person who is deleted keeps their row, as the history refers to it, and
// loses everything else (docs/design/deleted-people.md). Only Names, FindByName
// and the queries of the history still read the row.

// living is the condition on users for those who were not deleted.
const living = `deleted_at = 0`

// deletedMark ends the name of a deleted person. The web UI reads it in
// lib/personName.ts.
var deletedMark = regexp.MustCompile(`(?i) \(deleted [0-9a-f]{8}\)$`)

// deletedName is name with the mark, which makes it another one each time: the
// name itself is free, and may be deleted again.
func deletedName(name string) string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return name + " (deleted " + hex.EncodeToString(b) + ")"
}

// IsDeletedName reports whether name looks like that of a deleted person.
func IsDeletedName(name string) bool { return deletedMark.MatchString(name) }

// ofPerson are the rows that go with a person: what they get in with, may do or
// have open, and the invitations that they made.
var ofPerson = [][2]string{
	{"account_links", "user_id"}, {"account_links", "made_by"}, {"auth_tokens", "user_id"}, {"displays", "made_by"},
	{"host_work", "user_id"}, {"project_members", "user_id"}, {"tunnels", "user_id"},
	{"user_passkeys", "user_id"}, {"user_recovery_codes", "user_id"}, {"user_totp", "user_id"},
}

// deletePerson ends every access of the user and marks their name. ErrNotFound
// when there is no such person; the system user is none.
func deletePerson(ctx context.Context, tx *sql.Tx, id string) error {
	var name string
	err := tx.QueryRowContext(ctx, `SELECT username FROM users WHERE id = ? AND id != ? AND `+living, id, SystemUserID).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	for _, r := range ofPerson {
		if _, err := tx.ExecContext(ctx, `DELETE FROM `+r[0]+` WHERE `+r[1]+` = ?`, id); err != nil { //nolint:gosec // G202: the names are those above
			return err
		}
	}
	// With another role, the one they had can be deleted.
	_, err = tx.ExecContext(ctx, `UPDATE users SET username = ?, password_hash = '', role = ?, invited_by = '', deleted_at = ? WHERE id = ?`,
		deletedName(name), string(user.RoleViewer), time.Now().UnixMilli(), id)
	return err
}

// mustLive is ErrNotFound for a user who was deleted: the foreign keys still
// find the row.
func mustLive(ctx context.Context, tx *sql.Tx, id string) error {
	n, err := txCount(ctx, tx, `SELECT COUNT(*) FROM users WHERE id = ? AND `+living, id)
	if err == nil && n == 0 {
		return ErrNotFound
	}
	return err
}

// FindByName is the id of the user with this name, also of a deleted one by the
// whole name with the mark, or ErrNotFound.
func (r *UserRepo) FindByName(ctx context.Context, name string) (id string, err error) {
	err = r.db.QueryRowContext(ctx, `SELECT id FROM users WHERE username = ?`, name).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return id, err
}
