package operations

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

// HostTarget names one host. MCP callers fill Host (an id or a unique
// hostname, optionally narrowed by Project); the HTTP adapter, whose
// routes carry exact ids, fills HostID or AgentID instead.
type HostTarget struct {
	Project string `json:"project,omitempty" jsonschema:"Project id. Optional; narrows the host lookup to one project."`
	Host    string `json:"host" jsonschema:"Host id, or a hostname that is unique among the hosts you can see."`
	HostID  string `json:"-"`
	AgentID string `json:"-"`
}

// maxAmbiguous bounds the candidates an ambiguity error lists.
const maxAmbiguous = 10

// resolveHost finds the host t names. project, when set, has already
// been authorized and must contain the host.
func (s *Service) resolveHost(ctx context.Context, c *Call, t *HostTarget, project string) (*storage.Host, error) {
	switch {
	case t.HostID != "":
		return s.hostByID(ctx, c, t.HostID, project)
	case t.AgentID != "":
		return s.hostByAgentID(ctx, c, t.AgentID)
	case t.Host != "":
		return s.hostByName(ctx, c, t.Host, project)
	}
	return nil, Errorf(apierror.CodeInvalidArgument, "host required")
}

// reachable is a lookup of a host for c: one that the caller does not see is not
// there.
func (s *Service) reachable(ctx context.Context, c *Call, h *storage.Host, err error) (*storage.Host, error) {
	if err != nil {
		return nil, err
	}
	reach, err := s.authz.Reach(ctx, &c.Caller.Principal)
	if err != nil {
		return nil, err
	}
	seen, err := s.db.Hosts().Reached(ctx, reach, h.ID)
	if err == nil && !seen[h.ID] {
		err = storage.ErrNotFound
	}
	return h, err
}

func (s *Service) hostByID(ctx context.Context, c *Call, id, project string) (*storage.Host, error) {
	h, err := s.db.Hosts().GetByID(ctx, id)
	h, err = s.reachable(ctx, c, h, err)
	if errors.Is(err, storage.ErrNotFound) || (err == nil && project != "" && h.ProjectID != project) {
		return nil, Errorf(apierror.CodeNotFound, "host not found")
	}
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "lookup host", Err: err}
	}
	return h, nil
}

// transferByID looks up a file transfer. Whether it belongs to the
// caller's project is authz's decision, not this lookup's.
func (s *Service) transferByID(ctx context.Context, id string) (*storage.FileTransfer, error) {
	ft, err := s.db.FileTransfers().Get(ctx, id)
	if errors.Is(err, storage.ErrNotFound) {
		return nil, Errorf(apierror.CodeNotFound, "transfer not found")
	}
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "transfer lookup", Err: err}
	}
	return ft, nil
}

// hostByAgentID keeps the rule of the removed RequireAgentInProject:
// an unknown agent is "not found" for a global admin and "not in
// project" for anyone else, so agent ids do not leak. A host in another project is
// refused by authz's host-in-project check.
func (s *Service) hostByAgentID(ctx context.Context, c *Call, agentID string) (*storage.Host, error) {
	h, err := s.db.Hosts().GetByAgentID(ctx, agentID)
	h, err = s.reachable(ctx, c, h, err)
	if errors.Is(err, storage.ErrNotFound) {
		if c.Caller.IsGlobalAdmin() && !c.Caller.Limited() {
			return nil, Errorf(apierror.CodeNotFound, "agent not found")
		}
		return nil, Errorf(apierror.CodeForbidden, "agent not in project")
	}
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "agent lookup", Err: err}
	}
	return h, nil
}

// hostByName resolves an MCP-style reference: a host id, else a
// hostname (or primary alias) unique among the hosts the caller may
// act on. Hosts the caller cannot see are "not found", never
// "forbidden", so names do not leak.
func (s *Service) hostByName(ctx context.Context, c *Call, ref, project string) (*storage.Host, error) {
	projects := []string{project}
	if project == "" {
		ids, err := s.authz.VisibleProjects(ctx, &c.Caller.Principal, c.Spec.Action)
		if err != nil {
			return nil, fromAuthz(err)
		}
		projects = ids
	}
	h, err := s.db.Hosts().GetByID(ctx, ref)
	if h, err = s.reachable(ctx, c, h, err); err == nil && h.ArchivedAt == nil && slices.Contains(projects, h.ProjectID) {
		return h, nil
	} else if err != nil && !errors.Is(err, storage.ErrNotFound) {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "lookup host", Err: err}
	}
	matches, err := s.hostsNamed(ctx, c, ref, projects)
	if err != nil {
		return nil, err
	}
	switch len(matches) {
	case 0:
		return nil, Errorf(apierror.CodeNotFound, "no host with id or hostname %q", ref)
	case 1:
		return matches[0], nil
	}
	return nil, ambiguous(ref, matches)
}

