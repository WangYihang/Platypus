package authz

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/WangYihang/Platypus/internal/storage"
)

// Projects are those p is in: every one for a global admin, else those with
// a membership, and for a token only those within its limits.
func (a *Authorizer) Projects(ctx context.Context, p *Principal) ([]*storage.Project, error) {
	projects, err := a.db.Projects().ListForUser(ctx, p.UserID, p.Role)
	if err != nil {
		return nil, fmt.Errorf("list projects: %w", err)
	}
	return slices.DeleteFunc(projects, func(pr *storage.Project) bool { return !p.reaches(pr.ID) }), nil
}

// sees is projectAllows as a yes or no, for a project that p is in.
func (a *Authorizer) sees(ctx context.Context, p *Principal, action Action, projectID string) (bool, error) {
	if action == Authenticated || p.IsGlobalAdmin() {
		return true, nil
	}
	_, err := a.projectAllows(ctx, p, action, projectID)
	if _, denied := errors.AsType[*Denied](err); denied {
		return false, nil
	}
	return err == nil, err
}

// VisibleProjects returns the ids of the projects on which p may
// perform action, for operations that span projects (a list, a host
// looked up by name). Same rules as Authorize.
func (a *Authorizer) VisibleProjects(ctx context.Context, p *Principal, action Action) ([]string, error) {
	if !p.authenticated() {
		return nil, deny(ErrUnauthenticated, "unauthenticated")
	}
	if p.Grant != nil {
		if action != p.Grant.Action {
			return nil, nil
		}
		return []string{p.Grant.ProjectID}, nil
	}
	if p.Agent != nil {
		return nil, nil
	}
	if err := mustSetUp(p, action); err != nil {
		return nil, err
	}
	if scoped(action) && p.lacks(string(action)) {
		return nil, nil
	}
	projects, err := a.Projects(ctx, p)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(projects))
	for _, pr := range projects {
		sees, err := a.sees(ctx, p, action, pr.ID)
		if err != nil {
			return nil, err
		}
		if sees {
			out = append(out, pr.ID)
		}
	}
	if len(out) > 0 {
		a.noteUse(p, action, Resource{})
	}
	return out, nil
}

// CanSee is the visibility answer for an event that /notify pushes about res, a
// project or hosts of one: whether p may perform action, a read, there, so a yes
// is a use. on is for who sees some of the hosts. A denial or a failed lookup is
// false.
func (a *Authorizer) CanSee(ctx context.Context, p *Principal, action Action, res Resource, on EventHosts) bool {
	may, err := a.decide(ctx, p, action, res)
	if err != nil {
		return false
	}
	if may.Hosts.Limited() {
		if on.Whole {
			return false
		}
		if on.BulkTaskID != "" {
			if seen, err := a.db.BulkTasks().Shows(ctx, may.Hosts, on.BulkTaskID); err != nil || !seen {
				return false
			}
		}
	}
	a.noteUse(p, action, res)
	return true
}

// EventHosts is about which hosts an event is that names none.
type EventHosts struct {
	// Whole: about all of the project, or it is not known.
	Whole bool
	// BulkTaskID: about those of this bulk task.
	BulkTaskID string
}
