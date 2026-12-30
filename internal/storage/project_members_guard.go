package storage

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/WangYihang/Platypus/internal/user"
)

// ErrLastProjectAdmin refuses a change of a member, a user or a role that
// would leave a project without an admin.
var ErrLastProjectAdmin = errors.New("storage: the project's last admin")

// A project's admins are its members whose role holds the admin
// permission the caller names (projects:settings), and whose membership has
// no end and no limit to chosen hosts, with which the permission does not
// count: so none has to be found when one ends. SetMemberKeepAdmin
// and RemoveMemberKeepAdmin check and write in one write transaction,
// which holds the database's write lock on both backends, so two
// concurrent changes cannot each remove "the other" admin.

// SetMemberKeepAdmin adds userID with m, or changes their role and end, unless
// that demotes the project's last admin or gives them an end or a limit
// (ErrLastProjectAdmin).
func (r *ProjectRepo) SetMemberKeepAdmin(ctx context.Context, userID string, m Membership, adminPerm string) error {
	return r.ChangeMember(ctx, userID, m, adminPerm, nil)
}

// MemberRights are what a member may do in a project.
type MemberRights struct {
	Role   *Role
	EndsAt time.Time // zero for never
	Hosts  HostLimit // nil for all
}

// MemberCheck may refuse what a member is about to have. It sees both in the
// transaction of the change; before is nil for somebody who is no member.
type MemberCheck func(before, after *MemberRights) error

func (check MemberCheck) of(ctx context.Context, tx *sql.Tx, userID string, m Membership) error {
	if check == nil {
		return nil
	}
	after, err := memberRights(ctx, tx, m)
	if err != nil {
		return err
	}
	var (
		was  Membership
		ends int64
		tags string
	)
	err = tx.QueryRowContext(ctx, `SELECT m.role, m.ends_at, m.host_tags FROM project_members m
		WHERE m.project_id = ? AND m.user_id = ? AND `+stillMember, m.ProjectID, userID, endsNow()).Scan(&was.Role, &ends, &tags)
	if errors.Is(err, sql.ErrNoRows) {
		return check(nil, after)
	}
	if err != nil {
		return err
	}
	was.EndsAt, was.Hosts = endTime(ends), hostLimit(tags)
	before, err := memberRights(ctx, tx, was)
	if err != nil {
		return err
	}
	if m.KeepHosts {
		after.Hosts = before.Hosts
	}
	return check(before, after)
}

func memberRights(ctx context.Context, tx *sql.Tx, m Membership) (*MemberRights, error) {
	role, err := roleInTx(ctx, tx, string(m.Role))
	return &MemberRights{Role: role, EndsAt: m.EndsAt, Hosts: m.Hosts}, err
}

// ChangeMember is SetMemberKeepAdmin for what check allows.
func (r *ProjectRepo) ChangeMember(ctx context.Context, userID string, m Membership, adminPerm string, check MemberCheck) error {
	var lasting user.Role
	// The last admin has no limit to keep.
	if m.EndsAt.IsZero() && (m.KeepHosts || len(m.Hosts) == 0) {
		lasting = m.Role
	}
	return r.keepAdmin(ctx, m.ProjectID, userID, adminPerm, lasting, func(tx *sql.Tx) error {
		if err := mustLive(ctx, tx, userID); err != nil {
			return err
		}
		if err := check.of(ctx, tx, userID, m); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `
			INSERT INTO project_members (project_id, user_id, role, ends_at, host_tags)
			VALUES (?, ?, ?, ?, ?)
			ON CONFLICT (project_id, user_id) DO UPDATE SET role = excluded.role, ends_at = excluded.ends_at,
				host_tags = CASE WHEN ? = 1 THEN project_members.host_tags ELSE excluded.host_tags END`,
			m.ProjectID, userID, string(m.Role), endMillis(m.EndsAt), m.Hosts.column(), boolInt(m.KeepHosts))
		return err
	})
}

// RemoveMemberKeepAdmin removes userID from projectID unless they are
// its last admin (ErrLastProjectAdmin). ErrNotFound when they are not
// a member.
func (r *ProjectRepo) RemoveMemberKeepAdmin(ctx context.Context, projectID, userID, adminPerm string) error {
	return r.keepAdmin(ctx, projectID, userID, adminPerm, "", func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx,
			`DELETE FROM project_members WHERE project_id = ? AND user_id = ?`, projectID, userID)
		if err != nil {
			return err
		}
		return expectOneRow(res)
	})
}

// keepAdmin runs write in a write transaction unless it would take
// the admin role from projectID's last admin: userID is an admin, no
// other member is, and lasting, the role they then have without an end, is
// not an admin role.
func (r *ProjectRepo) keepAdmin(ctx context.Context, projectID, userID, adminPerm string, lasting user.Role, write func(*sql.Tx) error) error {
	tx, err := checkedTx(ctx, r.db)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	last, err := lastAdmin(ctx, tx, projectID, userID, adminPerm)
	if err != nil {
		return err
	}
	if last {
		staysAdmin, err := txCount(ctx, tx,
			`SELECT COUNT(*) FROM role_permissions WHERE role_slug = ? AND perm_slug = ?`, string(lasting), adminPerm)
		if err != nil {
			return err
		}
		if staysAdmin == 0 {
			return ErrLastProjectAdmin
		}
	}
	// Before it too: a membership that has ended may get a later end.
	if err := endDisplays(ctx, tx); err != nil {
		return err
	}
	if err := write(tx); err != nil {
		return err
	}
	if err := endDisplays(ctx, tx); err != nil {
		return err
	}
	return tx.Commit()
}

const lastingAdmins = `SELECT COUNT(*) FROM project_members m
	JOIN role_permissions rp ON rp.role_slug = m.role
	WHERE m.project_id = ? AND rp.perm_slug = ? AND m.ends_at = 0 AND m.host_tags = ''`

// lastAdmin reports whether userID is projectID's only admin.
func lastAdmin(ctx context.Context, tx *sql.Tx, projectID, userID, adminPerm string) (bool, error) {
	self, err := txCount(ctx, tx, lastingAdmins+` AND m.user_id = ?`, projectID, adminPerm, userID)
	if err != nil || self == 0 {
		return false, err
	}
	others, err := txCount(ctx, tx, lastingAdmins+` AND m.user_id != ?`, projectID, adminPerm, userID)
	return others == 0, err
}

// keepProjectAdmins is ErrLastProjectAdmin when the role holds adminPerm
// and some project has its admins through this role alone. Its caller takes
// adminPerm from the role in the same write transaction.
func keepProjectAdmins(ctx context.Context, tx *sql.Tx, role, adminPerm string) error {
	n, err := txCount(ctx, tx, `
		SELECT COUNT(*) FROM project_members m
		JOIN role_permissions rp ON rp.role_slug = m.role
		WHERE m.role = ? AND rp.perm_slug = ? AND m.ends_at = 0 AND m.host_tags = ''
		  AND NOT EXISTS (
		    SELECT 1 FROM project_members m2
		    JOIN role_permissions rp2 ON rp2.role_slug = m2.role
		    WHERE m2.project_id = m.project_id AND rp2.perm_slug = ? AND m2.role <> ? AND m2.ends_at = 0 AND m2.host_tags = ''
		  )`, role, adminPerm, adminPerm, role)
	if err == nil && n > 0 {
		return ErrLastProjectAdmin
	}
	return err
}

func txCount(ctx context.Context, tx *sql.Tx, q string, args ...any) (int, error) {
	var n int
	err := tx.QueryRowContext(ctx, q, args...).Scan(&n)
	return n, err
}
