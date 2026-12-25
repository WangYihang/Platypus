package storage

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/WangYihang/Platypus/internal/user"
)

// Project mirrors a row in the projects table. Slug is the url-safe,
// unique identifier surfaced in REST routes (/api/v1/projects/:slug),
// Name is the human-readable label shown in the UI.
type Project struct {
	ID        string
	Name      string
	Slug      string
	CreatedAt time.Time
	CreatedBy string

	// AISummariesEnabled gates the LLM round-trip that summarises a
	// finished terminal recording (internal/recording.Session.Finish).
	// Off by default and only flipped by an explicit call to
	// SetAISummariesEnabled: cast files can contain pasted secrets, so
	// they never leave the deployment without per-project consent.
	AISummariesEnabled bool

	// LogForwardLevel is the minimum level of agent and plugin log
	// lines the project's agents forward to the server: off, error,
	// warn (the default), info or debug.
	LogForwardLevel string
}

func (db *DB) Projects() *ProjectRepo {
	r := &ProjectRepo{db: db.DB}
	if dialectOf(db) == dialectPostgres {
		r.forUpdate = " FOR UPDATE"
	}
	return r
}

// execer runs a statement: *sql.DB, or *sql.Tx inside a transaction.
type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

type ProjectRepo struct {
	db *sql.DB
	// forUpdate locks the rows a SELECT finds. SQLite has one writer anyway.
	forUpdate string
}

func (r *ProjectRepo) Create(ctx context.Context, p *Project) error {
	return insertProject(ctx, r.db, p)
}

// CreateWithCA inserts a project and its CA, both or neither.
func (r *ProjectRepo) CreateWithCA(ctx context.Context, p *Project, ca *ProjectCA) error {
	tx, err := checkedTx(ctx, r.db)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := insertProject(ctx, tx, p); err != nil {
		return err
	}
	if err := insertProjectCA(ctx, tx, ca); err != nil {
		return err
	}
	return tx.Commit()
}

func insertProject(ctx context.Context, db execer, p *Project) error {
	// The database chooses the level, so p gets it from there.
	return db.QueryRowContext(ctx, `
		INSERT INTO projects (id, name, slug, created_at, created_by)
		VALUES (?, ?, ?, ?, ?)
		RETURNING log_forward_level`,
		p.ID, p.Name, p.Slug, p.CreatedAt.UTC(), p.CreatedBy).Scan(&p.LogForwardLevel)
}

func (r *ProjectRepo) GetByID(ctx context.Context, id string) (*Project, error) {
	return r.queryOne(ctx, `
		SELECT id, name, slug, created_at, created_by, ai_summaries_enabled, log_forward_level
		  FROM projects WHERE id = ?`, id)
}

func (r *ProjectRepo) GetBySlug(ctx context.Context, slug string) (*Project, error) {
	return r.queryOne(ctx, `
		SELECT id, name, slug, created_at, created_by, ai_summaries_enabled, log_forward_level
		  FROM projects WHERE slug = ?`, slug)
}

// Slugs returns the slugs of the projects with ids, by id. A project that
// is gone is not in it.
func (r *ProjectRepo) Slugs(ctx context.Context, ids []string) (map[string]string, error) {
	return queryNames(ctx, r.db, `SELECT id, slug FROM projects WHERE id IN `, ids)
}

