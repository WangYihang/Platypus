package storage

import (
	"context"
	"database/sql"
	"errors"

	"github.com/WangYihang/Platypus/internal/user"
)

// ErrLastGlobalAdmin refuses a change that would leave the server without
// a global admin: only a global admin can make another one.
var ErrLastGlobalAdmin = errors.New("storage: the server's last global admin")

// keepGlobalAdmin is ErrLastGlobalAdmin when id is the only person whose
// role is admin. Its caller takes that role away in the same write
// transaction, so that two changes at the same time cannot each count on
// the other admin.
func keepGlobalAdmin(ctx context.Context, tx *sql.Tx, id string) error {
	const admins = `SELECT COUNT(*) FROM users WHERE role = ? AND id != ? AND id `
	self, err := txCount(ctx, tx, admins+`= ?`, string(user.RoleAdmin), SystemUserID, id)
	if err != nil || self == 0 {
		return err
	}
	others, err := txCount(ctx, tx, admins+`!= ?`, string(user.RoleAdmin), SystemUserID, id)
	if err != nil {
		return err
	}
	if others == 0 {
		return ErrLastGlobalAdmin
	}
	return nil
}
