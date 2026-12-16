package api

import (
	"context"

	"gopkg.in/olahol/melody.v1"

	"github.com/WangYihang/Platypus/internal/user"
)

// notifyPrincipalKey is the melody session key holding the *Principal
// a /notify connection authenticated as. Absent for the legacy
// single-secret token, which names no user.
const notifyPrincipalKey = "platypus.notify.principal"

// notifySessionPrincipal returns the principal a /notify session
// authenticated as, or nil.
func notifySessionPrincipal(s *melody.Session) *Principal {
	if s == nil {
		return nil
	}
	v, ok := s.Get(notifyPrincipalKey)
	if !ok {
		return nil
	}
	p, _ := v.(*Principal)
	return p
}

// CanReadProject reports whether p may read project projectID: the
// rule RequireProjectRole(pid, viewer) applies to GET
// /projects/:pid/hosts (a global admin, or a member whose role holds
// every viewer permission). A token bound to another project, and a
// nil principal, may not. Lookup errors deny.
func (r *RBAC) CanReadProject(ctx context.Context, p *Principal, projectID string) bool {
	if p == nil || r.storage == nil || (p.ProjectID != "" && p.ProjectID != projectID) {
		return false
	}
	if p.IsGlobalAdmin() {
		return true
	}
	role, err := r.storage.Projects().MemberRole(ctx, projectID, p.UserID)
	if err != nil {
		// storage.ErrNotFound: not a member. Anything else: deny too.
		return false
	}
	ok, err := r.roleHasAllOf(ctx, string(role), string(user.RoleViewer))
	return err == nil && ok
}
