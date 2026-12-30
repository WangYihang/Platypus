package operations

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/optoken"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

// Links that invite somebody or let them set a new password: making, listing
// and taking them back. See docs/design/invite-and-end.md.

const (
	// InvitationTTL and PasswordLinkTTL are how long the links work.
	InvitationTTL   = 7 * 24 * time.Hour
	PasswordLinkTTL = 24 * time.Hour
)

// CreateInvitationRequest invites somebody, who chooses name and password. It
// gives what CreateUser would, and needs the same rights.
type CreateInvitationRequest struct {
	Recipient string
	Role      string
	Projects  []ProjectRole
}

func (r *CreateInvitationRequest) scope() Scope {
	return (&CreateUserRequest{Role: r.Role}).scope()
}

// CreatePasswordLinkRequest lets a user set a new password. It needs the
// rights of setting it.
type CreatePasswordLinkRequest struct {
	UserID string
	// RemovePasskeys removes those of the user when the link is used.
	RemovePasskeys bool
	Proof
}

func (r *CreatePasswordLinkRequest) scope() Scope {
	set := newPasswordFor(r.UserID)
	set.RemovePasskeys = r.RemovePasskeys
	return set.scope()
}

func newPasswordFor(userID string) *UpdateUserRequest {
	return &UpdateUserRequest{UserID: userID, Password: new(string)}
}

// NewAccountLink is a link just made. Secret leaves the server only here.
type NewAccountLink struct {
	Secret string
	Link   *storage.AccountLink
}

// AccountLinkRequest names an open link.
type AccountLinkRequest struct{ ID string }

func (*AccountLinkRequest) scope() Scope { return Scope{Server: true} }

// AccountLinks are the open links.
type AccountLinks struct{ Links []*AccountLinkView }

// AccountLinkView is a link as a list shows it. Projects are those the caller
// can see, OtherProjects counts the rest.
type AccountLinkView struct {
	Link          *storage.AccountLink
	Username      string // of a link for a password
	MadeBy        string // "" when that user is gone
	Projects      []LinkedProject
	OtherProjects int
	// Broken is why the link would be refused now, or "".
	Broken string
}

// LinkedProject is a role in a project, with its name.
type LinkedProject struct {
	storage.LinkProject
	Name string
}

// Why a link would be refused (AccountLinkView.Broken).
const (
	// LinkMakerLostRight: who made it may not give this any more.
	LinkMakerLostRight = "maker"
	// LinkChanged: a role, project or user in it is not what it was.
	LinkChanged = "changed"
)

func (s *Service) registerAccountLinks() {
	s.ListAccountLinks = define(s, Spec{Name: "list_account_links", Action: authz.AdminUsers, Reach: ReachNoHosts}, s.listAccountLinks)
	s.CreateInvitation = define(s, Spec{
		Name: "create_invitation", Action: authz.AdminUsers, Reach: ReachNoHosts, SideEffect: Additive, Audit: userAudit("user.invite"),
	}, s.createInvitation)
	s.CreatePasswordLink = define(s, Spec{
		Name: "create_password_link", Action: authz.AdminUsers, Reach: ReachNoHosts, SideEffect: Additive, Audit: userAudit("user.password_link"),
	}, s.createPasswordLink)
	s.DeleteAccountLink = define(s, Spec{
		Name: "delete_account_link", Action: authz.AdminUsers, Reach: ReachNoHosts, SideEffect: Destructive, Audit: userAudit("user.link_delete"),
	}, s.deleteAccountLink)
	s.LookAtLink = define(s, Spec{Name: "look_at_account_link", Action: authz.Public, Reach: ReachNoHosts}, s.lookAtLink)
	s.UseInvitation = define(s, Spec{
		Name: "use_invitation", Action: authz.Public, Reach: ReachNoHosts, SideEffect: Additive, Audit: userAudit("user.create"),
	}, s.useInvitation)
	s.UsePasswordLink = define(s, Spec{
		Name: "use_password_link", Action: authz.Public, Reach: ReachNoHosts, SideEffect: Destructive, Audit: userAudit("user.update"),
	}, s.usePasswordLink)
}

func errInvitesAdministrator() error {
	return Errorf(apierror.CodeInvalidArgument, "an invitation cannot make an administrator: change the role after the user has joined")
}

