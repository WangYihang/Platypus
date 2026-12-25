package operations

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/sentence"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Stored host reports. Reading one gives nobody more than the views
// do: each section needs what its view needs when it is read, whoever made
// the report.

// hostReportFormat is the version of HostReport's JSON. Stored reports
// stay as they are: a change that old ones do not fit needs a new version,
// and openHostReport must still read all of them.
const hostReportFormat = 1

// maxHostReportBytes bounds a report's JSON. Rows and texts are cut long
// before; this is for a host whose every text is at its limit.
const maxHostReportBytes = 16 << 20

// ListHostReportsRequest asks for one page of a host's reports.
type ListHostReportsRequest struct {
	HostTarget
	ListPage
}

func (r *ListHostReportsRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// HostReportRow is a stored report without its data.
type HostReportRow struct {
	ID            string `json:"id"`
	HostID        string `json:"host_id"`
	CreatedAtMs   int64  `json:"created_at_ms"`
	CreatedBy     string `json:"created_by"`
	CreatedByName string `json:"created_by_name"`
	// Commands and Values: they were asked for.
	Commands bool `json:"commands"`
	Values   bool `json:"values"`
	// Sections are the titles of those with data.
	Sections []string `json:"sections"`
	// SectionIDs are their identifiers, for other languages.
	SectionIDs []string `json:"section_ids"`
	// SizeBytes is what it takes in the database.
	SizeBytes int64 `json:"size_bytes"`
	// CanDelete: the caller made it or may manage hosts.
	CanDelete bool `json:"can_delete"`
}

// HostReportsPage is one page of a host's reports, the newest first.
type HostReportsPage struct {
	Reports    []HostReportRow `json:"reports"`
	NextCursor string          `json:"next_cursor,omitempty"`
	Total      int             `json:"total"`
	// RetentionDays is how long reports are kept; 0 is forever.
	RetentionDays int `json:"retention_days"`
}

// StoredHostReportRequest names a stored report.
type StoredHostReportRequest struct {
	HostTarget
	ID string
	// Download and Format are for the activity log.
	Download bool
	Format   string
	// Render makes the file while the report has its place, because that
	// takes the most memory.
	Render func(*HostReport) error
}

func (r *StoredHostReportRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

func (s *Service) registerHostReport() {
	audit := func(action string) *AuditSpec {
		return &AuditSpec{Category: storage.CategoryAgent, Action: action, Target: TargetHost}
	}
	s.HostReportContents = define(s, Spec{Name: "get_host_report_contents", Action: authz.HostsRead, Reach: ReachHost}, s.hostReportContents)
	s.CreateHostReport = define(s, Spec{
		Name: "create_host_report", Action: authz.HostsRead, Reach: ReachHost, SideEffect: Additive, RateLimited: true, Audit: audit("host.report.create"),
	}, s.createHostReport)
	s.ListHostReports = define(s, Spec{Name: "list_host_reports", Action: authz.HostsRead, Reach: ReachHost}, s.listHostReports)
	s.GetHostReport = define(s, Spec{Name: "get_host_report", Action: authz.HostsRead, Reach: ReachHost, Audit: audit("host.report.view")}, s.getHostReport)
	s.DeleteHostReport = define(s, Spec{
		Name: "delete_host_report", Action: authz.HostsRead, Reach: ReachHost, SideEffect: Destructive, Audit: audit("host.report.delete"),
	}, s.deleteHostReport)
}

func (s *Service) createHostReport(ctx context.Context, c *Call, req *CreateHostReportRequest) (*HostReportRow, error) {
	c.setMeta("commands", req.Commands)
	c.setMeta("values", req.Values)
	for _, name := range req.Sections {
		if !slices.Contains(reportSectionNames(), name) {
			return nil, Errorf(apierror.CodeInvalidArgument, "section must be one of %s", strings.Join(reportSectionNames(), ", "))
		}
	}
	done, err := s.reporting.take(ctx)
	if err != nil {
		return nil, err
	}
	defer done()
	report, included, err := s.makeHostReport(ctx, c, req)
	if err != nil {
		return nil, err
	}
	payload, err := encodeHostReport(report, maxHostReportBytes)
	if err != nil {
		return nil, err
	}
	stored := &storage.HostReport{
		ID: uuid.NewString(), ProjectID: c.Host.ProjectID, HostID: c.Host.ID, CreatedAtMs: s.now().UnixMilli(),
		CreatedBy: c.Caller.UserID, CreatedByName: report.GeneratedBy, Commands: req.Commands, Values: req.Values,
		Sections: included, Format: hostReportFormat, Payload: payload,
	}
	if err := s.db.HostReports().Create(ctx, stored); err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "store report", Err: err}
	}
	c.setMeta("report_id", stored.ID)
	c.setMeta("sections", included)
	c.setMeta("redaction", string(report.Redaction))
	c.setMeta("masked_values", report.MaskedValues)
	row := hostReportRow(c, stored, true)
	return &row, nil
}

