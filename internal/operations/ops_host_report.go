package operations

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/sentence"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/pkg/version"
)

// Host reports: what the server has stored about one host, in one
// document, stored and never changed. A report leaves the product, so it
// has less than the views: commands and environment values only when asked
// for, and secrets in them masked whatever the host's policy. Nothing is
// read from the agent. Who may read a stored report: host_reports.go.

const (
	// maxHostReports are made or read at a time: one of a host that filled
	// every text takes about 200 MB (pdfbook/budget.go).
	maxHostReports = 1
	// reportOldAfter is the age from which a section is called old.
	reportOldAfter = storage.SSHAuditStaleAfter
)

// HostReportContentsRequest asks what a report on the host would have.
type HostReportContentsRequest struct {
	HostTarget
}

func (r *HostReportContentsRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// CreateHostReportRequest makes a report.
type CreateHostReportRequest struct {
	HostTarget `json:"-"`
	// Sections to put in; all when empty.
	Sections []string `json:"sections,omitempty"`
	// Commands: include commands, as the caller may see them.
	Commands bool `json:"commands,omitempty"`
	// Values: include the values of environment variables. Needs
	// inventory:secrets.
	Values bool `json:"values,omitempty"`
	// ID, a UUID chosen by the caller, names the task and the report. The same
	// request with it again makes no second report.
	ID string `json:"id,omitempty"`
	// RetryOf is the task this one repeats (bulk_task_retry).
	RetryOf string `json:"-"`
}

func (r *CreateHostReportRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// ReportState is what became of a section.
type ReportState string

// Section states.
const (
	ReportIncluded     ReportState = "included"
	ReportNotCollected ReportState = "not_collected"
	ReportNotPermitted ReportState = "not_permitted"
	ReportLeftOut      ReportState = "left_out"
	ReportFailed       ReportState = "failed"
)

// ReportSection is a section's line in the contents.
type ReportSection struct {
	Section string `json:"section" enums:"findings,alerts,config,ssh,logins,autostart,containers,environment,history,processes,listeners,services,packages"`
	Title   string `json:"title"`
	// What became of it; a section with data the caller may see is "included".
	State ReportState `json:"state" enums:"included,not_collected,not_permitted,left_out,failed"`
	// Needs is the permission the caller lacks, when not_permitted.
	Needs authz.Action `json:"needs,omitempty" swaggertype:"string"`
	// CollectedAtUnix is when the data was collected.
	CollectedAtUnix int64 `json:"collected_at_unix,omitempty"`
	// Old: that was more than 48 hours ago.
	Old bool `json:"old,omitempty"`
	// Incomplete: the collection did not cover everything on the host.
	Incomplete bool `json:"incomplete,omitempty"`
	// Secrets: it has commands or values that only inventory:secrets may
	// see.
	Secrets bool `json:"secrets,omitempty"`
	// Notes say what is missing and why.
	Notes []string `json:"notes,omitempty"`
	// NoteTexts are the notes by code, for other languages: as many, or
	// none in reports of older servers. Null is a note of the collector.
	NoteTexts []sentence.Text `json:"note_texts,omitempty"`
}

// HostReportContents is what a report on a host would have now.
type HostReportContents struct {
	Online   bool            `json:"online"`
	Sections []ReportSection `json:"sections"`
	// CanSeeValues: the caller may put values of environment variables in.
	CanSeeValues bool `json:"can_see_values"`
}

// What a section can have that may be a secret.
const (
	holdsCommands = "commands"
	holdsValues   = "values"
)

// reportSection is a kind of section: who may have it, where its data is
// from and how to load it. load is only called for a section with data.
type reportSection struct {
	// name is also the JSON name of its field in HostReport.
	name, title string
	needs       authz.Action
	// kind is the section's key in storage's InventoryTimes and, for an
	// inventory kind, in its collection status.
	kind string
	// holds is holdsCommands, holdsValues or empty.
	holds string
	load  func(b *reportBuild, sec *ReportSection) error
}

// reportSections are in the report's order.
var reportSections = []reportSection{
	{"findings", "Security findings", authz.HostsRead, "", "", (*reportBuild).findings},
	{"alerts", "Alerts", authz.HostsRead, "", "", (*reportBuild).alerts},
	{"config", "Secrets in configuration files", authz.HostsRead, "", "", (*reportBuild).config},
	{"ssh", "SSH", authz.InventoryRead, storage.InventoryKindSSHAudit, holdsCommands, (*reportBuild).ssh},
	{"logins", "Logins", authz.InventoryHistory, storage.InventoryKindAuthEvents, "", (*reportBuild).logins},
	{"autostart", "Autostart", authz.InventoryRead, storage.InventoryKindAutostart, holdsCommands, (*reportBuild).autostart},
	{"containers", "Containers", authz.InventoryRead, storage.InventoryKindContainers, holdsCommands, (*reportBuild).containers},
	{"environment", "Environment variables", authz.InventoryRead, storage.InventoryKindEnv, holdsValues, (*reportBuild).environment},
	{"history", "Command history", authz.InventoryHistory, storage.InventoryKindHistory, holdsCommands, (*reportBuild).history},
	{"processes", "Processes", authz.InventoryRead, storage.InventoryKindEnv, holdsCommands, (*reportBuild).processes},
	{"listeners", "Listening ports", authz.RPCInvoke, storage.HostListListeners, "", reportHostList(storage.HostListListeners)},
	{"services", "Services", authz.RPCInvoke, storage.HostListServices, "", reportHostList(storage.HostListServices)},
	{"packages", "Packages", authz.RPCInvoke, storage.HostListPackages, "", reportHostList(storage.HostListPackages)},
}

func reportSectionNames() []string {
	names := make([]string, len(reportSections))
	for i, sec := range reportSections {
		names[i] = sec.name
	}
	return names
}

func (s *Service) hostReportContents(ctx context.Context, c *Call, _ *HostReportContentsRequest) (*HostReportContents, error) {
	now := s.now()
	sections, err := s.reportContents(ctx, c, now, nil)
	if err != nil {
		return nil, err
	}
	canSee, err := s.canSeeValues(ctx, c)
	if err != nil {
		return nil, err
	}
	return &HostReportContents{Online: HostOnline(c.Host, now), Sections: sections, CanSeeValues: canSee}, nil
}

// makeHostReport makes the report and names the sections in it.
func (s *Service) makeHostReport(ctx context.Context, c *Call, req *CreateHostReportRequest) (*HostReport, []string, error) {
	b, err := s.newReportBuild(ctx, c, req)
	if err != nil {
		return nil, nil, err
	}
	included := []string{}
	for i, kind := range reportSections {
		sec := &b.out.Sections[i]
		if sec.State != ReportIncluded {
			continue
		}
		if err := kind.load(b, sec); err != nil {
			// One broken part must not cost the others.
			if ctx.Err() != nil {
				return nil, nil, err
			}
			log.L.Warn("host_report: section failed", "host_id", c.Host.ID, "section", kind.name, "error", err.Error())
			sec.State, sec.Notes, sec.NoteTexts = ReportFailed, nil, nil
			sec.note(sentence.Of("report_unreadable", "The server could not read it."))
			continue
		}
		sec.Secrets = b.hasSecrets(kind)
		included = append(included, kind.name)
	}
	if b.out.Collectors, err = s.reportCollectors(ctx, c.Host, included); err != nil {
		return nil, nil, err
	}
	b.out.Redaction, b.out.MaskedValues = b.red.Level(), b.masked+b.red.Masked()
	if b.values != nil {
		b.out.MaskedValues += b.values.Masked()
	}
	return b.out, included, nil
}

// reportCollectors are the installed plugins that collect the sections.
func (s *Service) reportCollectors(ctx context.Context, h *storage.Host, sections []string) ([]ReportCollector, error) {
	installed, err := s.db.HostPlugins().ReportedByHost(ctx, h.ID)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "load installed plugins", Err: err}
	}
	var out []ReportCollector
	for _, p := range installed {
		c := ReportCollector{PluginID: p.PluginID, Version: p.Version}
		for _, kind := range reportSections {
			if slices.Contains(sections, kind.name) && inventory.ReportPlugin(kind.name, kind.kind, h.OS) == p.PluginID {
				c.Sections = append(c.Sections, kind.name)
			}
		}
		if len(c.Sections) > 0 {
			out = append(out, c)
		}
	}
	return out, nil
}

