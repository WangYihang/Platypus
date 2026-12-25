package operations

import (
	"context"
	"errors"
	"slices"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/inspections"
	"github.com/WangYihang/Platypus/internal/sentence"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Inspections. internal/inspections does the runs; these keep the
// inspections, start runs and read what they found. Results are shown only
// for the checks whose source the caller may read (inspections.Check.Reads).

// MaxInspections is how many a project may have. Each run has a row per
// host.
const MaxInspections = 20

// maxGoneHosts is how many of the hosts that left are named.
const maxGoneHosts = 20

// States of a run.
const (
	inspectionRunning  = "running"
	inspectionFinished = "finished"
	inspectionGivenUp  = "failed"
)

// ListInspectionsRequest lists a project's inspections, the oldest first.
type ListInspectionsRequest struct {
	Project string `json:"project" jsonschema:"Project id."`
	ListPage
}

func (r *ListInspectionsRequest) scope() Scope { return Scope{Project: r.Project} }

// InspectionView is an inspection as the API shows it.
type InspectionView struct {
	ID        string                    `json:"id"`
	ProjectID string                    `json:"project_id"`
	Name      string                    `json:"name"`
	Checks    []storage.InspectionCheck `json:"checks"`
	Scope     storage.AlertScope        `json:"scope"`
	// Schedule and NextRunAtMs are absent when it runs only by hand.
	Schedule    *storage.Schedule `json:"schedule,omitempty"`
	NextRunAtMs int64             `json:"next_run_at_ms,omitempty"`
	// OnlyNewFailures: channels hear only of runs in which something fails
	// that did not fail before.
	OnlyNewFailures bool   `json:"only_new_failures"`
	CreatedAtMs     int64  `json:"created_at_ms"`
	UpdatedAtMs     int64  `json:"updated_at_ms"`
	UpdatedBy       string `json:"updated_by,omitempty"`
	UpdatedByName   string `json:"updated_by_name,omitempty"`
	// LastRun is absent before the first.
	LastRun *InspectionRunView `json:"last_run,omitempty"`
}

// InspectionsPage is one page of inspections.
type InspectionsPage struct {
	Inspections []InspectionView `json:"inspections"`
	NextCursor  string           `json:"next_cursor,omitempty"`
}

// InspectionRunView is a run of an inspection.
type InspectionRunView struct {
	ID           string `json:"id"`
	InspectionID string `json:"inspection_id"`
	// Name, Checks and Scope are the inspection's as they were.
	Name  string             `json:"name"`
	Scope storage.AlertScope `json:"scope"`
	// State is failed when the run was given up; Error then says why, and
	// only some of the hosts have results.
	State       string `json:"state" enums:"running,finished,failed" jsonschema:"running, finished, or failed: it was given up, see error, and not every host has results."`
	Error       string `json:"error,omitempty"`
	StartedAtMs int64  `json:"started_at_ms"`
	// StartedBy is absent when the schedule did.
	StartedBy     string `json:"started_by,omitempty" jsonschema:"Who started it, absent when the schedule did."`
	StartedByName string `json:"started_by_name,omitempty"`
	FinishedAtMs  int64  `json:"finished_at_ms,omitempty"`
	// Hosts it has looked at, so far while it runs.
	Hosts int `json:"hosts"`
	// HostsFailed have at least one check that failed. Absent while it
	// runs, and when some checks are hidden.
	HostsFailed *int `json:"hosts_failed,omitempty"`
	// Their counts are absent while it runs.
	Checks []InspectionRunCheck `json:"checks"`
	// HiddenChecks are left out, because the caller may not read what they
	// judge.
	HiddenChecks int `json:"hidden_checks" jsonschema:"Checks left out because you may not read what they judge."`
	// PreviousRunID is the run it is compared with, absent without one.
	PreviousRunID string `json:"previous_run_id,omitempty"`
}

// InspectionRunCheck is a check of a run with the number of hosts by result.
type InspectionRunCheck struct {
	storage.InspectionCheck
	// Counts is absent while the run is not finished.
	Counts *InspectionRunCounts `json:"counts,omitempty"`
}

// InspectionRunCounts are the hosts by the result of a check.
type InspectionRunCounts struct {
	Passed        int `json:"passed"`
	Failed        int `json:"failed"`
	Warning       int `json:"warning"`
	Unknown       int `json:"unknown"`
	NotApplicable int `json:"not_applicable"`
	NewlyFailed   int `json:"newly_failed"`
	Fixed         int `json:"fixed"`
}

// InspectionRunDetail is a run with what the one before had and it has not.
type InspectionRunDetail struct {
	InspectionRunView
	PreviousStartedAtMs int64 `json:"previous_started_at_ms,omitempty"`
	// GoneChecks were in the run before.
	GoneChecks []string `json:"gone_checks,omitempty" enums:"ssh_logins,ssh_keys,ssh_server,sudo,persistence,containers,credential_files,exposed_services,certificates,allowed_ports,disk,hardware,updates,package_sources,changed_files"`
	// GoneHosts are the first names of the GoneHostsTotal hosts that were in
	// the run before.
	GoneHosts      []string `json:"gone_hosts,omitempty"`
	GoneHostsTotal int      `json:"gone_hosts_total,omitempty"`
}

// InspectionRequest names an inspection of a project.
type InspectionRequest struct {
	Project string
	ID      string
}

func (r *InspectionRequest) scope() Scope {
	return Scope{Project: r.Project, Object: &ObjectRef{Kind: ObjectInspection, ID: r.ID}}
}

// InspectionFields are what a user chooses of an inspection. In a change,
// absent fields stay; Checks, Scope and Schedule are replaced as a whole.
type InspectionFields struct {
	Name   *string                    `json:"name,omitempty"`
	Checks *[]storage.InspectionCheck `json:"checks,omitempty"`
	Scope  *storage.AlertScope        `json:"scope,omitempty"`
	// Schedule is {} to run it only by hand.
	Schedule        *storage.Schedule `json:"schedule,omitempty"`
	OnlyNewFailures *bool             `json:"only_new_failures,omitempty"`
}

// CreateInspectionRequest adds an inspection.
type CreateInspectionRequest struct {
	Project string
	InspectionFields
}

func (r *CreateInspectionRequest) scope() Scope { return Scope{Project: r.Project} }

// UpdateInspectionRequest changes one.
type UpdateInspectionRequest struct {
	InspectionRequest
	InspectionFields
}

// DeletedInspection is the answer to deleting one.
type DeletedInspection struct {
	Deleted bool `json:"deleted"`
}

// ListInspectionRunsRequest lists the runs of an inspection, the latest
// first.
type ListInspectionRunsRequest struct {
	Project      string `json:"project" jsonschema:"Project id."`
	InspectionID string `json:"inspection_id" jsonschema:"Inspection id, as in list_inspections."`
	ListPage
}

func (r *ListInspectionRunsRequest) scope() Scope {
	return Scope{Project: r.Project, Object: &ObjectRef{Kind: ObjectInspection, ID: r.InspectionID}}
}

// InspectionRunsPage is one page of runs.
type InspectionRunsPage struct {
	Runs       []InspectionRunView `json:"runs"`
	NextCursor string              `json:"next_cursor,omitempty"`
}

// InspectionRunRequest names a run.
type InspectionRunRequest struct {
	Project string `json:"project" jsonschema:"Project id."`
	ID      string `json:"id" jsonschema:"Run id, as in list_inspection_runs."`
}

func (r *InspectionRunRequest) scope() Scope {
	return Scope{Project: r.Project, Object: &ObjectRef{Kind: ObjectInspectionRun, ID: r.ID}}
}

// InspectionResultsRequest lists the results of a run by host and check.
type InspectionResultsRequest struct {
	InspectionRunRequest
	Result string `json:"result,omitempty" jsonschema:"Only these results, separated by commas: failed, warning, unknown, passed, not_applicable. Default: all."`
	Check  string `json:"check,omitempty" jsonschema:"Only these checks, separated by commas, as in the run."`
	Change string `json:"change,omitempty" jsonschema:"Only what differs like this from the run before, separated by commas: newly_failed, still_failing, fixed, no_longer_known, first (the run before had not this check or host)."`
	HostID string `json:"host_id,omitempty" jsonschema:"Only this host."`
	Query  string `json:"q,omitempty" jsonschema:"Only hosts whose name contains this."`
	ListPage
}

// InspectionResultView is the result of a check on a host.
type InspectionResultView struct {
	HostID string `json:"host_id"`
	// Hostname is what the host was called then.
	Hostname string `json:"hostname"`
	Check    string `json:"check" enums:"ssh_logins,ssh_keys,ssh_server,sudo,persistence,containers,credential_files,exposed_services,certificates,allowed_ports,disk,hardware,updates,package_sources,changed_files"`
	Result   string `json:"result" enums:"passed,failed,warning,unknown,not_applicable"`
	// Reason says why it is not known, or why there may be more.
	Reason string `json:"reason,omitempty"`
	// ReasonText is reason by code, for the web UI in other languages.
	ReasonText sentence.Text `json:"reason_text,omitempty"`
	// Findings are the first of FindingsTotal, the worst first.
	Findings      []storage.InspectionFinding `json:"findings"`
	FindingsTotal int                         `json:"findings_total"`
	// CollectedAtMs is when the data was collected; absent when it never
	// was.
	CollectedAtMs int64 `json:"collected_at_ms,omitempty"`
	// Previous is the result of the run before; absent when that had not
	// this check or host.
	Previous string `json:"previous,omitempty" enums:"passed,failed,warning,unknown,not_applicable"`
	Change   string `json:"change,omitempty" enums:"newly_failed,still_failing,fixed,no_longer_known,first"`
}

// InspectionResultsPage is one page of results.
type InspectionResultsPage struct {
	Results      []InspectionResultView `json:"results"`
	HiddenChecks int                    `json:"hidden_checks" jsonschema:"Checks left out because you may not read what they judge."`
	NextCursor   string                 `json:"next_cursor,omitempty"`
}

func (s *Service) registerInspections() {
	audit := func(action string, reads bool) *AuditSpec {
		return &AuditSpec{Category: storage.CategoryProject, Action: action, Reads: reads}
	}
	s.ListInspections = define(s, Spec{Name: "list_inspections", Action: authz.HostsRead, Reach: ReachFiltered, Audit: audit("inspection.list", true)}, s.listInspections)
	s.CreateInspection = define(s, Spec{
		Name: "create_inspection", Action: authz.AlertsManage, Reach: ReachRefused, SideEffect: Additive, Audit: audit("inspection.create", false),
	}, s.createInspection)
	s.UpdateInspection = define(s, Spec{
		Name: "update_inspection", Action: authz.AlertsManage, Reach: ReachRefused, SideEffect: Destructive, Audit: audit("inspection.update", false),
	}, s.updateInspection)
	s.DeleteInspection = define(s, Spec{
		Name: "delete_inspection", Action: authz.AlertsManage, Reach: ReachRefused, SideEffect: Destructive, Audit: audit("inspection.delete", false),
	}, s.deleteInspection)
	s.RunInspection = define(s, Spec{
		Name: "run_inspection", Action: authz.HostsScan, Reach: ReachRefused, SideEffect: Additive, RateLimited: true, Audit: audit("inspection.run", false),
	}, s.runInspection)
	s.ListInspectionRuns = define(s, Spec{Name: "list_inspection_runs", Action: authz.HostsRead, Reach: ReachFiltered, Audit: audit("inspection_run.list", true)}, s.listInspectionRuns)
	s.GetInspectionRun = define(s, Spec{Name: "get_inspection_run", Action: authz.HostsRead, Reach: ReachFiltered, Audit: audit("inspection_run.get", true)}, s.getInspectionRun)
	s.ListInspectionResults = define(s, Spec{
		Name: "list_inspection_results", Action: authz.HostsRead, Reach: ReachFiltered, Audit: audit("inspection_run.results", true),
	}, s.listInspectionResults)
	s.ExportInspectionResults = define(s, Spec{
		Name: "export_inspection_results", Action: authz.HostsRead, Reach: ReachFiltered, RateLimited: true, Audit: audit("inspection_run.export", false),
	}, s.exportInspectionResults)
}

// apply checks the fields and sets them on i.
func (f *InspectionFields) apply(ctx context.Context, s *Service, c *Call, i *storage.Inspection) error {
	if f.Name != nil {
		name, err := checkName(*f.Name)
		if err != nil {
			return err
		}
		i.Name = name
	}
	if f.Checks != nil {
		if err := s.setChecks(ctx, c, i, *f.Checks); err != nil {
			return err
		}
	}
	if f.Scope != nil {
		scope, err := checkAlertScope(*f.Scope)
		if err != nil {
			return err
		}
		i.Scope = scope
	}
	if f.OnlyNewFailures != nil {
		i.OnlyNewFailures = *f.OnlyNewFailures
	}
	if f.Schedule != nil {
		var err error
		i.Schedule, i.NextRunAt, err = nextRun(*f.Schedule, s.now())
		return err
	}
	return nil
}

// setChecks refuses a check from who may not read what it judges.
func (s *Service) setChecks(ctx context.Context, c *Call, i *storage.Inspection, wanted []storage.InspectionCheck) error {
	checks, err := inspections.Normalize(wanted)
	if err != nil {
		return Errorf(apierror.CodeInvalidArgument, "%v", err)
	}
	for _, p := range checks {
		if err := s.mayInProject(ctx, c.Caller, inspections.CheckOf(p.Check).Reads, c.Resource.ProjectID); err != nil {
			return fromAuthz(err)
		}
	}
	i.Checks = checks
	return nil
}

// visibleChecks are those of run whose source the caller may read.
func (s *Service) visibleChecks(ctx context.Context, c *Call, checks []storage.InspectionCheck) ([]string, error) {
	out := []string{}
	for _, p := range checks {
		// One of a newer server: this one cannot tell what it needs.
		check := inspections.CheckOf(p.Check)
		if check == nil {
			continue
		}
		ok, err := s.allowed(ctx, c, check.Reads)
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, p.Check)
		}
	}
	return out, nil
}