// hostsNamed lists the hosts in projects that the caller sees and whose hostname or primary
// alias is ref, case-insensitively.
func (s *Service) hostsNamed(ctx context.Context, c *Call, ref string, projects []string) ([]*storage.Host, error) {
	reach, err := s.authz.Reach(ctx, &c.Caller.Principal)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "lookup host", Err: err}
	}
	var matches []*storage.Host
	for _, pid := range projects {
		hosts, err := s.db.Hosts().ListByProject(ctx, reach, pid)
		if err != nil {
			return nil, &Error{Kind: apierror.CodeInternal, Msg: "list hosts", Err: err}
		}
		for _, h := range hosts {
			if namedAs(h, ref) {
				matches = append(matches, h)
			}
		}
	}
	return matches, nil
}

func namedAs(h *storage.Host, ref string) bool {
	return strings.EqualFold(h.Hostname, ref) || (h.PrimaryAlias != "" && strings.EqualFold(h.PrimaryAlias, ref))
}

func ambiguous(ref string, matches []*storage.Host) error {
	var b strings.Builder
	b.WriteString("host ")
	b.WriteString(strconvQuote(ref))
	b.WriteString(" is ambiguous; use one of these host ids:")
	for i, h := range matches {
		if i == maxAmbiguous {
			b.WriteString(" …")
			break
		}
		b.WriteString(" ")
		b.WriteString(h.ID)
		b.WriteString(" (")
		b.WriteString(h.Hostname)
		b.WriteString(", project ")
		b.WriteString(h.ProjectID)
		b.WriteString(")")
	}
	return Errorf(apierror.CodeInvalidArgument, "%s", b.String())
}

// Object kinds Scope.Object can name. They are also the words of the
// "<kind> not found" answers.
const (
	ObjectJob       = "job"
	ObjectSchedule  = "schedule"
	ObjectSecret    = "secret"
	ObjectRecording = "recording"
	// ObjectEnrollmentToken is an enrollment token; the routes have
	// always called them "pat" (the /pat-tokens URL).
	ObjectEnrollmentToken = "pat"
	ObjectJoinKey         = "join key"
	ObjectInstallArtifact = "install artifact"
	ObjectPreset          = "preset"
	ObjectAlert           = "alert"
	ObjectAlertRule       = "alert rule"
	ObjectAlertChannel    = "channel"
	ObjectAlertDelivery   = "delivery"
	ObjectAlertMute       = "mute"
	ObjectInspection      = "inspection"
	ObjectInspectionRun   = "inspection run"
	ObjectTunnel          = "tunnel"
	ObjectScript          = "script"
)

// Personal object kinds Scope.Personal can name: objects of one user.
const (
	PersonalSession = "session"
	PersonalPAT     = "pat"
	// PersonalTerminal is a terminal or desktop that is open now.
	PersonalTerminal = "terminal or desktop"
)

// objectByID looks up the object ref names and returns the project it
// belongs to. Whether that is the caller's project is authz's
// decision, not this lookup's.
func (s *Service) objectByID(ctx context.Context, ref *ObjectRef) (string, any, error) {
	switch ref.Kind {
	case ObjectJob:
		j, err := s.db.ResumableJobs().Get(ctx, ref.ID)
		if err != nil {
			return "", nil, lookupError(err, ref.Kind, "load job")
		}
		return j.ProjectID, j, nil
	case ObjectSchedule:
		sc, err := s.db.ResumableJobs().GetSchedule(ctx, ref.ID)
		if err != nil {
			return "", nil, lookupError(err, ref.Kind, "load schedule")
		}
		return sc.ProjectID, sc, nil
	case ObjectSecret:
		sec, err := s.db.ProjectSecrets().Get(ctx, ref.ID)
		if err != nil {
			return "", nil, lookupError(err, ref.Kind, "get secret")
		}
		return sec.ProjectID, sec, nil
	case ObjectRecording:
		rec, err := s.db.TerminalRecordings().Get(ctx, ref.ID)
		if err != nil {
			return "", nil, lookupError(err, ref.Kind, "lookup recording")
		}
		return rec.ProjectID, rec, nil
	}
	switch ref.Kind {
	case ObjectAlert, ObjectAlertRule, ObjectAlertChannel, ObjectAlertDelivery, ObjectAlertMute:
		return s.alertObjectByID(ctx, ref)
	case ObjectInspection, ObjectInspectionRun:
		return s.inspectionObjectByID(ctx, ref)
	case ObjectScript:
		v, err := s.db.Scripts().Get(ctx, ref.ID)
		if err != nil {
			return "", nil, lookupError(err, ref.Kind, "load script")
		}
		return v.ProjectID, v, nil
	case ObjectTunnel:
		t, err := s.db.Tunnels().Get(ctx, ref.ID)
		if err != nil {
			return "", nil, lookupError(err, ref.Kind, "load tunnel")
		}
		return t.ProjectID, t, nil
	}
	return s.enrollmentObjectByID(ctx, ref)
}