// hasSecrets reports whether the section has what its author saw only
// with inventory:secrets.
func (b *reportBuild) hasSecrets(kind reportSection) bool {
	switch kind.holds {
	case holdsCommands:
		return b.commands && b.red.Level() != inventory.RedactAll
	case holdsValues:
		return b.values != nil
	}
	return false
}

// reportBuild is a report being made. call is the caller's, without its
// activity row; its caller sees values that may be secrets only when the
// report has commands. That is the one place that decides about them, but
// for lists that are commands only: see commands. values is set in a report
// with values of environment variables.
type reportBuild struct {
	s        *Service
	ctx      context.Context
	call     *Call
	commands bool
	red      *inventory.Redactor
	values   *inventory.Redactor
	pol      *storage.InventoryPolicy
	// masked counts what was masked without red.
	masked int
	out    *HostReport
	// env is the environment snapshot, once a section needed it.
	env *inventory.Snapshot
}

func (s *Service) newReportBuild(ctx context.Context, c *Call, req *CreateHostReportRequest) (*reportBuild, error) {
	caller, sub := *c.Caller, *c
	caller.MaskInventoryValues = caller.MaskInventoryValues || !req.Commands
	caller.Origin = OriginREST // a report has its own bounds
	sub.Caller, sub.Meta, sub.strictMasking = &caller, nil, true
	b := &reportBuild{s: s, ctx: ctx, call: &sub, commands: req.Commands}
	var err error
	if b.red, b.pol, err = s.redactorFor(ctx, &sub); err != nil {
		return nil, err
	}
	if req.Values {
		if err := s.mayInProject(ctx, c.Caller, authz.InventorySecrets, c.Resource.ProjectID); err != nil {
			return nil, fromAuthz(err)
		}
		b.values = inventory.NewRedactor(b.pol, true)
	}
	if b.out, err = s.reportHead(ctx, c, req); err != nil {
		return nil, err
	}
	b.out.Sections, err = s.reportContents(ctx, c, time.Unix(b.out.GeneratedAtUnix, 0), req.Sections)
	return b, err
}