func (s *Service) listInspections(ctx context.Context, c *Call, req *ListInspectionsRequest) (*InspectionsPage, error) {
	page, err := req.page()
	if err != nil {
		return nil, err
	}
	c.visible() // for inspectionRunView, also when there is no run
	rows, next, err := s.db.Inspections().List(ctx, c.Resource.ProjectID, page)
	if err != nil {
		return nil, listError("list inspections", err)
	}
	last, err := s.db.Inspections().LatestRuns(ctx, distinct(rows, func(i *storage.Inspection) string { return i.ID }))
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "list the latest runs", Err: err}
	}
	names := map[string]string{}
	out := &InspectionsPage{Inspections: make([]InspectionView, len(rows)), NextCursor: next}
	for n, i := range rows {
		v := s.inspectionView(ctx, i, names)
		if run := last[i.ID]; run != nil {
			if v.LastRun, err = s.inspectionRunView(ctx, c, run, names); err != nil {
				return nil, err
			}
		}
		out.Inspections[n] = *v
	}
	return out, nil
}

func (s *Service) inspectionView(ctx context.Context, i *storage.Inspection, names map[string]string) *InspectionView {
	v := &InspectionView{
		ID: i.ID, ProjectID: i.ProjectID, Name: i.Name, Checks: i.Checks, Scope: i.Scope, NextRunAtMs: i.NextRunAt, OnlyNewFailures: i.OnlyNewFailures,
		CreatedAtMs: i.CreatedAt, UpdatedAtMs: i.UpdatedAt, UpdatedBy: i.UpdatedBy, UpdatedByName: s.username(ctx, i.UpdatedBy, names),
	}
	if i.Schedule.Every != "" {
		v.Schedule = &i.Schedule
	}
	return v
}