func encodeHostReport(r *HostReport, limit int) ([]byte, error) {
	payload, err := json.Marshal(r)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "encode report", Err: err}
	}
	if len(payload) > limit {
		return nil, Errorf(apierror.CodeInvalidArgument, "the report would be larger than %d MiB; leave out some sections", limit>>20)
	}
	return payload, nil
}

func hostReportRow(c *Call, r *storage.HostReport, manages bool) HostReportRow {
	titles, ids := []string{}, []string{}
	for _, kind := range reportSections {
		if slices.Contains(r.Sections, kind.name) {
			titles, ids = append(titles, kind.title), append(ids, kind.name)
		}
	}
	return HostReportRow{
		ID: r.ID, HostID: r.HostID, CreatedAtMs: r.CreatedAtMs, CreatedBy: r.CreatedBy, CreatedByName: r.CreatedByName,
		Commands: r.Commands, Values: r.Values, Sections: titles, SectionIDs: ids, SizeBytes: r.SizeBytes, CanDelete: manages || madeBy(r, c.Caller),
	}
}

func madeBy(r *storage.HostReport, caller *Caller) bool {
	return r.CreatedBy != "" && r.CreatedBy == caller.UserID
}

func (s *Service) listHostReports(ctx context.Context, c *Call, req *ListHostReportsRequest) (*HostReportsPage, error) {
	page, err := req.page()
	if err != nil {
		return nil, err
	}
	reports, next, total, err := s.db.HostReports().List(ctx, c.Host.ID, page)
	if err != nil {
		return nil, listError("list reports", err)
	}
	manages, err := s.authz.Can(ctx, &c.Caller.Principal, authz.HostsManage, c.Resource)
	if err != nil {
		return nil, fromAuthz(err)
	}
	out := &HostReportsPage{Reports: make([]HostReportRow, len(reports)), NextCursor: next, Total: total}
	if s.settings != nil {
		out.RetentionDays = s.settings.ReportRetentionDays()
	}
	for i, r := range reports {
		out.Reports[i] = hostReportRow(c, r, manages)
	}
	return out, nil
}

// allowed reports whether the caller may do action in the call's project, for a
// result that has more in it then: a no refuses nothing.
func (s *Service) allowed(ctx context.Context, c *Call, action authz.Action) (bool, error) {
	ok, err := s.authz.Uses(ctx, &c.Caller.Principal, action, authz.Resource{ProjectID: c.Resource.ProjectID})
	if err != nil {
		return false, fromAuthz(err)
	}
	return ok, nil
}

func (s *Service) storedHostReport(ctx context.Context, c *Call, id string) (*storage.HostReport, error) {
	c.setMeta("report_id", TruncateForAudit(id, 64))
	r, err := s.db.HostReports().Get(ctx, c.Host.ID, id)
	if errors.Is(err, storage.ErrNotFound) {
		return nil, Errorf(apierror.CodeNotFound, "report not found")
	}
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "load report", Err: err}
	}
	return r, nil
}

func (s *Service) deleteHostReport(ctx context.Context, c *Call, req *StoredHostReportRequest) (*Done, error) {
	r, err := s.storedHostReport(ctx, c, req.ID)
	if err != nil {
		return nil, err
	}
	if !madeBy(r, c.Caller) {
		if err := s.mayInProject(ctx, c.Caller, authz.HostsManage, c.Resource.ProjectID); err != nil {
			return nil, fromAuthz(err)
		}
	}
	if err := s.db.HostReports().Delete(ctx, c.Host.ID, r.ID); err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "delete report", Err: err}
	}
	return &Done{}, nil
}

func (s *Service) getHostReport(ctx context.Context, c *Call, req *StoredHostReportRequest) (*HostReport, error) {
	if req.Download {
		c.action = "host.report.download"
		c.setMeta("format", req.Format)
	}
	done, err := s.reporting.take(ctx)
	if err != nil {
		return nil, err
	}
	defer done()
	stored, err := s.storedHostReport(ctx, c, req.ID)
	if err != nil {
		return nil, err
	}
	report, err := s.openHostReport(ctx, c, stored)
	if err == nil && req.Render != nil {
		err = req.Render(report)
	}
	return report, err
}

// collectorsOf leaves out those of sections that the caller may not see.
func collectorsOf(all []ReportCollector, sections []ReportSection) []ReportCollector {
	var out []ReportCollector
	for _, c := range all {
		c.Sections = slices.DeleteFunc(c.Sections, func(name string) bool {
			return !slices.ContainsFunc(sections, func(s ReportSection) bool { return s.Section == name && s.State == ReportIncluded })
		})
		if len(c.Sections) > 0 {
			out = append(out, c)
		}
	}
	return out
}

