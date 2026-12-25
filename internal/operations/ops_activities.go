package operations

import (
	"cmp"
	"context"
	"errors"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/storage"
)

// The activity log: a project's (activity:read to list, activity:export
// to download) and the server-wide one (global admins). What a caller
// sees is authz's answer: a project's rows to its members, the global
// (project-less) rows merged into a project's listing only as far as
// authz.SeesAllGlobalActivity allows, everything to a global admin.

// ListActivitiesRequest lists one project's activity, newest first.
// Filter is the parsed query (its ProjectID and IncludeGlobal are set
// by the operation); IncludeGlobal merges the project-less rows the
// caller may see; IncludeTotal adds a (capped) count.
type ListActivitiesRequest struct {
	Project       string                 `json:"project"`
	Filter        storage.ActivityFilter `json:"-"`
	IncludeGlobal bool                   `json:"include_global,omitempty"`
	IncludeTotal  bool                   `json:"include_total,omitempty"`
}

func (r *ListActivitiesRequest) scope() Scope { return Scope{Project: r.Project} }

// ListAllActivitiesRequest lists the server-wide log. Filter is used
// as given: a nil ProjectID is every row, "" the project-less ones.
type ListAllActivitiesRequest struct {
	Filter       storage.ActivityFilter `json:"-"`
	IncludeTotal bool                   `json:"include_total,omitempty"`
}

func (r *ListAllActivitiesRequest) scope() Scope { return Scope{Global: true} }

// ActivityPage is one page of activity rows.
type ActivityPage struct {
	Items      []*storage.Activity
	NextCursor string
	// Total is set when asked for and counted; TotalCapped marks a
	// count that stopped at storage.ActivityCountCap.
	Total       *int64
	TotalCapped bool
}

// ExportActivitiesRequest downloads one project's activity (Project
// set) or the server-wide log (ExportAllActivities) as jsonl or csv.
type ExportActivitiesRequest struct {
	Project       string                 `json:"project"`
	Filter        storage.ActivityFilter `json:"-"`
	IncludeGlobal bool                   `json:"include_global,omitempty"`
	Format        string                 `json:"format"`
}

func (r *ExportActivitiesRequest) scope() Scope { return Scope{Project: r.Project} }

// ExportAllActivitiesRequest is ExportActivitiesRequest for the
// server-wide log.
type ExportAllActivitiesRequest struct {
	Filter storage.ActivityFilter `json:"-"`
	Format string                 `json:"format"`
}

func (r *ExportAllActivitiesRequest) scope() Scope { return Scope{Global: true} }

// ActivityExport streams the rows of an authorized export page by
// page; the adapter writes them in Format.
type ActivityExport struct {
	Format string
	db     *storage.DB
	reach  storage.HostReach
	filter storage.ActivityFilter
	done   bool
}

// Next returns the next page, nil once every row has been returned.
func (e *ActivityExport) Next(ctx context.Context) ([]*storage.Activity, error) {
	if e.done {
		return nil, nil
	}
	page, cursor, err := e.db.Activities().List(ctx, e.reach, e.filter)
	if err != nil {
		e.done = true
		log.L.WarnContext(ctx, "activity export broke off", "error", err.Error())
		return nil, listError("read activities", err)
	}
	if err := nameActors(ctx, e.db, page); err != nil {
		e.done = true
		return nil, err
	}
	e.filter.Cursor = cursor
	e.done = cursor == ""
	return page, nil
}

func exportAudit() *AuditSpec {
	return &AuditSpec{Category: storage.CategoryAdmin, Action: "activities.export"}
}

func (s *Service) registerActivities() {
	s.ListActivities = define(s, Spec{Name: "list_activities", Action: authz.ActivityRead, Reach: ReachFiltered}, s.listActivities)
	s.ListAllActivities = define(s, Spec{Name: "list_all_activities", Action: authz.ActivityRead, Reach: ReachFiltered}, s.listAllActivities)
	s.ExportActivities = define(s, Spec{
		Name: "export_activities", Action: authz.ActivityExport, Reach: ReachFiltered, Audit: exportAudit(),
	}, s.exportActivities)
	s.ExportAllActivities = define(s, Spec{
		Name: "export_all_activities", Action: authz.ActivityExport, Reach: ReachFiltered, Audit: exportAudit(),
	}, s.exportAllActivities)
}

// projectFilter narrows f to the call's project and, when asked, the
// project-less rows the caller may see.
func (s *Service) projectFilter(ctx context.Context, c *Call, f storage.ActivityFilter, includeGlobal bool) (storage.ActivityFilter, error) {
	pid := c.Resource.ProjectID
	f.ProjectID = &pid
	// The rows without a project tell a limited token of other projects.
	f.IncludeGlobal = includeGlobal && !c.Caller.Limited()
	var err error
	if f.FullCommands, err = s.seesCommands(ctx, c); err != nil || !f.IncludeGlobal {
		return f, err
	}
	all, err := s.authz.SeesAllGlobalActivity(ctx, &c.Caller.Principal)
	if err != nil {
		return f, &Error{Kind: apierror.CodeInternal, Msg: "authorization lookup", Err: err}
	}
	if !all {
		f.GlobalActor = c.Caller.UserID
	}
	return f, nil
}