func (s *Service) inspectionRunView(ctx context.Context, c *Call, run *storage.InspectionRun, names map[string]string) (*InspectionRunView, error) {
	if err := s.db.Inspections().CountIn(ctx, c.visible(), run); err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "count what the run found", Err: err}
	}
	visible, err := s.visibleChecks(ctx, c, run.Checks)
	if err != nil {
		return nil, err
	}
	v := &InspectionRunView{
		ID: run.ID, InspectionID: run.InspectionID, Name: run.Name, Scope: run.Scope, State: inspectionRunning, Error: run.Error,
		StartedAtMs: run.StartedAt, StartedBy: run.StartedBy, StartedByName: s.username(ctx, run.StartedBy, names), FinishedAtMs: run.FinishedAt,
		Hosts: run.Hosts, Checks: []InspectionRunCheck{}, HiddenChecks: len(run.Checks) - len(visible), PreviousRunID: run.PreviousID,
	}
	ended := run.FinishedAt > 0
	switch {
	case run.Error != "":
		v.State = inspectionGivenUp
	case ended:
		v.State = inspectionFinished
	}
	if ended && v.HiddenChecks == 0 {
		v.HostsFailed = &run.HostsFailed
	}
	for _, p := range run.Checks {
		if !slices.Contains(visible, p.Check) {
			continue
		}
		check := InspectionRunCheck{InspectionCheck: p}
		if ended {
			n := run.Counts[p.Check]
			check.Counts = &InspectionRunCounts{
				Passed: run.Hosts - n.Failed - n.Warning - n.Unknown - n.NotApplicable,
				Failed: n.Failed, Warning: n.Warning, Unknown: n.Unknown, NotApplicable: n.NotApplicable, NewlyFailed: n.NewlyFailed, Fixed: n.Fixed,
			}
		}
		v.Checks = append(v.Checks, check)
	}
	return v, nil
}