func hostIDs(id string) []string {
	if id == "" {
		return nil
	}
	return []string{id}
}

// hostsOfObject sets which hosts obj, from objectByID, is about. A kind that is
// not here is refused to somebody who sees only some hosts.
func (s *Service) hostsOfObject(ctx context.Context, obj any, out *authz.Owned) error {
	switch o := obj.(type) {
	case *storage.ResumableJob:
		out.HostIDs = hostIDs(o.HostID)
	case *storage.ResumableJobSchedule:
		h, err := s.db.Hosts().GetByAgentID(ctx, o.AgentID)
		switch {
		case err == nil:
			out.HostIDs = hostIDs(h.ID)
		case !errors.Is(err, storage.ErrNotFound):
			return &Error{Kind: apierror.CodeInternal, Msg: "agent lookup", Err: err}
		}
	case *storage.TerminalRecording:
		out.HostIDs = hostIDs(o.HostID)
	case *storage.Tunnel:
		out.HostIDs = hostIDs(o.HostID)
	case *storage.Alert:
		out.HostIDs = hostIDs(o.HostID)
	case *storage.AlertMute:
		out.HostIDs = hostIDs(o.HostID)
	case *storage.Script, *storage.Inspection, *storage.InspectionRun:
		out.NoHost = true
	}
	return nil
}

// inspectionObjectByID is objectByID for inspections and their runs.
func (s *Service) inspectionObjectByID(ctx context.Context, ref *ObjectRef) (string, any, error) {
	if ref.Kind == ObjectInspectionRun {
		run, err := s.db.Inspections().Run(ctx, ref.ID)
		if err != nil {
			return "", nil, lookupError(err, ref.Kind, "load inspection run")
		}
		return run.ProjectID, run, nil
	}
	i, err := s.db.Inspections().Get(ctx, ref.ID)
	if err != nil {
		return "", nil, lookupError(err, ref.Kind, "load inspection")
	}
	return i.ProjectID, i, nil
}

// alertObjectByID is objectByID for alerts, their rules, channels,
// deliveries and mutes.
func (s *Service) alertObjectByID(ctx context.Context, ref *ObjectRef) (string, any, error) {
	switch ref.Kind {
	case ObjectAlertRule:
		r, err := s.db.Alerts().Rule(ctx, ref.ID)
		if err != nil {
			return "", nil, lookupError(err, ref.Kind, "load alert rule")
		}
		return r.ProjectID, r, nil
	case ObjectAlertChannel:
		w, err := s.db.Alerts().Channel(ctx, ref.ID)
		if err != nil {
			return "", nil, lookupError(err, ref.Kind, "load channel")
		}
		return w.ProjectID, w, nil
	case ObjectAlertDelivery:
		projectID, d, err := s.db.Alerts().Delivery(ctx, ref.ID)
		if err != nil {
			return "", nil, lookupError(err, ref.Kind, "load delivery")
		}
		return projectID, d, nil
	case ObjectAlertMute:
		m, err := s.db.Alerts().Mute(ctx, ref.ID)
		if err != nil {
			return "", nil, lookupError(err, ref.Kind, "load mute")
		}
		return m.ProjectID, m, nil
	}
	a, err := s.db.Alerts().Get(ctx, ref.ID)
	if err != nil {
		return "", nil, lookupError(err, ref.Kind, "load alert")
	}
	return a.ProjectID, a, nil
}