func (s *Service) reportHead(ctx context.Context, c *Call, req *CreateHostReportRequest) (*HostReport, error) {
	now := s.now()
	h := c.Host
	notes, err := s.getHostAnnotations(ctx, c, nil)
	if err != nil {
		return nil, err
	}
	project, err := s.db.Projects().GetByID(ctx, h.ProjectID)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "load project", Err: err}
	}
	names := map[string]string{}
	out := &HostReport{
		SchemaVersion: hostReportFormat, GeneratedAtUnix: now.Unix(), ServerVersion: version.Version,
		GeneratedBy: s.username(ctx, c.Caller.UserID, names), Commands: req.Commands, Values: req.Values,
		Host: ReportHost{
			ID: h.ID, Hostname: h.Hostname, ProjectID: h.ProjectID, Project: project.Name,
			MachineID: h.MachineID, AgentID: h.AgentID, Online: HostOnline(h, now), LastSeenAtUnix: unixOrZero(h.LastSeenAt),
			FirstSeenAtUnix: unixOrZero(h.FirstSeenAt), BootTimeUnix: h.BootTimeUnix,
			Tags: notes.Tags, Note: notes.Note.Note, Facts: []HostFact{},
		},
	}
	if h.ArchivedAt != nil {
		out.Host.ArchivedAtUnix = h.ArchivedAt.Unix()
		out.Host.ArchivedBy = s.username(ctx, h.ArchivedBy, names)
	}
	addresses := []HostFact{
		{"Primary IP", h.PrimaryIP}, {"MAC address", h.PrimaryMAC},
		{"Public IPv4", h.PublicIPv4}, {"Public IPv6", h.PublicIPv6}, {"Connects from", h.EgressIP},
	}
	for _, f := range append(addresses, hostFacts(h)...) {
		if f.Value != "" {
			out.Host.Facts = append(out.Host.Facts, f)
		}
	}
	return out, nil
}