func (s *Service) createInspection(ctx context.Context, c *Call, req *CreateInspectionRequest) (*InspectionView, error) {
	if req.Name == nil || req.Checks == nil {
		return nil, Errorf(apierror.CodeInvalidArgument, "name and checks are required")
	}
	i := &storage.Inspection{ProjectID: c.Resource.ProjectID}
	if err := req.apply(ctx, s, c, i); err != nil {
		return nil, err
	}
	err := s.db.Inspections().Create(ctx, i, MaxInspections, c.Caller.UserID, s.now())
	if errors.Is(err, storage.ErrTooManyInspections) {
		return nil, Errorf(apierror.CodeConflict, "the project has %d inspections, which is the most it may have: delete one first", MaxInspections)
	}
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "create inspection", Err: err}
	}
	c.setTarget("inspection", i.ID, i.Name)
	c.setMeta("inspection", req.InspectionFields)
	s.inspectionsChanged(c)
	return s.inspectionView(ctx, i, map[string]string{}), nil
}

func (s *Service) updateInspection(ctx context.Context, c *Call, req *UpdateInspectionRequest) (*InspectionView, error) {
	i := c.Object.(*storage.Inspection)
	c.setTarget("inspection", i.ID, i.Name)
	if req.InspectionFields == (InspectionFields{}) {
		return nil, Errorf(apierror.CodeInvalidArgument, "nothing to change")
	}
	if err := req.apply(ctx, s, c, i); err != nil {
		return nil, err
	}
	c.setMeta("changed", req.InspectionFields)
	if err := s.db.Inspections().Update(ctx, i, c.Caller.UserID, s.now()); err != nil {
		return nil, lookupError(err, ObjectInspection, "update inspection")
	}
	s.inspectionsChanged(c)
	return s.inspectionView(ctx, i, map[string]string{}), nil
}

