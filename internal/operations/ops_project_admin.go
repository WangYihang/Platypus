package operations

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/logfwd"
	"github.com/WangYihang/Platypus/internal/pki"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Creates and deletes projects, reads them, and changes their settings and
// members. Giving a member a role needs every permission of that role, so
// nobody hands out more than they hold.

// SlugPattern matches "prod", "staging-eu", "red_team_2026": no
// slashes, colons or whitespace, so a slug is safe in routes and logs.
var SlugPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,62}$`)

// CreateProjectRequest creates a project.
type CreateProjectRequest struct {
	Name string `json:"name"`
	Slug string `json:"slug"`
}

func (*CreateProjectRequest) scope() Scope { return Scope{Server: true} }

// ProjectRow is one project.
type ProjectRow struct {
	Project *storage.Project
}

// DeleteProjectRequest deletes a project.
type DeleteProjectRequest struct {
	Project string `json:"project"`
}

func (r *DeleteProjectRequest) scope() Scope { return Scope{Server: true, Project: r.Project} }

// SetAISummariesRequest turns a project's AI recording summaries on
// or off.
type SetAISummariesRequest struct {
	Project string `json:"project"`
	Enabled bool   `json:"enabled"`
}

func (r *SetAISummariesRequest) scope() Scope { return Scope{Project: r.Project} }

// SetLogForwardLevelRequest sets the minimum level of the agent and
// plugin log lines a project's agents forward.
type SetLogForwardLevelRequest struct {
	Project string `json:"project"`
	Level   string `json:"level"`
}

func (r *SetLogForwardLevelRequest) scope() Scope { return Scope{Project: r.Project} }

// ProjectMembers are a project's members.
type ProjectMembers struct {
	Members []*storage.ProjectMember
}

// AddMemberRequest adds a member, or changes a member's role. It names
// the user by id, or by exact user name; by name it only adds.
type AddMemberRequest struct {
	Project  string `json:"project"`
	UserID   string `json:"user_id"`
	Username string `json:"username"`
	Role     string `json:"role"`
	// EndsAt is when the access ends by itself, the zero time for never. Nil
	// leaves a member the end they have.
	EndsAt *time.Time `json:"ends_at,omitempty"`
	// HostTags are the tags that a host must all have for the member to see it,
	// empty for every host. Nil leaves a member the ones they have.
	HostTags *[]string `json:"host_tags,omitempty"`
}

// The caller must hold every permission of the role it hands out and
// of the member's current role, so it cannot demote or replace a
// member who holds more than it does.
func (r *AddMemberRequest) scope() Scope {
	return Scope{Project: r.Project, Grants: &GrantRef{Role: r.Role, Ends: r.EndsAt, MemberRole: r.UserID}}
}

// RemoveMemberRequest removes a member.
type RemoveMemberRequest struct {
	Project string `json:"project"`
	UserID  string `json:"user_id"`
}

// The caller must hold every permission of the member's role.
func (r *RemoveMemberRequest) scope() Scope {
	return Scope{Project: r.Project, Grants: &GrantRef{MemberRole: r.UserID}}
}

func projectAudit(action string) *AuditSpec {
	return &AuditSpec{Category: storage.CategoryProject, Action: action, Target: TargetProject}
}

func (s *Service) registerProjectAdmin() {
	s.CreateProject = define(s, Spec{
		Name: "create_project", Action: authz.ProjectsCreate, Reach: ReachNoHosts, SideEffect: Additive,
		Audit: projectAudit("project.create"),
	}, s.createProject)
	s.GetProject = define(s, Spec{Name: "get_project", Action: authz.ProjectsRead, Reach: ReachNoHosts}, s.getProject)
	s.DeleteProject = define(s, Spec{
		Name: "delete_project", Action: authz.ProjectsDelete, Reach: ReachNoHosts, SideEffect: Destructive,
		Audit: projectAudit("project.delete"),
	}, s.deleteProject)
	s.SetAISummaries = define(s, Spec{
		Name: "set_project_ai_summaries", Action: authz.ProjectsSettings, Reach: ReachRefused, SideEffect: Destructive,
		Audit: projectAudit("project.ai_summaries.set"),
	}, s.setAISummaries)
	s.SetLogForwardLevel = define(s, Spec{
		Name: "set_project_log_forward_level", Action: authz.ProjectsSettings, Reach: ReachRefused, SideEffect: Destructive,
		Audit: projectAudit("project.log_forward_level.set"),
	}, s.setLogForwardLevel)
	s.ListMembers = define(s, Spec{Name: "list_project_members", Action: authz.ProjectsRead, Reach: ReachNoHosts}, s.listMembers)
	s.AddMember = define(s, Spec{
		Name: "add_project_member", Action: authz.ProjectsSettings, Reach: ReachRefused, SideEffect: Destructive,
		Audit: projectAudit("project.member_add"),
	}, s.addMember)
	s.ListProjectRoles = define(s, Spec{Name: "list_project_roles", Action: authz.ProjectsRead, Reach: ReachNoHosts}, s.listProjectRoles)
	s.RemoveMember = define(s, Spec{
		Name: "remove_project_member", Action: authz.ProjectsSettings, Reach: ReachRefused, SideEffect: Destructive,
		Audit: projectAudit("project.member_remove"),
	}, s.removeMember)
}

// createProject creates the project together with its CA, so agents can
// enroll into it straight away; without the PKI key nothing is
// created.
func (s *Service) createProject(ctx context.Context, c *Call, req *CreateProjectRequest) (*ProjectRow, error) {
	if !SlugPattern.MatchString(req.Slug) {
		return nil, Errorf(apierror.CodeInvalidArgument, "slug must match %s", SlugPattern.String())
	}
	if err := nameFits("name", req.Name); err != nil {
		return nil, err
	}
	p := &storage.Project{
		ID: uuid.NewString(), Name: req.Name, Slug: req.Slug,
		CreatedAt: time.Now().UTC(), CreatedBy: c.Caller.UserID,
	}
	ca, err := pki.NewCA(p.ID, p.CreatedBy)
	if err != nil {
		return nil, pkiError(err, "create project CA")
	}
	if err := s.db.Projects().CreateWithCA(ctx, p, ca); err != nil {
		if storage.IsUniqueViolation(err) {
			return nil, Errorf(apierror.CodeAlreadyExists, "slug already in use")
		}
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "create project", Err: err}
	}
	c.setProject(p.ID)
	c.setTarget("project", p.ID, p.Slug)
	c.setMeta("name", p.Name)
	c.setMeta("slug", p.Slug)
	return &ProjectRow{Project: p}, nil
}

// loadProject reads the project the call is authorized on.
func (s *Service) loadProject(ctx context.Context, c *Call, msg string) (*ProjectRow, error) {
	p, err := s.db.Projects().GetByID(ctx, c.Resource.ProjectID)
	if errors.Is(err, storage.ErrNotFound) {
		return nil, Errorf(apierror.CodeNotFound, "project not found")
	}
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: msg, Err: err}
	}
	return &ProjectRow{Project: p}, nil
}

func (s *Service) getProject(ctx context.Context, c *Call, _ *ProjectRequest) (*ProjectRow, error) {
	return s.loadProject(ctx, c, "lookup project")
}

func (s *Service) deleteProject(ctx context.Context, c *Call, req *DeleteProjectRequest) (*Done, error) {
	c.setTarget("project", req.Project, req.Project)
	if req.Project == s.certProject {
		return nil, Errorf(apierror.CodeConflict, "the CA of this project signs the server's own TLS certificate, "+
			"which agents of every project may trust: it cannot be deleted while the server uses it (--server-cert-project)")
	}
	// It takes a while for a large project: not to be left by who closes the page.
	ctx = context.WithoutCancel(ctx)
	p, err := s.db.Projects().Delete(ctx, req.Project)
	if errors.Is(err, storage.ErrNotFound) {
		return nil, Errorf(apierror.CodeNotFound, "project not found")
	}
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "delete project", Err: err}
	}
	c.setTarget("project", req.Project, p.Slug)
	c.setMeta("name", p.Name)
	c.setMeta("hosts", len(p.AgentIDs))
	c.setMeta("recordings", len(p.Recordings))
	s.tunnels.Recheck()
	if s.links != nil {
		for _, agent := range p.AgentIDs {
			s.links.RevokeAgent(agent)
		}
	}
	if s.recordings != nil {
		if left := s.recordings.DeleteFiles(ctx, p.Recordings); left > 0 {
			c.setMeta("recording_files_left", left)
		}
	}
	return &Done{}, nil
}

// projectUpdated maps the error of a project update.
func projectUpdated(err error) error {
	if errors.Is(err, storage.ErrNotFound) {
		return Errorf(apierror.CodeNotFound, "project not found")
	}
	if err != nil {
		return &Error{Kind: apierror.CodeInternal, Msg: "update project", Err: err}
	}
	return nil
}

func (s *Service) setAISummaries(ctx context.Context, c *Call, req *SetAISummariesRequest) (*ProjectRow, error) {
	pid := c.Resource.ProjectID
	c.setTarget("project", pid, pid)
	c.setAction("project.ai_summaries.disable")
	if req.Enabled {
		c.setAction("project.ai_summaries.enable")
	}
	if err := projectUpdated(s.db.Projects().SetAISummariesEnabled(ctx, pid, req.Enabled)); err != nil {
		return nil, err
	}
	return s.loadProject(ctx, c, "reload project")
}

func (s *Service) setLogForwardLevel(ctx context.Context, c *Call, req *SetLogForwardLevelRequest) (*ProjectRow, error) {
	level, err := logfwd.ParseLevel(req.Level)
	if err != nil {
		return nil, Errorf(apierror.CodeInvalidArgument, "%s", err.Error())
	}
	pid := c.Resource.ProjectID
	c.setTarget("project", pid, pid)
	if err := projectUpdated(s.db.Projects().SetLogForwardLevel(ctx, pid, string(level))); err != nil {
		return nil, err
	}
	c.setMeta("level", string(level))
	if s.hooks.LogForwardLevel != nil {
		s.hooks.LogForwardLevel(pid, level)
	}
	return s.loadProject(ctx, c, "reload project")
}

func (s *Service) listMembers(ctx context.Context, c *Call, _ *ProjectRequest) (*ProjectMembers, error) {
	members, err := s.db.Projects().ListMembers(ctx, c.Resource.ProjectID)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "list members", Err: err}
	}
	// The tags in the limits of others are those of hosts that the caller may not see.
	if c.visible().Limited() {
		for _, m := range members {
			if len(m.Hosts) > 0 && m.UserID != c.Caller.UserID {
				m.Hosts = storage.HiddenLimit()
			}
		}
	}
	return &ProjectMembers{Members: members}, nil
}

// listProjectRoles lists the roles a member can have. Assignable is the
// answer AddMember would give the caller.
func (s *Service) listProjectRoles(ctx context.Context, c *Call, req *ProjectRequest) (*AssignableRoles, error) {
	yes := true
	var until time.Time // somebody whose own access ends can give the role until then
	if own, err := s.db.Projects().Member(ctx, req.Project, c.Caller.UserID); err == nil {
		until = own.EndsAt
	}
	return s.assignableRoles(ctx, storage.RoleFilter{IsProject: &yes}, func(slug string) error {
		return s.AddMember.Check(ctx, c.Caller.asking(), &AddMemberRequest{Project: req.Project, Role: slug, EndsAt: &until})
	})
}

func (s *Service) addMember(ctx context.Context, c *Call, req *AddMemberRequest) (*Done, error) {
	if (req.UserID == "") == (req.Username == "") {
		return nil, Errorf(apierror.CodeInvalidArgument, "give either user_id or username")
	}
	role, err := s.assignableRole(ctx, req.Role, true)
	if err != nil {
		return nil, err
	}
	// The end that the caller was allowed to give, also where the request names
	// none: the member's own may have passed since.
	m := storage.Membership{ProjectID: c.Resource.ProjectID, Role: role, EndsAt: c.Resource.GrantEnds[0]}
	if err := s.memberHosts(ctx, &m, req); err != nil {
		return nil, err
	}
	if err := s.checkMembership(ctx, m); err != nil {
		return nil, err
	}
	setMembershipMeta(c, m)
	if req.Username != "" {
		return s.addMemberByName(ctx, c, strings.TrimSpace(req.Username), m)
	}
	c.setTarget("user", req.UserID, req.UserID)
	u, err := s.db.Users().GetByID(ctx, req.UserID)
	if err == nil && u.ID == storage.SystemUserID {
		err = storage.ErrNotFound
	}
	if err != nil {
		return nil, userLookup(err, "add member")
	}
	c.setTarget("user", u.ID, u.Username)
	err = s.withAnswer(ctx, c, Proof{}, "", func(may mayChange) error {
		var check storage.MemberCheck
		if may == mayNobody {
			check = widerMember
		}
		return s.db.Projects().ChangeMember(ctx, u.ID, m, string(authz.ProjectsSettings), check)
	})
	if err != nil {
		return nil, memberChanged(err, "add member")
	}
	s.tunnels.Recheck()
	return &Done{}, nil
}

// addMemberByName adds the user with exactly this name. Whoever may do
// so need not see the server's users, so a name no user has gets an
// answer that says no more than that nobody was added, every try is in
// the activity log, and tries are limited whether they find someone or
// not.
func (s *Service) addMemberByName(ctx context.Context, c *Call, name string, m storage.Membership) (*Done, error) {
	c.setTarget("user", "", name)
	if !c.program() { // before the name, which is also not told then
		if err := s.takeReceipt(ctx, c); err != nil {
			return nil, err
		}
	}
	if s.nameLimiter != nil && !s.nameLimiter.Allow(c.Caller.rateKey()) {
		err := Errorf(apierror.CodeRateLimited, "too many users added by name: wait a minute, then try again")
		err.RetryAfter = s.nameLimiter.RetryAfter(c.Caller.rateKey())
		return nil, err
	}
	u, err := s.db.Users().GetByUsername(ctx, name)
	if errors.Is(err, storage.ErrNotFound) || (err == nil && u.ID == storage.SystemUserID) {
		return nil, notAdded()
	}
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "add member", Err: err}
	}
	c.setTarget("user", u.ID, u.Username)
	err = s.db.Projects().InsertMember(ctx, u.ID, m)
	if errors.Is(err, storage.ErrNotFound) {
		return nil, notAdded() // deleted meanwhile
	}
	if storage.IsUniqueViolation(err) {
		return nil, Errorf(apierror.CodeAlreadyExists, "%s is already a member", u.Username)
	}
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "add member", Err: err}
	}
	return &Done{}, nil
}

func notAdded() error {
	return Errorf(apierror.CodeInvalidArgument, "No user was added. Check the name with a server admin.")
}

// memberHosts sets the hosts that req gives m, or that the member has.
func (s *Service) memberHosts(ctx context.Context, m *storage.Membership, req *AddMemberRequest) (err error) {
	if req.HostTags != nil {
		m.Hosts, err = parseHostLimit(*req.HostTags)
		return err
	}
	m.KeepHosts = true
	now, err := s.db.Projects().Member(ctx, m.ProjectID, req.UserID)
	switch {
	case err == nil:
		m.Hosts = now.Hosts
	case !errors.Is(err, storage.ErrNotFound):
		return &Error{Kind: apierror.CodeInternal, Msg: "member lookup", Err: err}
	}
	return nil
}

// maxLimitTags is how many tags a limit has at most.
const maxLimitTags = 20

// parseHostLimit is the limit to hosts with all of tags, nil without tags.
func parseHostLimit(tags []string) (storage.HostLimit, error) {
	if len(tags) > maxLimitTags {
		return nil, Errorf(apierror.CodeInvalidArgument, "at most %d tags can choose hosts", maxLimitTags)
	}
	var out storage.HostLimit
	values := map[string]string{}
	for _, tag := range tags {
		f, err := ParseTagFilters([]string{tag})
		if err != nil {
			return nil, err
		}
		if len(f) == 0 {
			return nil, Errorf(apierror.CodeInvalidArgument, "host_tags has an empty tag")
		}
		key, value := f[0].Key, f[0].Value
		if err := validateTagValue(value); err != nil {
			return nil, Errorf(apierror.CodeInvalidArgument, "tag value: %v", err)
		}
		if other, twice := values[key]; twice && other != value {
			return nil, Errorf(apierror.CodeInvalidArgument, "a host has the tag %s once: give one value for it", key)
		} else if twice {
			continue
		}
		values[key] = value
		if value != "" {
			key += "=" + value
		}
		out = append(out, key)
	}
	slices.Sort(out)
	return out, nil
}

func setMembershipMeta(c *Call, m storage.Membership) {
	c.setMeta("role", string(m.Role))
	if len(m.Hosts) > 0 {
		c.setMeta("host_tags", []string(m.Hosts))
	}
	if !m.EndsAt.IsZero() {
		c.setMeta("ends_at", m.EndsAt.UTC().Format(time.RFC3339))
	}
}

func (s *Service) removeMember(ctx context.Context, c *Call, req *RemoveMemberRequest) (*Done, error) {
	c.setTarget("user", req.UserID, req.UserID)
	err := s.db.Projects().RemoveMemberKeepAdmin(ctx, c.Resource.ProjectID, req.UserID, string(authz.ProjectsSettings))
	if err != nil {
		return nil, memberChanged(err, "remove member")
	}
	s.tunnels.Recheck()
	return &Done{}, nil
}

// memberChanged maps a refused member change to its answer: a project
// keeps at least one admin (a member whose role holds
// projects:settings).
func memberChanged(err error, msg string) error {
	if refused, ok := errors.AsType[*Error](err); ok {
		return refused
	}
	switch {
	case errors.Is(err, storage.ErrNotFound):
		return Errorf(apierror.CodeNotFound, "member not found")
	case errors.Is(err, storage.ErrLastProjectAdmin):
		return errNoLastingAdmin()
	}
	return &Error{Kind: apierror.CodeInternal, Msg: msg, Err: err}
}
