package api

import (
	"context"

	"github.com/WangYihang/Platypus/internal/user"
)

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