func (s *Service) createInvitation(ctx context.Context, c *Call, req *CreateInvitationRequest) (*NewAccountLink, error) {
	recipient := strings.TrimSpace(req.Recipient)
	if recipient == "" {
		return nil, Errorf(apierror.CodeInvalidArgument, "say whom the invitation is for")
	}
	if err := nameFits("name", recipient); err != nil {
		return nil, err
	}
	role, err := s.assignableRole(ctx, req.Role, false)
	if err != nil {
		return nil, err
	}
	memberships, err := s.newMemberships(ctx, c, req.Projects)
	if err != nil {
		return nil, err
	}
	l := &storage.AccountLink{Recipient: recipient, Role: string(role), Projects: []storage.LinkProject{}}
	for _, m := range memberships {
		l.Projects = append(l.Projects, storage.LinkProject{ProjectID: m.ProjectID, Role: string(m.Role), EndsAt: m.EndsAt, Hosts: m.Hosts})
	}
	c.setMeta("role", l.Role)
	c.setMeta("projects", projectRoles(memberships))
	var secret string
	err = s.withAnswer(ctx, c, Proof{}, "", func(may mayChange) error {
		secret, err = s.storeLink(ctx, c, l, InvitationTTL, func(role *storage.Role) error {
			if noAdministrator(role) != nil {
				return errInvitesAdministrator()
			}
			return roleCheck(may)(role)
		})
		return err
	})
	if err != nil {
		return nil, err
	}
	c.setTarget("account_link", l.ID, recipient)
	return &NewAccountLink{Secret: secret, Link: l}, nil
}

func (s *Service) createPasswordLink(ctx context.Context, c *Call, req *CreatePasswordLinkRequest) (*NewAccountLink, error) {
	c.setTarget("user", req.UserID, req.UserID)
	u, err := s.db.Users().GetByID(ctx, req.UserID)
	if err == nil && u.ID == storage.SystemUserID {
		err = storage.ErrNotFound
	}
	if err != nil {
		return nil, userLookup(err, "lookup user")
	}
	c.setTarget("user", u.ID, u.Username)
	if u.ID == c.Caller.UserID {
		return nil, Errorf(apierror.CodeConflict, "change your own password on your account page")
	}
	var secret string
	l := &storage.AccountLink{UserID: u.ID, RemovePasskeys: req.RemovePasskeys, Projects: []storage.LinkProject{}}
	err = s.withAnswer(ctx, c, req.Proof, insteadOfReset, func(may mayChange) error {
		l.Confirmed = may == mayAll
		secret, err = s.storeLink(ctx, c, l, PasswordLinkTTL, roleCheck(may))
		return err
	})
	if err != nil {
		return nil, err
	}
	c.setMeta("link", l.ID)
	if l.RemovePasskeys {
		c.setMeta("remove_passkeys", true)
	}
	return &NewAccountLink{Secret: secret, Link: l}, nil
}

// storeLink completes l, made by the caller, stores it and returns its secret.
func (s *Service) storeLink(ctx context.Context, c *Call, l *storage.AccountLink, ttl time.Duration, check storage.RoleCheck) (string, error) {
	id, _, hash, secret, err := optoken.Generate(optoken.AccountLinkPrefix)
	if err != nil {
		return "", &Error{Kind: apierror.CodeInternal, Msg: "generate link", Err: err}
	}
	l.ID, l.SecretHash, l.MadeBy = id, hash, c.Caller.UserID
	l.TokenID = c.Caller.accessToken()
	l.CreatedAt = s.now().UTC()
	l.ExpiresAt = l.CreatedAt.Add(ttl)
	switch err := s.db.AccountLinks().Create(ctx, l, check); {
	case asks(err), KindOf(err) == apierror.CodeInvalidArgument:
		return "", err
	case errors.Is(err, storage.ErrTooManyAccountLinks):
		return "", Errorf(apierror.CodeConflict, "there are %d open links: take back those that nobody needs", storage.MaxAccountLinks)
	case err != nil:
		return "", userLookup(err, "store link")
	}
	return secret, nil
}

func (s *Service) deleteAccountLink(ctx context.Context, c *Call, req *AccountLinkRequest) (*Done, error) {
	c.setTarget("account_link", TruncateForAudit(req.ID, maxUsernameRecorded), "")
	if err := s.db.AccountLinks().Delete(ctx, req.ID); err != nil {
		return nil, lookupError(err, "link", "delete link")
	}
	return &Done{}, nil
}

func (s *Service) listAccountLinks(ctx context.Context, c *Call, _ *ListUsersRequest) (*AccountLinks, error) {
	links, err := s.db.AccountLinks().List(ctx, s.now())
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "list links", Err: err}
	}
	visible, err := s.authz.VisibleProjects(ctx, &c.Caller.Principal, authz.ProjectsRead)
	if err != nil {
		return nil, fromAuthz(err)
	}
	reach, err := s.authz.Reach(ctx, &c.Caller.Principal)
	if err != nil {
		return nil, fromAuthz(err)
	}
	out := &AccountLinks{Links: make([]*AccountLinkView, 0, len(links))}
	for _, l := range links {
		v, err := s.viewLink(ctx, l)
		if err != nil {
			return nil, err
		}
		var no *brokenLink
		if _, _, err := s.mayStillGive(ctx, l, true); errors.As(err, &no) {
			v.Broken = no.why
		} else if err != nil {
			return nil, err
		}
		all := len(v.Projects)
		v.Projects = slices.DeleteFunc(v.Projects, func(p LinkedProject) bool { return !slices.Contains(visible, p.ProjectID) })
		v.OtherProjects = all - len(v.Projects)
		for i := range v.Projects {
			if p := &v.Projects[i]; len(p.Hosts) > 0 && reach.LimitIn(p.ProjectID) != nil {
				p.Hosts = storage.HiddenLimit()
			}
		}
		out.Links = append(out.Links, v)
	}
	return out, nil
}