func (r *ProjectRepo) List(ctx context.Context) ([]*Project, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, name, slug, created_at, created_by, ai_summaries_enabled, log_forward_level
		  FROM projects ORDER BY slug ASC`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := []*Project{}
	for rows.Next() {
		p, err := scanProject(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// ListForUser returns the projects the given user may view. A global
// admin sees every project; anyone else sees only the projects they hold
// a project_members row in.
func (r *ProjectRepo) ListForUser(ctx context.Context, userID string, globalRole user.Role) ([]*Project, error) {
	if globalRole == user.RoleAdmin {
		return r.List(ctx)
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT p.id, p.name, p.slug, p.created_at, p.created_by, p.ai_summaries_enabled, p.log_forward_level
		  FROM projects p
		  JOIN project_members m ON m.project_id = p.id
		 WHERE m.user_id = ? AND `+stillMember+`
		 ORDER BY p.slug ASC`, userID, endsNow())
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := []*Project{}
	for rows.Next() {
		p, err := scanProject(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// DeletedProject is what a deleted project leaves outside the database.
type DeletedProject struct {
	Name, Slug string
	// AgentIDs are the agents of its hosts, whose links are to be closed.
	AgentIDs []string
	// Recordings have only the ID and the FilePath of their casts.
	Recordings []*TerminalRecording
}

// deleteProjectRows remove what the foreign keys to a project do not: they
// have no ON DELETE CASCADE or are missing. The activity log is kept.
var deleteProjectRows = []string{
	`DELETE FROM sessions WHERE project_id = ?`,
	`DELETE FROM install_download_tokens WHERE project_id = ?`, // refer to enrollment_tokens
	`DELETE FROM plugin_install_blocks WHERE agent_id IN (SELECT agent_id FROM hosts WHERE project_id = ?)`,
	`DELETE FROM agent_upgrade_batches WHERE project_id = ?`, // not used since v2.2.0; dropped when no v2.1.0 can run on the database
	`DELETE FROM machine_stats WHERE project_id = ?`,
	`DELETE FROM mesh_link_stats WHERE project_id = ?`,
	`DELETE FROM projects WHERE id = ?`,
	`DELETE FROM host_list_revs WHERE project_id = ?`, // the deletion of its hosts writes one
}

// Delete deletes the project and everything in it but its activity log, or
// returns ErrNotFound.
func (r *ProjectRepo) Delete(ctx context.Context, id string) (*DeletedProject, error) {
	p := &DeletedProject{}
	err := inTx(ctx, r.db, func(tx *sql.Tx) error {
		// The locks make an agent that connects now wait, and then fail.
		err := tx.QueryRowContext(ctx, `SELECT name, slug FROM projects WHERE id = ?`+r.forUpdate, id).Scan(&p.Name, &p.Slug)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if err := r.readDeleted(ctx, tx, id, p); err != nil {
			return err
		}
		for _, q := range deleteProjectRows {
			if _, err := tx.ExecContext(ctx, q, id); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return p, nil
}

func (r *ProjectRepo) readDeleted(ctx context.Context, tx *sql.Tx, id string, p *DeletedProject) error {
	if err := eachRow(ctx, tx, func(rows *sql.Rows) error {
		var agent sql.NullString
		err := rows.Scan(&agent)
		if agent.String != "" {
			p.AgentIDs = append(p.AgentIDs, agent.String)
		}
		return err
	}, `SELECT agent_id FROM hosts WHERE project_id = ? ORDER BY id`+r.forUpdate, id); err != nil {
		return err
	}
	return eachRow(ctx, tx, func(rows *sql.Rows) error {
		rec := &TerminalRecording{ProjectID: id}
		p.Recordings = append(p.Recordings, rec)
		return rows.Scan(&rec.ID, &rec.FilePath)
	}, `SELECT id, file_path FROM terminal_recordings WHERE project_id = ?`, id)
}

func eachRow(ctx context.Context, tx *sql.Tx, scan func(*sql.Rows) error, query string, args ...any) error {
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		if err := scan(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}

// AddMember upserts a project_members row. Re-calling it with a new role
// overwrites the previous role — keeps the HTTP layer idempotent.
func (r *ProjectRepo) AddMember(ctx context.Context, projectID, userID string, role user.Role) error {
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO project_members (project_id, user_id, role)
		VALUES (?, ?, ?)
		ON CONFLICT (project_id, user_id) DO UPDATE SET role = excluded.role`,
		projectID, userID, string(role))
	return err
}

// Membership is a user's role in one project.
type Membership struct {
	ProjectID string
	Role      user.Role
	// EndsAt is when it ends by itself; zero for never.
	EndsAt time.Time
	// Hosts are the tags of the hosts the member sees, nil for all.
	Hosts HostLimit
	// KeepHosts: a change leaves the member the tags they have.
	KeepHosts bool
}

// InsertMember adds a member; a user who is one already is a unique
// violation, but not one whose access has ended. ErrNotFound without the user.
func (r *ProjectRepo) InsertMember(ctx context.Context, userID string, m Membership) error {
	tx, err := checkedTx(ctx, r.db)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM project_members WHERE project_id = ? AND user_id = ? AND ends_at <> 0 AND ends_at <= ?`,
		m.ProjectID, userID, endsNow()); err != nil {
		return err
	}
	if err := endDisplays(ctx, tx); err != nil {
		return err
	}
	if err := mustLive(ctx, tx, userID); err != nil {
		return err
	}
	if err := insertMember(ctx, tx, userID, m); err != nil {
		return err
	}
	return tx.Commit()
}

func insertMember(ctx context.Context, db execer, userID string, m Membership) error {
	_, err := db.ExecContext(ctx,
		`INSERT INTO project_members (project_id, user_id, role, ends_at, host_tags) VALUES (?, ?, ?, ?, ?)`,
		m.ProjectID, userID, string(m.Role), endMillis(m.EndsAt), m.Hosts.column())
	return err
}

// UserProject is a project a user is a member of.
type UserProject struct {
	UserID      string
	ProjectID   string
	ProjectName string
	Role        user.Role
	EndsAt      time.Time // zero for never
	Hosts       HostLimit // nil for all
}

// Memberships are the members of every project, by project name.
func (r *ProjectRepo) Memberships(ctx context.Context) ([]*UserProject, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT m.user_id, p.id, p.name, m.role, m.ends_at, m.host_tags
		  FROM project_members m
		  JOIN projects p ON p.id = m.project_id
		 WHERE `+stillMember+`
		 ORDER BY p.name, p.id`, endsNow())
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []*UserProject
	for rows.Next() {
		var (
			m    UserProject
			ends int64
			tags string
		)
		if err := rows.Scan(&m.UserID, &m.ProjectID, &m.ProjectName, &m.Role, &ends, &tags); err != nil {
			return nil, err
		}
		m.EndsAt, m.Hosts = endTime(ends), hostLimit(tags)
		out = append(out, &m)
	}
	return out, rows.Err()
}

func (r *ProjectRepo) RemoveMember(ctx context.Context, projectID, userID string) error {
	tx, err := checkedTx(ctx, r.db)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx,
		`DELETE FROM project_members WHERE project_id = ? AND user_id = ?`,
		projectID, userID)
	if err != nil {
		return err
	}
	if err := expectOneRow(res); err != nil {
		return err
	}
	if err := endDisplays(ctx, tx); err != nil {
		return err
	}
	return tx.Commit()
}

// IDsUsingRole are the projects with a member whose role is slug.
func (r *ProjectRepo) IDsUsingRole(ctx context.Context, slug string) ([]string, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT DISTINCT m.project_id FROM project_members m WHERE m.role = ? AND `+stillMember, slug, endsNow())
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var pid string
		if err := rows.Scan(&pid); err != nil {
			return nil, err
		}
		out = append(out, pid)
	}
	return out, rows.Err()
}

// ProjectMember is the shape returned by ListMembers.
type ProjectMember struct {
	UserID   string
	Username string
	Role     user.Role
	EndsAt   time.Time // zero for never
	Hosts    HostLimit // nil for all
}

// ListMembers returns every member of a project joined with the user row
// so the UI can render "alice (operator)" without a second lookup.
func (r *ProjectRepo) ListMembers(ctx context.Context, projectID string) ([]*ProjectMember, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT m.user_id, u.username, m.role, m.ends_at, m.host_tags
		  FROM project_members m
		  JOIN users u ON u.id = m.user_id
		 WHERE m.project_id = ? AND `+stillMember+`
		 ORDER BY u.username ASC`, projectID, endsNow())
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := []*ProjectMember{}
	for rows.Next() {
		var (
			m    ProjectMember
			ends int64
			tags string
		)
		if err := rows.Scan(&m.UserID, &m.Username, &m.Role, &ends, &tags); err != nil {
			return nil, err
		}
		m.EndsAt, m.Hosts = endTime(ends), hostLimit(tags)
		out = append(out, &m)
	}
	return out, rows.Err()
}

// SetAISummariesEnabled flips the per-project opt-in for LLM session
// summaries. Row missing → ErrNotFound, so a caller acting on a stale
// project id gets a 404 rather than silently succeeding.
func (r *ProjectRepo) SetAISummariesEnabled(ctx context.Context, projectID string, enabled bool) error {
	v := 0
	if enabled {
		v = 1
	}
	res, err := r.db.ExecContext(ctx,
		"UPDATE projects SET ai_summaries_enabled = ? WHERE id = ?", v, projectID)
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
	return nil
}

// SetLogForwardLevel changes the project's agent log forwarding
// level. The schema constrains the value (off, error, warn, info,
// debug); a missing row is ErrNotFound.
func (r *ProjectRepo) SetLogForwardLevel(ctx context.Context, projectID, level string) error {
	res, err := r.db.ExecContext(ctx,
		"UPDATE projects SET log_forward_level = ? WHERE id = ?", level, projectID)
	if err != nil {
		return err
	}
	return expectOneRow(res)
}

func scanProject(s rowScanner) (*Project, error) {
	// ai_summaries_enabled is stored as INTEGER 0/1 (the migration
	// constrains it to those two values), so scan through an int
	// rather than relying on the driver's bool coercion.
	var (
		p         Project
		aiEnabled int
	)
	err := s.Scan(&p.ID, &p.Name, &p.Slug, &p.CreatedAt, &p.CreatedBy, &aiEnabled, &p.LogForwardLevel)
	if err != nil {
		return nil, err
	}
	p.AISummariesEnabled = aiEnabled != 0
	return &p, nil
}

func (r *ProjectRepo) queryOne(ctx context.Context, q string, args ...any) (*Project, error) {
	p, err := scanProject(r.db.QueryRowContext(ctx, q, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return p, nil
}

// SSHEnabled is the project's switch for ssh; ErrNotFound without the project.
func (r *ProjectRepo) SSHEnabled(ctx context.Context, projectID string) (bool, error) {
	var enabled int
	err := r.db.QueryRowContext(ctx, `SELECT ssh_enabled FROM projects WHERE id = ?`, projectID).Scan(&enabled)
	if errors.Is(err, sql.ErrNoRows) {
		return false, ErrNotFound
	}
	return enabled != 0, err
}

// SetSSHEnabled stores it; ErrNotFound without the project.
func (r *ProjectRepo) SetSSHEnabled(ctx context.Context, projectID string, on bool) error {
	res, err := checkedExec(ctx, r.db, `UPDATE projects SET ssh_enabled = ? WHERE id = ?`, boolToInt(on), projectID)
	if err != nil {
		return err
	}
	return expectOneRow(res)
}
