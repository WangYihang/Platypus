package operations

import (
	"context"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/storage"
)

// ListProjectsRequest lists the projects the caller can see.
type ListProjectsRequest struct {
	Cursor string `json:"cursor,omitempty" jsonschema:"Opaque cursor from a previous next_cursor."`
	Limit  int    `json:"limit,omitempty" jsonschema:"Page size (default 100, at most 500)."`
}

func (*ListProjectsRequest) scope() Scope { return Scope{} }

// Project is one project in a listing.
type Project struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Slug      string    `json:"slug"`
	CreatedAt time.Time `json:"created_at"`
	// Approved hosts, and those of them online. Absent for a project whose
	// hosts the caller may not read.
	HostCount   *int `json:"host_count,omitempty"`
	OnlineCount *int `json:"online_count,omitempty"`
	// Row is the storage row, for adapters that render more fields.
	Row *storage.Project `json:"-"`
}

// ListProjectsResult is a page of projects.
type ListProjectsResult struct {
	Projects   []Project `json:"projects"`
	NextCursor string    `json:"next_cursor,omitempty" jsonschema:"Pass as cursor for the next page; absent on the last page."`
	Total      int       `json:"total"`
}

var projectPages = pageBounds{def: 100, max: 500}

func (s *Service) registerProjects() {
	s.ListProjects = define(s, Spec{
		Name:   "list_projects",
		Action: authz.Authenticated,
		Reach:  ReachRefused, // the listing is filtered by membership
		Audit:  &AuditSpec{Category: storage.CategoryProject, Action: "project.list", Reads: true},
	}, s.listProjects)
}

func (s *Service) listProjects(ctx context.Context, c *Call, req *ListProjectsRequest) (*ListProjectsResult, error) {
	rows, err := s.authz.Projects(ctx, &c.Caller.Principal)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "list projects", Err: err}
	}
	pageRows, next, err := page(rows, req.Cursor, req.Limit, projectPages, c.Caller.Origin.bounded())
	if err != nil {
		return nil, err
	}
	readable, err := s.authz.VisibleProjects(ctx, &c.Caller.Principal, authz.HostsRead)
	if err != nil {
		return nil, fromAuthz(err)
	}
	counts, err := s.db.Hosts().CountByProject(ctx, readable, time.Now().Add(-HostOnlineWindow))
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "count hosts", Err: err}
	}
	out := &ListProjectsResult{Projects: make([]Project, 0, len(pageRows)), NextCursor: next, Total: len(rows)}
	for _, p := range pageRows {
		view := Project{ID: p.ID, Name: p.Name, Slug: p.Slug, CreatedAt: p.CreatedAt, Row: p}
		if n, ok := counts[p.ID]; ok {
			view.HostCount, view.OnlineCount = &n.Hosts, &n.Online
		}
		out.Projects = append(out.Projects, view)
	}
	return out, nil
}
