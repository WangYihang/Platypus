package authz

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/WangYihang/Platypus/internal/storage"
)

// Access to chosen hosts of a project, by tag (docs/design/access-by-tag.md).

// Access is what comes with a yes: as whom the hosts are used, and which hosts
// the caller may know of. The zero value is no answer.
type Access struct {
	As    HostUser
	Hosts storage.HostReach
}

// whole is the access of somebody without a limit to chosen hosts.
func whole(as HostUser) Access { return Access{As: as, Hosts: storage.AllHosts()} }

func wholeAs(as HostUser, err error) (Access, error) {
	if err != nil {
		return Access{}, err
	}
	return whole(as), nil
}

// ErrHostLimit is an ErrForbidden for somebody with a limit to chosen hosts,
// for what is about the whole project.
var ErrHostLimit = fmt.Errorf("%w: with a limit to chosen hosts", ErrForbidden)

// wholeProject are the permissions that do not count with a limit: what they
// give is about every host, or could widen the limit.
var wholeProject = []Action{ProjectsSettings, ProjectsSecrets, ProjectsPKI, HostsEnroll, InventoryPolicy, AlertsManage}

// NotForChosenHosts refuses what covers every host of a project to somebody
// with a limit.
func NotForChosenHosts() error {
	return deny(ErrHostLimit, "you see only some of the hosts of this project, and this is about all of them")
}

// within is the access of a member who may do action.
func within(as HostUser, m *storage.Membership, action Action) (Access, error) {
	if len(m.Hosts) > 0 && slices.Contains(wholeProject, action) {
		return Access{}, NotForChosenHosts()
	}
	return Access{As: as, Hosts: storage.LimitedHosts(map[string]storage.HostLimit{m.ProjectID: m.Hosts})}, nil
}

// owns is owns, and answers for a host or an object that the caller does not
// reach as for one of another project.
func (a *Authorizer) owns(ctx context.Context, reach storage.HostReach, res Resource) error {
	if err := owns(res); err != nil || !reach.Limited() {
		return err
	}
	var ids []string
	for _, h := range res.Hosts {
		ids = append(ids, h.ID)
	}
	for _, o := range res.Owned {
		ids = append(ids, o.HostIDs...)
	}
	reached, err := a.roles.Reached(ctx, reach, ids...)
	if err != nil {
		return err
	}
	for _, h := range res.Hosts {
		if !reached[h.ID] {
			return notInProject(res, h)
		}
	}
	for _, o := range res.Owned {
		hidden := slices.ContainsFunc(o.HostIDs, func(id string) bool { return !reached[id] })
		if hidden || (len(o.HostIDs) == 0 && !o.NoHost) {
			return deny(ErrNotFound, "%s not found", o.Kind)
		}
	}
	return nil
}

// Reach is which hosts p may know of in all projects, for what spans them.
func (a *Authorizer) Reach(ctx context.Context, p *Principal) (storage.HostReach, error) {
	switch {
	case !p.authenticated():
		return storage.HostReach{}, nil
	case p.Grant != nil, p.Agent != nil, p.IsGlobalAdmin():
		return storage.AllHosts(), nil
	}
	memberships, err := a.db.Projects().MembershipsOf(ctx, p.UserID)
	if err != nil {
		return storage.HostReach{}, fmt.Errorf("project member lookup: %w", err)
	}
	limits := map[string]storage.HostLimit{}
	for _, m := range memberships {
		limits[m.ProjectID] = m.Hosts
	}
	return storage.LimitedHosts(limits), nil
}

// own is the access of what p does with their own account.
func (a *Authorizer) own(ctx context.Context, p *Principal) (Access, error) {
	reach, err := a.Reach(ctx, p)
	return Access{Hosts: reach}, err
}

// reachesAsMuch refuses p, who changes the access of somebody in a project from
// outside of it, to give or change one that reaches hosts p does not.
func (a *Authorizer) reachesAsMuch(ctx context.Context, p *Principal, projectID string, given storage.HostLimit) error {
	if p.IsGlobalAdmin() {
		return nil
	}
	m, err := a.roles.Member(ctx, projectID, p.UserID)
	if errors.Is(err, storage.ErrNotFound) {
		return nil // whether they hold the permissions says it all
	}
	if err != nil {
		return fmt.Errorf("project member lookup: %w", err)
	}
	if !given.Within(m.Hosts) {
		return deny(ErrHostLimit, "you see only some of the hosts of a project that this is about, and it reaches more")
	}
	return nil
}