func unixOrZero(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.Unix()
}

// reportContents says of every section whether the caller may have it,
// whether there is data and how good it is. With only set, the others
// are left out.
func (s *Service) reportContents(ctx context.Context, c *Call, now time.Time, only []string) ([]ReportSection, error) {
	times, err := s.db.InventoryTimes(ctx, c.Host.ID)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "load collection times", Err: err}
	}
	status, err := s.getInventoryStatus(ctx, c, nil)
	if err != nil {
		return nil, err
	}
	out := make([]ReportSection, len(reportSections))
	for i, kind := range reportSections {
		sec := &out[i]
		sec.Section, sec.Title = kind.name, kind.title
		permitted, err := s.allowed(ctx, c, kind.needs)
		switch {
		case err != nil:
			return nil, err
		case !permitted:
			sec.State, sec.Needs = ReportNotPermitted, kind.needs
		case len(only) > 0 && !slices.Contains(only, kind.name):
			sec.State = ReportLeftOut
		default:
			if err := s.reportSource(ctx, c, kind, sec, times, now); err != nil {
				return nil, err
			}
			if kind.kind != "" && notUpdated(c.Host, kind.kind) {
				sec.stopped()
			}
			sec.describe(kind, status, now)
		}
	}
	return out, nil
}

// describe sets the state of a section that will be in the report.
func (sec *ReportSection) describe(kind reportSection, status *InventoryStatusResult, now time.Time) {
	for _, st := range status.Kinds {
		if st.Kind == kind.kind {
			sec.describeCollection(&st)
		}
	}
	sec.State = ReportIncluded
	if sec.CollectedAtUnix == 0 {
		sec.State = ReportNotCollected
	}
	sec.Old = sec.CollectedAtUnix != 0 && now.Unix()-sec.CollectedAtUnix > int64(reportOldAfter.Seconds())
}

// reportSource sets when the section's data was collected, 0 without
// data, and what the kinds without a collection status have to say.
func (s *Service) reportSource(ctx context.Context, c *Call, kind reportSection, sec *ReportSection, times map[string]int64, now time.Time) error {
	switch kind.name {
	case "findings":
		scans, err := s.db.SecurityScans().ListScansForHost(ctx, c.Host.ID, 1)
		if err != nil {
			return &Error{Kind: apierror.CodeInternal, Msg: "load scans", Err: err}
		}
		if len(scans) > 0 {
			sec.CollectedAtUnix = scans[0].StartedAtUnix
			return nil
		}
		// The inventory has findings of its own.
		sec.CollectedAtUnix = max(times[storage.InventoryKindSSHAudit], times[storage.InventoryKindAutostart])
		sec.Incomplete = sec.CollectedAtUnix != 0
		if sec.Incomplete {
			sec.note(sentence.Of("report_inventory_only", "The host was never scanned: these are the findings of the inventory only."))
		} else {
			sec.note(sentence.Of("report_never_scanned", "The host was never scanned."))
		}
	case "alerts":
		sec.CollectedAtUnix = now.Unix()
	case "config":
		return s.reportConfigSource(ctx, c, sec)
	default:
		sec.CollectedAtUnix = times[kind.kind]
		if sec.CollectedAtUnix == 0 && kind.needs == authz.RPCInvoke {
			sec.note(sentence.Of("report_never_read", "The list was never read from the host."))
		}
	}
	return nil
}

