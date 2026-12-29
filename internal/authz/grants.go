package authz

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
)

// holdsServerGrants checks what a Server action hands out or acts over:
// Grants in p's global role, ProjectGrants in its role in each project.
func (a *Authorizer) holdsServerGrants(ctx context.Context, p *Principal, res Resource) error {
	if res.OverGlobalAdmin && !p.IsGlobalAdmin() {
		return deny(ErrForbidden, "cannot make or change a global admin: a role you do not hold")
	}
	if err := a.holdsGrants(ctx, p, "", res.Grants, nil); err != nil {
		return err
	}
	for _, pid := range slices.Sorted(maps.Keys(res.ProjectGrants)) {
		g := res.ProjectGrants[pid]
		if err := a.holdsGrants(ctx, p, pid, g.Given, []time.Time{g.EndsAt}); err != nil {
			return err
		}
		if err := a.reachesAsMuch(ctx, p, pid, g.Hosts); err != nil {
			return err
		}
	}
	return nil
}

// holdsGrants checks that p holds everything in given: in its global role
// when projectID is empty, else in its role in the project, and for a token
// in its scopes too. A global admin holds everything its token's scopes allow.
// An end that p's membership has must not be before any of ends.
func (a *Authorizer) holdsGrants(ctx context.Context, p *Principal, projectID string, given Given, ends []time.Time) error {
	if len(given.Permissions) == 0 && len(ends) == 0 { // a role without permissions has an end too
		return nil
	}
	for _, perm := range given.Permissions {
		if p.lacks(perm) {
			return notHeld(perm)
		}
	}
	if p.IsGlobalAdmin() {
		return nil
	}
	role := string(p.Role)
	if projectID != "" {
		m, err := a.roles.Member(ctx, projectID, p.UserID)
		switch {
		case errors.Is(err, storage.ErrNotFound):
			role = ""
		case err != nil:
			return fmt.Errorf("project member lookup: %w", err)
		case slices.ContainsFunc(ends, func(end time.Time) bool { return outlasts(end, m.EndsAt) }):
			return deny(ErrForbidden, "your own access to this project ends before that: you cannot give or change what lasts longer")
		default:
			role = string(m.Role)
		}
	}
	return a.roleGives(ctx, role, given)
}

// roleGives checks that whoever has role may give given.
func (a *Authorizer) roleGives(ctx context.Context, role string, given Given) error {
	for _, perm := range given.Permissions {
		ok, err := a.roleHolds(ctx, role, Action(perm))
		if err != nil {
			return err
		}
		if !ok {
			return notHeld(perm)
		}
	}
	own, err := a.roles.HostUser(ctx, role)
	if err != nil {
		return fmt.Errorf("role lookup: %w", err)
	}
	return mayGiveHostUsers(own, given.HostUsers)
}

func notHeld(perm string) error {
	return &Denied{Kind: ErrForbidden, Msg: "cannot grant permission " + perm + " you do not hold", Permission: Action(perm)}
}

// outlasts reports whether end is later than own; zero is never.
func outlasts(end, own time.Time) bool {
	return !own.IsZero() && (end.IsZero() || end.After(own))
}

// HeldIn returns which of perms p may use: a server permission anywhere,
// any other in the project, so none of those without one but ActivityRead,
// which without one is about the log of the whole server. It is what
// Authorize says of each, for a UI that offers only what will work.
func (a *Authorizer) HeldIn(ctx context.Context, p *Principal, projectID string, perms []string) ([]string, error) {
	var held []string
	for _, perm := range perms {
		action := Action(perm)
		res := Resource{ProjectID: projectID, Server: serverAction(action)}
		if projectID == "" && action == ActivityRead {
			res = Resource{Global: true}
		}
		ok, err := a.Can(ctx, p, action, res)
		if err != nil {
			return nil, err
		}
		if ok {
			held = append(held, perm)
		}
	}
	return held, nil
}

// HeldPermissions returns every permission p's user holds somewhere:
// those of its global role and of its role in each project it is a
// member of (a global admin: the builtin admin role's). It caps what
// a personal access token may be issued with; Authorize still judges
// each use against the role in the project used.
func (a *Authorizer) HeldPermissions(ctx context.Context, p *Principal) ([]string, error) {
	if p == nil || p.UserID == "" {
		return nil, nil
	}
	perms, err := a.rolePermissions(ctx, string(p.Role))
	if err != nil || p.IsGlobalAdmin() {
		return perms, err
	}
	projects, err := a.Projects(ctx, p)
	if err != nil {
		return nil, err
	}
	out := slices.Clone(perms)
	for _, pr := range projects {
		perms, err := a.memberPermissions(ctx, pr.ID, p.UserID)
		if err != nil {
			return nil, err
		}
		for _, perm := range perms {
			if !slices.Contains(out, perm) {
				out = append(out, perm)
			}
		}
	}
	return out, nil
}

// memberPermissions are those that a user has in a project: none if they are
// not in it, and with a limit to chosen hosts none about all of them.
func (a *Authorizer) memberPermissions(ctx context.Context, projectID, userID string) ([]string, error) {
	m, err := a.db.Projects().Member(ctx, projectID, userID)
	if errors.Is(err, storage.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("project member lookup: %w", err)
	}
	perms, err := a.rolePermissions(ctx, string(m.Role))
	if err != nil || len(m.Hosts) == 0 {
		return perms, err
	}
	return slices.DeleteFunc(slices.Clone(perms), func(perm string) bool { return slices.Contains(wholeProject, Action(perm)) }), nil
}

// rolePermissions is what role slug gives: none for an empty or unknown slug,
// and no plugins:manage with a user of the hosts (hostUserFor).
func (a *Authorizer) rolePermissions(ctx context.Context, slug string) ([]string, error) {
	if slug == "" {
		return nil, nil
	}
	r, err := a.db.Roles().Get(ctx, slug)
	if errors.Is(err, storage.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("role lookup: %w", err)
	}
	if r.HostUser != "" {
		return slices.DeleteFunc(r.Permissions, func(p string) bool { return p == string(PluginsManage) }), nil
	}
	return r.Permissions, nil
}

// RoleHasAllOf reports whether the role userRole holds every
// permission of minRole: the "permission superset" rule that compares
// a custom role with a builtin one (a server-wide resource needs every
// permission of the builtin admin role). Unknown roles fail closed.
// RecordingsReadInput does not count: roles from before it do not get it, and
// must not lose the pages that this rule is for.
func RoleHasAllOf(ctx context.Context, db *storage.DB, userRole, minRole string) (bool, error) {
	if userRole == "" {
		return false, nil
	}
	minR, err := db.Roles().Get(ctx, minRole)
	if err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			return false, nil
		}
		return false, err
	}
	for _, perm := range minR.Permissions {
		if perm == string(RecordingsReadInput) {
			continue
		}
		ok, err := db.Roles().HasPermission(ctx, userRole, perm)
		if err != nil {
			return false, err
		}
		if !ok {
			return false, nil
		}
	}
	return true, nil
}