// openHostReport reads a stored report as the caller may see it now.
func (s *Service) openHostReport(ctx context.Context, c *Call, stored *storage.HostReport) (*HostReport, error) {
	if stored.Format > hostReportFormat {
		return nil, Errorf(apierror.CodeUnsupported, "the report was made by a newer version of the server")
	}
	var parts map[string]json.RawMessage
	var sections []ReportSection
	if err := errors.Join(json.Unmarshal(stored.Payload, &parts), json.Unmarshal(parts["sections"], &sections)); err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "read report", Err: err}
	}
	// What the caller may not see goes before anything is read from it.
	for i := range sections {
		needs, err := s.reportSectionNeeds(ctx, c, &sections[i])
		if err != nil {
			return nil, err
		}
		if needs != "" {
			sections[i] = ReportSection{Section: sections[i].Section, Title: sections[i].Title, State: ReportNotPermitted, Needs: needs}
		}
		if sections[i].State != ReportIncluded {
			delete(parts, sections[i].Section)
		}
	}
	out := &HostReport{}
	raw, err := json.Marshal(parts)
	if err == nil {
		err = json.Unmarshal(raw, out)
	}
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "read report", Err: err}
	}
	out.ID, out.Sections = stored.ID, sections
	out.Collectors = collectorsOf(out.Collectors, sections)
	return out, s.hideReportRows(ctx, c, out)
}

// reportSectionNeeds is the permission that the caller lacks for a stored
// section, or empty. What its author lacked stays missing for everyone.
func (s *Service) reportSectionNeeds(ctx context.Context, c *Call, sec *ReportSection) (authz.Action, error) {
	i := slices.IndexFunc(reportSections, func(kind reportSection) bool { return kind.name == sec.Section })
	if i < 0 {
		return "", &Error{Kind: apierror.CodeInternal, Msg: "read report", Err: fmt.Errorf("unknown section %q", sec.Section)}
	}
	if sec.State == ReportNotPermitted {
		return sec.Needs, nil
	}
	needs := []authz.Action{reportSections[i].needs}
	if sec.Secrets {
		needs = append(needs, authz.InventorySecrets)
	}
	for _, action := range needs {
		if ok, err := s.allowed(ctx, c, action); err != nil || !ok {
			return action, err
		}
	}
	return "", nil
}

// hideReportRows takes out what the views hide inside a section that the
// caller may see: when a key logged in, and alerts of some kinds.
func (s *Service) hideReportRows(ctx context.Context, c *Call, r *HostReport) error {
	history, err := s.allowed(ctx, c, authz.InventoryHistory)
	if err != nil {
		return err
	}
	if r.SSH != nil && !history {
		for i := range r.SSH.Keys.Items {
			r.SSH.Keys.Items[i].LastLogin = nil
		}
	}
	kinds, err := s.visibleAlertKinds(ctx, c)
	if err != nil {
		return err
	}
	if r.Alerts != nil && len(kinds) < len(alertKindNames()) {
		r.hideAlerts(kinds)
	}
	if c.visible().Limited() {
		r.hideOtherHosts()
	}
	return nil
}

// hideOtherHosts takes out what names other hosts than that of the report: who
// made it may have seen them.
func (r *HostReport) hideOtherHosts() {
	if r.Findings != nil {
		for i := range r.Findings.Items {
			f := &r.Findings.Items[i]
			f.Evidence = storage.EvidenceWithoutOtherHosts(f.CheckID, f.Evidence)
		}
	}
	if r.Alerts != nil {
		for i := range r.Alerts.Items {
			a, texts := &r.Alerts.Items[i], storage.AlertTexts{}
			if a.Texts != nil {
				texts = *a.Texts
			}
			if a.Detail, texts = storage.WithoutOtherHosts(a.Detail, texts); a.Texts != nil {
				a.Texts = &texts
			}
		}
	}
}

// hideAlerts leaves only alerts of kinds. How many others there were, also
// among those that the report left out, is not said.
func (r *HostReport) hideAlerts(kinds []string) {
	wasCut := r.Alerts.Cut()
	r.Alerts.Items = slices.DeleteFunc(r.Alerts.Items, func(a AlertView) bool { return !slices.Contains(kinds, a.Kind) })
	r.Alerts.Total = len(r.Alerts.Items)
	for i := range r.Sections {
		if sec := &r.Sections[i]; sec.Section == "alerts" {
			sec.hiddenAlertKinds(kinds)
			if wasCut {
				sec.partial(sentence.Of("report_more_alerts", "There were more alerts than the report has."))
			}
		}
	}
}