func (s *Service) deleteInspection(ctx context.Context, c *Call, _ *InspectionRequest) (*DeletedInspection, error) {
	i := c.Object.(*storage.Inspection)
	c.setTarget("inspection", i.ID, i.Name)
	if err := s.db.Inspections().Delete(ctx, i.ID); err != nil {
		return nil, lookupError(err, ObjectInspection, "delete inspection")
	}
	s.inspectionsChanged(c)
	return &DeletedInspection{Deleted: true}, nil
}

func (s *Service) runInspection(ctx context.Context, c *Call, _ *InspectionRequest) (*InspectionRunView, error) {
	i := c.Object.(*storage.Inspection)
	c.setTarget("inspection", i.ID, i.Name)
	run, err := s.db.Inspections().StartRun(ctx, i, c.Caller.UserID, s.now())
	if errors.Is(err, storage.ErrInspectionRunning) {
		return nil, Errorf(apierror.CodeConflict, "the inspection is running already")
	}
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "start inspection", Err: err}
	}
	c.setMeta("run_id", run.ID)
	s.inspectionsChanged(c)
	return s.inspectionRunView(ctx, c, run, map[string]string{})
}

func (s *Service) inspectionsChanged(c *Call) {
	if s.hooks.InspectionsChanged != nil {
		s.hooks.InspectionsChanged(c.Resource.ProjectID)
	}
}