// reportConfigSource is reportSource of the configuration files.
func (s *Service) reportConfigSource(ctx context.Context, c *Call, sec *ReportSection) error {
	audits, err := s.db.ConfigAudits().ListAuditsForHost(ctx, c.Host.ID, 1)
	switch {
	case err != nil:
		return &Error{Kind: apierror.CodeInternal, Msg: "load config audits", Err: err}
	case len(audits) > 0:
		sec.CollectedAtUnix = audits[0].StartedAtUnix
		if lookOnly(c.Host.AgentSupport) {
			sec.stopped()
		}
	case lookOnly(c.Host.AgentSupport):
		sec.notGiven()
	default:
		sec.note(sentence.Of("report_never_audited", "The configuration files were never checked."))
	}
	return nil
}

// notGiven is of what a look-only host refuses.
func (sec *ReportSection) notGiven() {
	sec.note(sentence.Of("report_look_only", "This host is look only and does not provide this."))
}

// stopped is of what a host gave until it was set to look only.
func (sec *ReportSection) stopped() {
	if sec.CollectedAtUnix == 0 {
		sec.notGiven()
		return
	}
	sec.note(sentence.Of("report_look_only_old", "This data is no longer updated, as the host is look only."))
}

// describeCollection adds what the collection status says.
func (sec *ReportSection) describeCollection(st *InventoryKindStatus) {
	sec.CollectedAtUnix = max(sec.CollectedAtUnix, st.LastSuccessUnix)
	switch {
	case st.LookOnly: // stopped says it
	case st.HeldBack != nil:
		sec.note(sentence.Of("report_held_back", "The collector is not installed: %s.", "reason", st.HeldBack.Reason))
	case st.CollectorMissing:
		sec.note(sentence.Of("report_no_collector", "The collector is missing or disabled on the host."))
	case strings.Contains(st.LastError, bulkCodeLookOnly):
		sec.notGiven()
	case st.LastError != "":
		sec.note(sentence.Of("report_collection_failed", "The last collection failed: %s", "error", st.LastError))
	case sec.CollectedAtUnix == 0:
		sec.note(sentence.Of("report_never_collected", "It was never collected."))
	}
	if !st.AutoCollect {
		sec.note(sentence.Of("report_collection_off", "Automatic collection is off."))
	}
	if len(st.MissingPermissions) > 0 {
		sec.partial(sentence.Of("report_lacks_permissions", "The collector lacks permissions on the host: %s.", "permissions", strings.Join(st.MissingPermissions, ", ")))
	}
	if len(st.Warnings) > 0 {
		sec.incomplete(st.Warnings...)
	}
}

// maxReportNotes bounds a section's notes.
const maxReportNotes = 20

// note says something about the section's data.
func (sec *ReportSection) note(t sentence.Text) {
	english := t.String()
	if slices.Contains(sec.Notes, english) {
		return
	}
	// A report of an older server has notes without texts.
	for len(sec.NoteTexts) < len(sec.Notes) {
		sec.NoteTexts = append(sec.NoteTexts, nil)
	}
	if len(sec.Notes) >= maxReportNotes {
		t = sentence.Of("report_more_notes", "And more.")
		sec.Notes[maxReportNotes-1], sec.NoteTexts[maxReportNotes-1] = t.String(), t
		return
	}
	sec.Notes, sec.NoteTexts = append(sec.Notes, english), append(sec.NoteTexts, t)
}

// partial marks the section as incomplete and says what is missing.
func (sec *ReportSection) partial(why sentence.Text) {
	sec.Incomplete = true
	sec.note(why)
}

// incomplete is partial in the words of the collector.
func (sec *ReportSection) incomplete(why ...string) {
	sec.Incomplete = true
	for _, note := range why {
		if place, _, refused := strings.Cut(note, ": "+bulkCodeLookOnly+":"); refused {
			sec.note(sentence.Of("report_look_only_place", "%s: not read, as the host is look only.", "place", place))
			continue
		}
		sec.note(sentence.Of("report_collector", "%s", "reason", note))
	}
}