func (s *Service) listActivities(ctx context.Context, c *Call, req *ListActivitiesRequest) (*ActivityPage, error) {
	f, err := s.projectFilter(ctx, c, req.Filter, req.IncludeGlobal)
	if err != nil {
		return nil, err
	}
	return s.activityPage(ctx, c, f, req.IncludeTotal)
}

func (s *Service) listAllActivities(ctx context.Context, c *Call, req *ListAllActivitiesRequest) (*ActivityPage, error) {
	f := req.Filter
	var err error
	if f.FullCommands, err = s.seesCommands(ctx, c); err != nil {
		return nil, err
	}
	return s.activityPage(ctx, c, f, req.IncludeTotal)
}

// nameActors sets the ActorName of rows: the username of a user and of the
// owner of an API token, the host's name of an agent. An actor that no
// longer exists keeps its id, and a row without one says what kind it was.
// The rows are ones the caller may read, and so may their names be.
func nameActors(ctx context.Context, db *storage.DB, rows []*storage.Activity) error {
	idOf := func(agents bool) func(*storage.Activity) string {
		return func(a *storage.Activity) string {
			if (a.ActorType == storage.ActorTypeAgent) != agents {
				return ""
			}
			return a.ActorUser
		}
	}
	users, err := db.Users().Names(ctx, distinct(rows, idOf(false)))
	if err != nil {
		return &Error{Kind: apierror.CodeInternal, Msg: "name users", Err: err}
	}
	hosts, err := db.Hosts().NamesByAgent(ctx, distinct(rows, idOf(true)))
	if err != nil {
		return &Error{Kind: apierror.CodeInternal, Msg: "name agents", Err: err}
	}
	for _, a := range rows {
		name := users[a.ActorUser]
		if a.ActorType == storage.ActorTypeAgent {
			name = ""
			if a.ProjectID != nil {
				name = hosts[storage.AgentKey(*a.ProjectID, a.ActorUser)]
			}
		}
		a.ActorName = cmp.Or(name, a.ActorUser, a.ActorType)
	}
	return nil
}

// findActor lets f's actor be a username as well as an id.
func (s *Service) findActor(ctx context.Context, f *storage.ActivityFilter) error {
	if f.ActorUser == "" {
		return nil
	}
	u, err := s.db.Users().GetByUsername(ctx, f.ActorUser)
	if errors.Is(err, storage.ErrNotFound) {
		return nil
	}
	if err != nil {
		return &Error{Kind: apierror.CodeInternal, Msg: "find the actor", Err: err}
	}
	f.ActorUserID = u.ID
	return nil
}

func (s *Service) activityPage(ctx context.Context, c *Call, f storage.ActivityFilter, withTotal bool) (*ActivityPage, error) {
	f.Viewer = c.Caller.UserID
	if err := s.findActor(ctx, &f); err != nil {
		return nil, err
	}
	items, cursor, err := s.db.Activities().List(ctx, c.visible(), f)
	if err != nil {
		return nil, listError("list activities", err)
	}
	if err := nameActors(ctx, s.db, items); err != nil {
		return nil, err
	}
	page := &ActivityPage{Items: items, NextCursor: cursor}
	if withTotal {
		if total, capped, err := s.db.Activities().Count(ctx, c.visible(), f); err == nil {
			page.Total, page.TotalCapped = &total, capped
		}
	}
	return page, nil
}

func (s *Service) exportActivities(ctx context.Context, c *Call, req *ExportActivitiesRequest) (*ActivityExport, error) {
	f, err := s.projectFilter(ctx, c, req.Filter, req.IncludeGlobal)
	if err != nil {
		return nil, err
	}
	return s.export(ctx, c, f, req.Format, c.Resource.ProjectID)
}

func (s *Service) exportAllActivities(ctx context.Context, c *Call, req *ExportAllActivitiesRequest) (*ActivityExport, error) {
	f := req.Filter
	var err error
	if f.FullCommands, err = s.seesCommands(ctx, c); err != nil {
		return nil, err
	}
	return s.export(ctx, c, f, req.Format, "")
}

// export validates the format, describes the export on the call's
// activity row and returns the pager. Pages are the largest a list
// allows; their cursors are self-contained.
func (s *Service) export(ctx context.Context, c *Call, f storage.ActivityFilter, format, projectID string) (*ActivityExport, error) {
	if format != "jsonl" && format != "csv" {
		return nil, Errorf(apierror.CodeInvalidArgument, "format must be jsonl or csv")
	}
	target := projectID
	if target == "" {
		target = "all"
	}
	c.setTarget("activities", target, target)
	for k, v := range map[string]any{
		"format":      format,
		"from":        nullableTime(f.From),
		"to":          nullableTime(f.To),
		"categories":  f.Categories,
		"actions":     f.Actions,
		"actor_types": f.ActorTypes,
		"actor":       f.ActorUser,
		"outcome":     f.Outcome,
		"session_id":  f.SessionID,
	} {
		c.setMeta(k, v)
	}
	if f.FullCommands && f.Search != "" {
		c.setMeta("searched", true) // for what may be only in a complete command
	} else {
		c.setMeta("search", f.Search)
	}
	if err := s.findActor(ctx, &f); err != nil {
		return nil, err
	}
	f.Limit, f.Viewer = storage.MaxActivityListLimit, c.Caller.UserID
	return &ActivityExport{Format: format, db: s.db, reach: c.visible(), filter: f}, nil
}

func nullableTime(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t.UTC().Format(time.RFC3339Nano)
}