func (s *Service) listInspectionRuns(ctx context.Context, c *Call, req *ListInspectionRunsRequest) (*InspectionRunsPage, error) {
	page, err := req.page()
	if err != nil {
		return nil, err
	}
	c.visible() // for inspectionRunView, also when there is no run
	rows, next, err := s.db.Inspections().Runs(ctx, req.InspectionID, page)
	if err != nil {
		return nil, listError("list inspection runs", err)
	}
	names := map[string]string{}
	out := &InspectionRunsPage{Runs: make([]InspectionRunView, len(rows)), NextCursor: next}
	for i, run := range rows {
		v, err := s.inspectionRunView(ctx, c, run, names)
		if err != nil {
			return nil, err
		}
		out.Runs[i] = *v
	}
	return out, nil
}

func (s *Service) getInspectionRun(ctx context.Context, c *Call, _ *InspectionRunRequest) (*InspectionRunDetail, error) {
	run := c.Object.(*storage.InspectionRun)
	v, err := s.inspectionRunView(ctx, c, run, map[string]string{})
	if err != nil {
		return nil, err
	}
	out := &InspectionRunDetail{InspectionRunView: *v}
	prev, err := s.db.Inspections().PreviousRun(ctx, run)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "read the run before", Err: err}
	}
	if prev == nil {
		out.PreviousRunID = ""
		return out, nil
	}
	out.PreviousStartedAtMs = prev.StartedAt
	for _, p := range prev.Checks {
		if !slices.ContainsFunc(run.Checks, func(o storage.InspectionCheck) bool { return o.Check == p.Check }) {
			out.GoneChecks = append(out.GoneChecks, p.Check)
		}
	}
	// Until it has looked at all, nobody knows which are gone.
	if run.FinishedAt > 0 {
		if out.GoneHosts, out.GoneHostsTotal, err = s.db.Inspections().GoneHosts(ctx, c.visible(), run, maxGoneHosts); err != nil {
			return nil, &Error{Kind: apierror.CodeInternal, Msg: "list the hosts that are gone", Err: err}
		}
	}
	return out, nil
}