// enrollmentObjectByID is objectByID for the enrollment objects.
func (s *Service) enrollmentObjectByID(ctx context.Context, ref *ObjectRef) (string, any, error) {
	switch ref.Kind {
	case ObjectEnrollmentToken:
		t, err := s.db.EnrollmentTokens().Get(ctx, ref.ID)
		if err != nil {
			return "", nil, lookupError(err, ref.Kind, "get pat")
		}
		return t.ProjectID, t, nil
	case ObjectJoinKey:
		if _, err := s.db.EnrollmentTokens().JoinKeyOf(ctx, ref.ID); err != nil {
			return "", nil, lookupError(err, ref.Kind, "get join key")
		}
		t, err := s.db.EnrollmentTokens().Get(ctx, ref.ID)
		if err != nil {
			return "", nil, lookupError(err, ref.Kind, "get join key")
		}
		return t.ProjectID, t, nil
	case ObjectInstallArtifact:
		t, err := s.db.InstallDownloadTokens().Get(ctx, ref.ID)
		if err != nil {
			return "", nil, lookupError(err, ref.Kind, "get install artifact")
		}
		return t.ProjectID, t, nil
	case ObjectPreset:
		p, err := s.db.EnrollmentPresets().Get(ctx, ref.ID)
		if err != nil {
			return "", nil, lookupError(err, ref.Kind, "get preset")
		}
		return p.ProjectID, p, nil
	}
	return "", nil, Errorf(apierror.CodeInternal, "unknown object kind %q", ref.Kind)
}

// personalByID looks up a personal object and returns its owner.
func (s *Service) personalByID(ctx context.Context, ref *ObjectRef) (string, any, error) {
	switch ref.Kind {
	case PersonalSession:
		sess, err := s.db.AuthTokens().GetSession(ctx, ref.ID)
		if err != nil {
			return "", nil, lookupError(err, ref.Kind, "lookup")
		}
		return sess.UserID, sess, nil
	case PersonalPAT:
		t, err := s.db.AuthTokens().GetPAT(ctx, ref.ID)
		if err != nil {
			return "", nil, lookupError(err, ref.Kind, "get pat")
		}
		return t.UserID, t, nil
	case PersonalTerminal:
		w, err := s.db.HostWork().Get(ctx, storage.AllHosts(), ref.ID)
		if err != nil {
			return "", nil, lookupError(err, ref.Kind, "get terminal")
		}
		return w.UserID, w, nil
	}
	return "", nil, Errorf(apierror.CodeInternal, "unknown personal object kind %q", ref.Kind)
}

// lookupError is the error of a failed object lookup: "<kind> not
// found" for a missing row, msg for anything else.
func lookupError(err error, kind, msg string) error {
	if errors.Is(err, storage.ErrNotFound) {
		return Errorf(apierror.CodeNotFound, "%s not found", kind)
	}
	return &Error{Kind: apierror.CodeInternal, Msg: msg, Err: err}
}

// ObjectMissing reports whether err says the object of kind the
// request named does not exist (or is in another project), as opposed
// to, say, the project.
func ObjectMissing(err error, kind string) bool {
	return KindOf(err) == apierror.CodeNotFound && err.Error() == kind+" not found"
}

// resolveGrants turns g into what the caller must hold and sets it on res,
// the resource the call is authorized on.
func (s *Service) resolveGrants(ctx context.Context, res *authz.Resource, g *GrantRef) error {
	roles, ends, err := s.grantRoles(ctx, res.ProjectID, g)
	if err != nil {
		return err
	}
	res.GrantEnds = ends
	res.Grants, err = s.givenByRoles(ctx, roles...)
	if err != nil {
		return err
	}
	if err := s.addGiven(ctx, &res.Grants, g); err != nil {
		return err
	}
	if !res.Server {
		return nil
	}
	res.OverGlobalAdmin = g.EditedRole == "" && slices.Contains(roles, string(user.RoleAdmin))
	res.Account = g.UserRole
	res.ProjectGrants, err = s.projectGrants(ctx, res.Grants, g)
	return err
}

// addGiven adds the permissions that g names itself. For an edited role they
// are what it will give: a field that does not change is as it was.
func (s *Service) addGiven(ctx context.Context, given *authz.Given, g *GrantRef) error {
	perms, hostUser := g.Permissions, ""
	if g.EditedRole != "" && (g.Permissions == nil || g.HostUser == nil) {
		role, err := s.db.Roles().Get(ctx, g.EditedRole)
		if errors.Is(err, storage.ErrNotFound) {
			role, err = &storage.Role{}, nil
		}
		if err != nil {
			return &Error{Kind: apierror.CodeInternal, Msg: "role lookup", Err: err}
		}
		if hostUser = role.HostUser; perms == nil {
			perms = role.Permissions
		}
	}
	if g.HostUser != nil {
		hostUser = *g.HostUser
	}
	given.Add(perms, hostUser)
	given.Compact()
	return nil
}