// viewLink adds the names to l.
func (s *Service) viewLink(ctx context.Context, l *storage.AccountLink) (*AccountLinkView, error) {
	names, err := s.db.Users().Names(ctx, []string{l.MadeBy, l.UserID})
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "names of users", Err: err}
	}
	v := &AccountLinkView{Link: l, Username: names[l.UserID], MadeBy: names[l.MadeBy], Projects: make([]LinkedProject, 0, len(l.Projects))}
	for _, p := range l.Projects {
		project, err := s.db.Projects().GetByID(ctx, p.ProjectID)
		switch {
		case err == nil:
			v.Projects = append(v.Projects, LinkedProject{LinkProject: p, Name: project.Name})
		case !errors.Is(err, storage.ErrNotFound):
			return nil, &Error{Kind: apierror.CodeInternal, Msg: "lookup project", Err: err}
		}
	}
	return v, nil
}

// brokenLink says why a link that is open is refused.
type brokenLink struct {
	why   string
	cause error
}

func (e *brokenLink) Error() string { return "the link is refused: " + e.cause.Error() }

// mayStillGive checks for who made l, as they are now, what was checked when
// they made it. It returns the memberships of an invitation and the call that
// was checked, for checkRights, or a *brokenLink. asking: only to show it.
func (s *Service) mayStillGive(ctx context.Context, l *storage.AccountLink, asking bool) ([]storage.Membership, *Call, error) {
	maker, err := storedCaller(ctx, s.db, l.MadeBy, l.TokenID, OriginREST)
	if err != nil {
		return nil, nil, broken(fromAuthz(err))
	}
	maker.Asking = asking
	if l.UserID != "" {
		c, err := s.UpdateUser.authorized(ctx, maker, newPasswordFor(l.UserID))
		if err != nil {
			return nil, nil, broken(err)
		}
		return nil, c, broken(s.sameAdministrator(ctx, l))
	}
	c, err := s.CreateUser.authorized(ctx, maker, &CreateUserRequest{Role: l.Role})
	if err != nil {
		return nil, nil, broken(err)
	}
	if err := s.sameAdministrator(ctx, l); err != nil {
		return nil, nil, broken(err)
	}
	roles := make([]ProjectRole, 0, len(l.Projects))
	for _, p := range l.Projects {
		if _, err := s.db.Projects().GetByID(ctx, p.ProjectID); err != nil {
			return nil, nil, broken(lookupError(err, "project", "lookup project"))
		}
		roles = append(roles, ProjectRole{Project: p.ProjectID, Role: p.Role, EndsAt: p.EndsAt, HostTags: p.Hosts})
	}
	memberships, err := s.newMemberships(ctx, c, roles)
	return memberships, c, broken(err)
}

// sameAdministrator refuses the role of an administrator that nobody confirmed:
// it became one after the link was made.
func (s *Service) sameAdministrator(ctx context.Context, l *storage.AccountLink) error {
	slug := l.Role
	if l.UserID != "" {
		u, err := s.db.Users().GetByID(ctx, l.UserID)
		if err != nil {
			return userLookup(err, "lookup user")
		}
		slug = string(u.Role)
	} else if _, err := s.assignableRole(ctx, slug, false); err != nil {
		return err
	}
	role, err := s.loadRole(ctx, slug)
	if err != nil {
		return err
	}
	if check := linkCheck(l); check != nil && check(role) != nil {
		return Errorf(apierror.CodeConflict, "it is about an administrator now")
	}
	return nil
}

// linkCheck is roleCheck for the use of a link: who made it was asked then.
func linkCheck(l *storage.AccountLink) storage.RoleCheck {
	if l.Confirmed {
		return roleCheck(mayAll)
	}
	return roleCheck(mayOthers)
}

// broken makes a refusal a *brokenLink. A failed lookup stays what it is.
func broken(err error) error {
	switch KindOf(err) {
	case apierror.CodeForbidden, apierror.CodeUnauthenticated, apierror.CodeSessionRequired:
		return &brokenLink{LinkMakerLostRight, err}
	case apierror.CodeNotFound, apierror.CodeInvalidArgument, apierror.CodeConflict:
		return &brokenLink{LinkChanged, err}
	}
	return err
}

// projectRoles is how the activity log names memberships.
func projectRoles(memberships []storage.Membership) map[string]user.Role {
	out := map[string]user.Role{}
	for _, m := range memberships {
		out[m.ProjectID] = m.Role
	}
	return out
}
