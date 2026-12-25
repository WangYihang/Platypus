package storage

import (
	"context"
	"database/sql"
	"time"

	"github.com/WangYihang/Platypus/internal/user"
)

// A membership may have an end. Every query of project_members has stillMember,
// so that the access is over at that moment, whether or not the row is gone.

// FormatMemberEnds: a membership may end. An older server would ignore the end.
const FormatMemberEnds = "member-ends"

// stillMember is the condition on a row m of project_members; its argument is
// endsNow().
const stillMember = `(m.ends_at = 0 OR m.ends_at > ?)`

func endsNow() int64 { return time.Now().UnixMilli() }

// endMillis and endTime store an end; the zero time is 0, for never.
func endMillis(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}

func endTime(ms int64) time.Time {
	if ms == 0 {
		return time.Time{}
	}
	return time.UnixMilli(ms).UTC()
}

// EndedMember is a membership that DeleteEnded removed.
type EndedMember struct {
	UserID string
	Membership
}

// DeleteEnded removes the memberships that have ended. Each is returned once,
// also when two servers do this at the same time.
func (r *ProjectRepo) DeleteEnded(ctx context.Context) ([]EndedMember, error) {
	tx, err := checkedTx(ctx, r.db)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	out, err := deleteEnded(ctx, tx)
	if err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, nil
	}
	if err := endDisplays(ctx, tx); err != nil {
		return nil, err
	}
	return out, tx.Commit()
}

func deleteEnded(ctx context.Context, tx *sql.Tx) ([]EndedMember, error) {
	rows, err := tx.QueryContext(ctx,
		`DELETE FROM project_members WHERE ends_at <> 0 AND ends_at <= ? RETURNING user_id, project_id, role, ends_at`, endsNow())
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []EndedMember
	for rows.Next() {
		var (
			m    EndedMember
			ends int64
		)
		if err := rows.Scan(&m.UserID, &m.ProjectID, &m.Role, &ends); err != nil {
			return nil, err
		}
		m.EndsAt = endTime(ends)
		out = append(out, m)
	}
	return out, rows.Err()
}

// HasLastingAdmin reports whether a member without an end holds adminPerm in
// the project. Once true it stays true: see keepAdmin.
func (r *ProjectRepo) HasLastingAdmin(ctx context.Context, projectID, adminPerm string) (bool, error) {
	var n int
	err := r.db.QueryRowContext(ctx, lastingAdmins, projectID, adminPerm).Scan(&n)
	return n > 0, err
}

// Member is userID's membership of the project, or ErrNotFound.
func (r *ProjectRepo) Member(ctx context.Context, projectID, userID string) (*Membership, error) {
	return memberOf(ctx, r.db, projectID, userID)
}

func memberOf(ctx context.Context, db queryer, projectID, userID string) (*Membership, error) {
	all, err := membershipsOf(ctx, db, userID, projectID)
	if err != nil {
		return nil, err
	}
	if len(all) == 0 {
		return nil, ErrNotFound
	}
	return &all[0], nil
}

// MembershipsOf are the projects userID is a member of.
func (r *ProjectRepo) MembershipsOf(ctx context.Context, userID string) ([]Membership, error) {
	return membershipsOf(ctx, r.db, userID, "")
}

func membershipsOf(ctx context.Context, db queryer, userID, projectID string) ([]Membership, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT m.project_id, m.role, m.ends_at, m.host_tags FROM project_members m
		 WHERE m.user_id = ? AND (? = '' OR m.project_id = ?) AND `+stillMember,
		userID, projectID, projectID, endsNow())
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []Membership
	for rows.Next() {
		var (
			m    Membership
			ends int64
			tags string
		)
		if err := rows.Scan(&m.ProjectID, &m.Role, &ends, &tags); err != nil {
			return nil, err
		}
		m.EndsAt, m.Hosts = endTime(ends), hostLimit(tags)
		out = append(out, m)
	}
	return out, rows.Err()
}

// MemberRole is the role of Member.
func (r *ProjectRepo) MemberRole(ctx context.Context, projectID, userID string) (user.Role, error) {
	m, err := r.Member(ctx, projectID, userID)
	if err != nil {
		return "", err
	}
	return m.Role, nil
}