// projectGrants is what a server-wide change acts over in single projects: that
// of a user's role in each of their projects, and that of an edited role
// (given) wherever a member has it.
func (s *Service) projectGrants(ctx context.Context, given authz.Given, g *GrantRef) (map[string]authz.ProjectGrant, error) {
	out := map[string]authz.ProjectGrant{}
	if g.EditedRole != "" {
		ids, err := s.db.Projects().IDsUsingRole(ctx, g.EditedRole)
		if err != nil {
			return nil, &Error{Kind: apierror.CodeInternal, Msg: "role lookup", Err: err}
		}
		for _, pid := range ids {
			out[pid] = authz.ProjectGrant{Given: given} // the change has no end
		}
	}
	if g.UserProjects != "" {
		memberships, err := s.db.Projects().MembershipsOf(ctx, g.UserProjects)
		if err != nil {
			return nil, &Error{Kind: apierror.CodeInternal, Msg: "member lookup", Err: err}
		}
		for _, m := range memberships {
			given, err := s.givenByRoles(ctx, string(m.Role))
			if err != nil {
				return nil, err
			}
			out[m.ProjectID] = authz.ProjectGrant{Given: given, EndsAt: m.EndsAt, Hosts: m.Hosts}
		}
	}
	return out, nil
}

// givenByRoles is what the roles give together; an unknown role gives nothing.
func (s *Service) givenByRoles(ctx context.Context, roles ...string) (authz.Given, error) {
	var out authz.Given
	for _, role := range roles {
		r, err := s.db.Roles().Get(ctx, role)
		if errors.Is(err, storage.ErrNotFound) {
			continue
		}
		if err != nil {
			return authz.Given{}, &Error{Kind: apierror.CodeInternal, Msg: "role lookup", Err: err}
		}
		out.Add(r.Permissions, r.HostUser)
	}
	return out, nil
}

// roleSlug is the slug of the role a request calls name: a builtin role
// in any letter case, a custom one as it is written. What a role grants
// is checked, and the role is stored, under this slug.
func roleSlug(name string) string {
	if r, err := user.ParseRole(name); err == nil {
		return string(r)
	}
	return strings.TrimSpace(name)
}

// assignableRole is the role a request calls name. It must be one for
// projects, or with project false one for the server.
func (s *Service) assignableRole(ctx context.Context, name string, project bool) (user.Role, error) {
	r, err := s.db.Roles().Get(ctx, roleSlug(name))
	switch {
	case errors.Is(err, storage.ErrNotFound):
		return "", Errorf(apierror.CodeInvalidArgument, "invalid role")
	case err != nil:
		return "", &Error{Kind: apierror.CodeInternal, Msg: "role lookup", Err: err}
	case project && !r.IsProject:
		return "", Errorf(apierror.CodeInvalidArgument, "role %s cannot be given in a project", r.Slug)
	case !project && !r.IsGlobal:
		return "", Errorf(apierror.CodeInvalidArgument, "role %s cannot be a global role", r.Slug)
	}
	return user.Role(r.Slug), nil
}

// grantRoles lists the role slugs g names: the role handed out, the
// role edited, a user's global role and a member's role in projectID.
// A user or member that does not exist names none. ends are those of the role
// handed out, first, and of the member.
func (s *Service) grantRoles(ctx context.Context, projectID string, g *GrantRef) (roles []string, ends []time.Time, err error) {
	roles = []string{roleSlug(g.Role), g.EditedRole}
	var given time.Time
	if g.UserRole != "" {
		u, err := s.db.Users().GetByID(ctx, g.UserRole)
		switch {
		case err == nil:
			roles = append(roles, string(u.Role))
		case !errors.Is(err, storage.ErrNotFound):
			return nil, nil, &Error{Kind: apierror.CodeInternal, Msg: "user lookup", Err: err}
		}
	}
	if g.MemberRole != "" && projectID != "" {
		m, err := s.db.Projects().Member(ctx, projectID, g.MemberRole)
		switch {
		case err == nil:
			roles = append(roles, string(m.Role))
			ends = append(ends, m.EndsAt)
			given = m.EndsAt
		case !errors.Is(err, storage.ErrNotFound):
			return nil, nil, &Error{Kind: apierror.CodeInternal, Msg: "member lookup", Err: err}
		}
	}
	if g.Ends != nil {
		given = *g.Ends
	}
	if g.Role != "" {
		ends = slices.Insert(ends, 0, given)
	}
	return slices.DeleteFunc(roles, func(r string) bool { return r == "" }), ends, nil
}