// inspectionFilter is what req asks for among what the caller may read, and
// how many checks that leaves out.
func (s *Service) inspectionFilter(ctx context.Context, c *Call, req *InspectionResultsRequest) (f storage.InspectionFilter, hidden int, err error) {
	run := c.Object.(*storage.InspectionRun)
	f = storage.InspectionFilter{HostID: req.HostID, Query: req.Query}
	if f.PageOpts, err = req.page(); err != nil {
		return f, 0, err
	}
	if f.Results, err = oneOf("result", req.Result, storage.InspectionResults); err != nil {
		return f, 0, err
	}
	if f.Changes, err = oneOf("change", req.Change, storage.InspectionChanges); err != nil {
		return f, 0, err
	}
	checks, err := oneOf("check", req.Check, inspections.IDs())
	if err != nil {
		return f, 0, err
	}
	if f.Checks, err = s.visibleChecks(ctx, c, run.Checks); err != nil {
		return f, 0, err
	}
	hidden = len(run.Checks) - len(f.Checks)
	if checks != nil {
		f.Checks = slices.DeleteFunc(f.Checks, func(id string) bool { return !slices.Contains(checks, id) })
	}
	return f, hidden, nil
}

func (s *Service) listInspectionResults(ctx context.Context, c *Call, req *InspectionResultsRequest) (*InspectionResultsPage, error) {
	f, hidden, err := s.inspectionFilter(ctx, c, req)
	if err != nil {
		return nil, err
	}
	rows, next, err := s.db.Inspections().Results(ctx, c.visible(), c.Object.(*storage.InspectionRun), f)
	if err != nil {
		return nil, listError("list inspection results", err)
	}
	return &InspectionResultsPage{Results: inspectionResultViews(rows), HiddenChecks: hidden, NextCursor: next}, nil
}

func inspectionResultViews(rows []*storage.InspectionResultRow) []InspectionResultView {
	out := make([]InspectionResultView, len(rows))
	for i, r := range rows {
		out[i] = InspectionResultView{
			HostID: r.HostID, Hostname: r.Hostname, Check: r.Check, Result: r.Result, Reason: r.Reason, ReasonText: r.ReasonText,
			Findings: r.Findings, FindingsTotal: r.Total, Previous: r.Previous, Change: r.Change,
		}
		if r.Findings == nil {
			out[i].Findings = []storage.InspectionFinding{}
		}
		if check := inspections.CheckOf(r.Check); check != nil {
			out[i].CollectedAtMs = r.Collected[check.Kind] * 1000
		}
	}
	return out
}

// InspectionExport is an authorized export of a run's results, read page by
// page so that none is left out and not all are in memory.
type InspectionExport struct {
	RunID        string
	StartedAtMs  int64
	HiddenChecks int
	db           *storage.DB
	reach        storage.HostReach
	run          *storage.InspectionRun
	filter       storage.InspectionFilter
	done         bool
}

// Next returns the next page, nil after the last.
func (e *InspectionExport) Next(ctx context.Context) ([]InspectionResultView, error) {
	if e.done {
		return nil, nil
	}
	rows, cursor, err := e.db.Inspections().Results(ctx, e.reach, e.run, e.filter)
	e.filter.Cursor, e.done = cursor, cursor == ""
	if err != nil {
		return nil, listError("export inspection results", err)
	}
	return inspectionResultViews(rows), nil
}

func (s *Service) exportInspectionResults(ctx context.Context, c *Call, req *InspectionResultsRequest) (*InspectionExport, error) {
	f, hidden, err := s.inspectionFilter(ctx, c, req)
	if err != nil {
		return nil, err
	}
	f.PageOpts = storage.PageOpts{Limit: storage.MaxPageLimit}
	run := c.Object.(*storage.InspectionRun)
	c.setTarget("inspection_run", run.ID, run.Name)
	return &InspectionExport{RunID: run.ID, StartedAtMs: run.StartedAt, HiddenChecks: hidden, db: s.db, reach: c.visible(), run: run, filter: f}, nil
}
