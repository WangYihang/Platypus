package operations

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/sshaudit"
	"github.com/WangYihang/Platypus/internal/storage"
)

// The sections of a host report (#471). The loaders are those of the
// views, as the report's caller may see them; what is here only makes
// them shorter.

// Bounds of a report's lists. A list that is cut says so (ReportList).
const (
	maxReportRows     = 500
	maxReportPackages = 5000
	maxReportCommands = 100
	// maxReportEvidenceBytes cuts a finding's evidence; other texts are
	// cut at MaxInventoryTextBytes.
	maxReportEvidenceBytes = 4096
)

// errReportDataGone: data was deleted while the report was made.
var errReportDataGone = errors.New("the data is gone")

// ReportList is a list in a report, the first rows by Order.
type ReportList[T any] struct {
	Items []T `json:"items"`
	// Total is how many there are; more than Items when the list is cut.
	Total int `json:"total"`
	// Order is how the rows are ordered, and so which ones a cut list has.
	Order string `json:"order"`
}

// Cut reports whether the list has not all rows.
func (l ReportList[T]) Cut() bool { return l.Total > len(l.Items) }

func reportList[T any](rows []T, limit, total int, order string) ReportList[T] {
	if rows == nil {
		rows = []T{}
	}
	return ReportList[T]{Items: rows[:min(len(rows), limit)], Total: max(total, len(rows)), Order: order}
}

// reportPages reads pages until limit rows.
func reportPages[T any](limit int, read func(page storage.PageOpts) ([]T, string, error)) ([]T, error) {
	var out []T
	page := storage.PageOpts{Limit: storage.MaxPageLimit}
	for {
		rows, next, err := read(page)
		if err != nil {
			return nil, err
		}
		if out = append(out, rows...); next == "" || len(out) >= limit {
			return out[:min(len(out), limit)], nil
		}
		page.Cursor = next
	}
}

// HostReport is a report on one host. A section that is not in it has no
// field; Sections says why.
type HostReport struct {
	SchemaVersion   int    `json:"schema_version"`
	GeneratedAtUnix int64  `json:"generated_at_unix"`
	GeneratedBy     string `json:"generated_by"`
	// Commands: commands are in it, as far as GeneratedBy may see them.
	Commands bool `json:"commands"`
	// Redaction of the commands in it, and how many values were masked.
	Redaction    inventory.Redaction `json:"redaction"`
	MaskedValues int                 `json:"masked_values"`
	Host         ReportHost          `json:"host"`
	Sections     []ReportSection     `json:"sections"`

	Findings    *ReportFindings            `json:"findings,omitempty"`
	Alerts      *ReportList[AlertView]     `json:"alerts,omitempty"`
	Config      *ReportList[ReportLeak]    `json:"config,omitempty"`
	SSH         *ReportSSH                 `json:"ssh,omitempty"`
	Logins      *AuthEventsSummary         `json:"logins,omitempty"`
	Autostart   *ReportList[ReportEntry]   `json:"autostart,omitempty"`
	Environment *ReportList[ReportEnvName] `json:"environment,omitempty"`
	History     *ReportHistory             `json:"history,omitempty"`
	Processes   *ReportList[ReportProcess] `json:"processes,omitempty"`
	Listeners   *ReportItems               `json:"listeners,omitempty"`
	Services    *ReportItems               `json:"services,omitempty"`
	Packages    *ReportItems               `json:"packages,omitempty"`
}

// ReportHost is the host itself.
type ReportHost struct {
	ID              string        `json:"id"`
	Hostname        string        `json:"hostname"`
	ProjectID       string        `json:"project_id"`
	Project         string        `json:"project"`
	MachineID       string        `json:"machine_id,omitempty"`
	AgentID         string        `json:"agent_id,omitempty"`
	Online          bool          `json:"online"`
	FirstSeenAtUnix int64         `json:"first_seen_at_unix,omitempty"`
	LastSeenAtUnix  int64         `json:"last_seen_at_unix,omitempty"`
	BootTimeUnix    int64         `json:"boot_time_unix,omitempty"`
	Tags            []HostTagView `json:"tags"`
	Note            string        `json:"note,omitempty"`
	// Facts are its addresses, system, hardware and agent.
	Facts []HostFact `json:"facts"`
}

// --- findings, alerts, config ---

// ReportFindings are the findings of the latest scan and the inventory.
type ReportFindings struct {
	Counts storage.SeverityCounts `json:"counts"`
	ReportList[ReportFinding]
}

// ReportFinding is one security finding.
type ReportFinding struct {
	Severity    string `json:"severity" enums:"critical,high,medium,low,info"`
	CheckID     string `json:"check_id"`
	Category    string `json:"category"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Evidence    string `json:"evidence"`
	Remediation string `json:"remediation"`
}

func (b *reportBuild) findings(sec *ReportSection) error {
	res, err := b.s.getSecurityScan(b.ctx, b.call, &GetSecurityScanRequest{})
	if KindOf(err) == KindNotFound {
		// The inventory was collected and found nothing.
		res, err = &SecurityScanResult{Scan: &storage.SecurityScan{}}, nil
	}
	if err != nil {
		return err
	}
	var checks []scanCheckRow
	_ = json.Unmarshal([]byte(res.Scan.ChecksJSON), &checks)
	for _, ck := range checks {
		if ck.Status == "error" {
			sec.incomplete(fmt.Sprintf("The check %s failed: %s", ck.ID, ck.Error))
		}
	}
	if res.Scan.Error != "" {
		sec.incomplete("The scan failed: " + res.Scan.Error)
	}
	rows := make([]ReportFinding, min(len(res.Findings), maxReportRows))
	cut := &InventoryCut{}
	for i := range rows {
		f := res.Findings[i]
		rows[i] = ReportFinding{
			Severity: f.Severity, CheckID: f.CheckID, Category: f.Category, Title: f.Title,
			Description: f.Description, Evidence: b.evidence(f), Remediation: f.Remediation,
		}
		cut.text(maxReportEvidenceBytes, &rows[i].Evidence)
	}
	b.out.Findings = &ReportFindings{
		Counts:     res.Scan.SeverityCounts,
		ReportList: reportList(rows, maxReportRows, len(res.Findings), "the most severe first"),
	}
	return nil
}

// evidence is a finding's evidence. That of the agent's sudoers check is
// a place, two spaces and the rule, which may have a command.
func (b *reportBuild) evidence(f *storage.SecurityFinding) string {
	if b.commands || f.CheckID != "auth.sudoers" {
		return f.Evidence
	}
	place, _, _ := strings.Cut(f.Evidence, "  ")
	return place
}

func (b *reportBuild) alerts(sec *ReportSection) error {
	req := &ListAlertsRequest{
		HostID: b.call.Host.ID, State: storage.AlertOpen + "," + storage.AlertAcknowledged,
		ListPage: ListPage{Limit: strconv.Itoa(storage.MaxPageLimit)},
	}
	page, err := b.s.listAlerts(b.ctx, b.call, req)
	if err != nil {
		return err
	}
	kinds, err := b.s.visibleAlertKinds(b.ctx, b.call)
	if err != nil {
		return err
	}
	var hidden []string
	for _, k := range alertKindNames() {
		if !slices.Contains(kinds, k) {
			hidden = append(hidden, k)
		}
	}
	if len(hidden) > 0 {
		sec.incomplete("Not permitted: alerts of the kinds " + strings.Join(hidden, ", ") + ".")
	}
	total, err := b.s.db.Alerts().Count(b.ctx, storage.AlertFilter{
		ProjectID: b.call.Resource.ProjectID, HostID: req.HostID, Kinds: kinds,
		States: []string{storage.AlertOpen, storage.AlertAcknowledged},
	})
	if err != nil {
		return err
	}
	list := reportList(page.Alerts, storage.MaxPageLimit, total, "the last seen first")
	b.out.Alerts = &list
	return nil
}

// ReportLeak is a secret found in a file, without its text.
type ReportLeak struct {
	Risk        string `json:"risk" enums:"high,medium,low,info"`
	Category    string `json:"category"`
	Title       string `json:"title"`
	Location    string `json:"location"`
	Remediation string `json:"remediation"`
}

func (b *reportBuild) config(sec *ReportSection) error {
	audit, leaks, err := b.s.db.ConfigAudits().LatestForHost(b.ctx, b.call.Host.ID)
	if err != nil {
		return err
	}
	var auditors []configAuditorRow
	_ = json.Unmarshal([]byte(audit.AuditorsJSON), &auditors)
	for _, a := range auditors {
		if a.Status == "error" {
			sec.incomplete(fmt.Sprintf("The check %s failed: %s", a.ID, a.Error))
		} else if a.Coverage != nil && !a.Coverage.Complete {
			sec.incomplete(fmt.Sprintf("The check %s did not cover everything.", a.ID))
		}
	}
	if audit.Error != "" {
		sec.incomplete("The audit failed: " + audit.Error)
	}
	rows := make([]ReportLeak, min(len(leaks), maxReportRows))
	cut := &InventoryCut{}
	for i := range rows {
		l := leaks[i]
		rows[i] = ReportLeak{Risk: l.Risk, Category: l.Category, Title: l.Title, Location: l.Location, Remediation: l.Remediation}
		cut.text(MaxInventoryTextBytes, &rows[i].Location)
	}
	list := reportList(rows, maxReportRows, len(leaks), "the highest risk first")
	b.out.Config = &list
	return nil
}

// --- ssh ---

// ReportSSH is what the SSH audit found.
type ReportSSH struct {
	Installed *bool  `json:"installed,omitempty"`
	Version   string `json:"version,omitempty"`
	// Derived: sshd did not print its settings; they are worked out from
	// the configuration files.
	Derived  bool                         `json:"derived,omitempty"`
	Settings ReportList[ReportSSHSetting] `json:"settings"`
	Accounts ReportList[ReportSSHAccount] `json:"accounts"`
	Keys     ReportList[SSHKeyView]       `json:"keys"`
}

// ReportSSHSetting is an sshd setting in effect.
type ReportSSHSetting struct {
	Keyword string `json:"keyword"`
	Value   string `json:"value"`
	// Root is the value for root where it differs.
	Root string `json:"root,omitempty"`
}

// ReportSSHAccount is an account that can log in or has keys.
type ReportSSHAccount struct {
	User           string  `json:"user"`
	UID            *uint32 `json:"uid,omitempty"`
	Shell          string  `json:"shell"`
	LoginShell     bool    `json:"login_shell"`
	AuthorizedKeys int     `json:"authorized_keys"`
	PrivateKeys    int     `json:"private_keys"`
}

func (b *reportBuild) ssh(sec *ReportSection) error {
	audit, _, err := b.s.loadSSHAudit(b.ctx, b.call.Host.ID)
	if err != nil {
		return err
	}
	if audit == nil {
		return errReportDataGone
	}
	if audit.Incomplete {
		sec.incomplete(audit.IncompleteReasons...)
	}
	conf := &audit.Config
	maskSSHConfig(b.red, conf)
	settings := reportSSHSettings(conf)
	keys, err := b.sshKeys()
	if err != nil {
		return err
	}
	fromSSHD := conf.Effective.Source == sshaudit.SourceSSHD
	b.out.SSH = &ReportSSH{
		Installed: conf.SSHD.Installed,
		Derived:   len(settings) > 0 && !fromSSHD,
		Settings:  reportList(settings, maxReportRows, 0, "as sshd lists them"),
		Accounts:  reportList(reportSSHAccounts(audit.Accounts), maxReportRows, 0, "by name"),
		Keys:      reportList(keys, maxReportRows, audit.AuthorizedKeys+len(conf.HostKeys), "the host's own first, then by user"),
	}
	if conf.SSHD.Version != nil {
		b.out.SSH.Version = *conf.SSHD.Version
	}
	switch note := sshCompareNote(conf, len(settings) > 0, fromSSHD); {
	case conf.SSHD.Installed != nil && !*conf.SSHD.Installed:
		sec.Notes = append(sec.Notes, "sshd is not installed.")
	case note != "":
		sec.incomplete(strings.ToUpper(note[:1]) + note[1:] + ".")
	}
	return nil
}

func reportSSHSettings(conf *sshaudit.Config) []ReportSSHSetting {
	root := map[string]string{}
	for _, set := range conf.EffectiveRoot.Settings {
		root[set.Keyword] = set.Value
	}
	cut := &InventoryCut{}
	out := make([]ReportSSHSetting, len(conf.Effective.Settings))
	for i, set := range conf.Effective.Settings {
		out[i] = ReportSSHSetting{Keyword: set.Keyword, Value: set.Value}
		if v, ok := root[set.Keyword]; ok && v != set.Value {
			out[i].Root = v
		}
		cut.text(MaxInventoryTextBytes, &out[i].Value, &out[i].Root)
	}
	return out
}

func reportSSHAccounts(accounts []*sshaudit.Account) []ReportSSHAccount {
	var out []ReportSSHAccount
	for _, a := range accounts {
		if a.LoginShell || a.AuthorizedKeys > 0 || len(a.PrivateKeys) > 0 {
			out = append(out, ReportSSHAccount{
				User: a.User, UID: a.UID, Shell: a.Shell, LoginShell: a.LoginShell,
				AuthorizedKeys: a.AuthorizedKeys, PrivateKeys: len(a.PrivateKeys),
			})
		}
	}
	return out
}

func (b *reportBuild) sshKeys() ([]SSHKeyView, error) {
	filter := storage.SSHKeyFilter{ProjectID: b.call.Host.ProjectID, HostID: b.call.Host.ID}
	keys, err := reportPages(maxReportRows, func(p storage.PageOpts) ([]SSHKeyView, string, error) {
		page, next, red, err := b.s.sshKeyPage(b.ctx, b.call, filter, ListPage{Limit: strconv.Itoa(p.Limit), Cursor: p.Cursor})
		b.masked += red.MaskedValues
		return page, next, err
	})
	cut := &InventoryCut{}
	for i := range keys {
		cut.text(MaxInventoryTextBytes, &keys[i].Comment)
		for j := range keys[i].Options {
			cut.text(MaxInventoryTextBytes, keys[i].Options[j].Value)
		}
	}
	return keys, err
}

// --- logins, history ---

// logins never has names that may be passwords, only their count.
func (b *reportBuild) logins(sec *ReportSection) error {
	caller, call := *b.call.Caller, *b.call
	caller.MaskInventoryValues, call.Caller = true, &caller
	sum, err := b.s.getAuthEventsSummary(b.ctx, &call, &AuthEventsSummaryRequest{})
	if err != nil {
		return err
	}
	// Only MCP hides names by MaskInventoryValues.
	sum.NamesHiddenByMCP = false
	if len(sum.Coverage.Gaps) > 0 {
		sec.incomplete(fmt.Sprintf("The logs were not read in full: %d gaps.", len(sum.Coverage.Gaps)))
	}
	b.out.Logins = sum
	return nil
}

// ReportHistory is how much each user ran, and the last commands when
// the report has commands.
type ReportHistory struct {
	Users  ReportList[storage.CommandHistoryUse] `json:"users"`
	Recent *ReportList[ReportCommand]            `json:"recent,omitempty"`
}

// ReportCommand is a recorded command.
type ReportCommand struct {
	AtUnix   int64  `json:"at_unix,omitempty"`
	Username string `json:"username"`
	Shell    string `json:"shell"`
	Command  string `json:"command"`
}

func (b *reportBuild) history(*ReportSection) error {
	use, err := b.s.db.CommandHistory().Use(b.ctx, b.call.Host.ID)
	if err != nil {
		return err
	}
	b.out.History = &ReportHistory{Users: reportList(use, maxReportRows, 0, "the most commands first")}
	if !b.commands {
		return nil
	}
	page, err := b.s.listCommandHistory(b.ctx, b.call, &CommandHistoryRequest{Limit: maxReportCommands})
	if err != nil {
		b.out.History = nil
		return err
	}
	b.masked += page.MaskedValues
	rows := make([]ReportCommand, len(page.Entries))
	cut := &InventoryCut{}
	for i, e := range page.Entries {
		rows[i] = ReportCommand{AtUnix: e.OccurredAtUnix, Username: e.Username, Shell: e.Shell, Command: e.Command}
		cut.text(MaxInventoryTextBytes, &rows[i].Command)
	}
	list := reportList(rows, maxReportCommands, page.Total, "the newest first")
	b.out.History.Recent = &list
	return nil
}

// --- autostart ---

// ReportEntry is something that starts by itself, or a sudo rule.
type ReportEntry struct {
	Kind     string                     `json:"kind"`
	User     string                     `json:"user"`
	Name     string                     `json:"name"`
	Path     string                     `json:"path"`
	Line     int64                      `json:"line,omitempty"`
	Trigger  string                     `json:"trigger"`
	Schedule string                     `json:"schedule,omitempty"`
	Enabled  bool                       `json:"enabled"`
	Flags    []string                   `json:"flags,omitempty"`
	Commands []storage.AutostartCommand `json:"commands,omitempty"`
}

func (b *reportBuild) autostart(sec *ReportSection) error {
	audit, err := b.s.loadAutostart(b.ctx, b.call.Host.ID)
	if err != nil {
		return err
	}
	if audit == nil {
		return errReportDataGone
	}
	if audit.Incomplete {
		sec.incomplete(audit.IncompleteReasons...)
	}
	total := 0
	entries, err := reportPages(maxReportRows, func(p storage.PageOpts) ([]*storage.AutostartEntry, string, error) {
		rows, next, n, err := b.s.db.Autostart().Entries(b.ctx, storage.AutostartFilter{HostID: b.call.Host.ID}, p)
		total = n
		return rows, next, err
	})
	if err != nil {
		return err
	}
	rows := make([]ReportEntry, len(entries))
	cut := &InventoryCut{Rows: map[string]int{}}
	for i, e := range entries {
		if !b.commands {
			e.Commands = nil
		}
		for j := range e.Commands {
			e.Commands[j].Command = maskCommand(b.red, e.Commands[j].Directive, e.Commands[j].Command)
		}
		cut.autostartEntry(e)
		rows[i] = ReportEntry{
			Kind: e.Kind, User: e.User, Name: e.Name, Path: e.Path, Line: e.Line, Trigger: e.Trigger,
			Schedule: e.Schedule, Enabled: e.Enabled, Commands: e.Commands,
		}
		for _, f := range e.Flags {
			rows[i].Flags = append(rows[i].Flags, f.Flag)
		}
	}
	list := reportList(rows, maxReportRows, total, "as collected")
	b.out.Autostart = &list
	return nil
}

// --- environment, processes ---

// snapshot is the environment snapshot, loaded once for its two
// sections, nil when it cannot be read.
func (b *reportBuild) snapshot(sec *ReportSection) (*inventory.Snapshot, error) {
	if b.env == nil {
		_, snap, err := b.s.environmentSide(b.ctx, b.call.Host)
		if err != nil {
			return nil, err
		}
		if snap == nil {
			return nil, Errorf(KindInternal, "no readable environment snapshot")
		}
		b.env = snap
	}
	if b.env.Truncated {
		sec.incomplete("The collection reached its size limit.")
	}
	if len(b.env.Errors) > 0 {
		sec.incomplete(b.env.Errors...)
	}
	return b.env, nil
}

// ReportEnvName is an environment variable's name and how many
// processes and files set it. Its values are never in a report.
type ReportEnvName struct {
	Name      string `json:"name"`
	Processes int    `json:"processes"`
	Files     int    `json:"files"`
}

func (b *reportBuild) environment(sec *ReportSection) error {
	snap, err := b.snapshot(sec)
	if err != nil {
		return err
	}
	names := map[string]*ReportEnvName{}
	at := func(name string) *ReportEnvName {
		if names[name] == nil {
			names[name] = &ReportEnvName{Name: name}
		}
		return names[name]
	}
	for _, p := range snap.Processes {
		for name := range p.Environment {
			at(name).Processes++
		}
	}
	for _, f := range snap.Files {
		for name := range f.Variables {
			at(name).Files++
		}
	}
	rows := make([]ReportEnvName, 0, len(names))
	for _, name := range slices.Sorted(maps.Keys(names)) {
		rows = append(rows, *names[name])
	}
	list := reportList(rows, maxReportRows, 0, "by name")
	cut := &InventoryCut{}
	for i := range list.Items {
		cut.text(MaxInventoryTextBytes, &list.Items[i].Name)
	}
	b.out.Environment = &list
	return nil
}

// ReportProcess are the processes of one name and user, and with
// commands of one command line.
type ReportProcess struct {
	Name    string `json:"name"`
	User    string `json:"user"`
	Command string `json:"command,omitempty"`
	Count   int    `json:"count"`
}

func (b *reportBuild) processes(sec *ReportSection) error {
	snap, err := b.snapshot(sec)
	if err != nil {
		return err
	}
	counts, kernel := map[ReportProcess]int{}, 0
	for i := range snap.Processes {
		p := &snap.Processes[i]
		if kernelThread(p) {
			kernel++
			continue
		}
		row := ReportProcess{Name: p.Name, User: processUser(p)}
		if b.commands {
			row.Command = strings.Join(b.red.Cmdline(p.Cmdline), " ")
		}
		counts[row]++
	}
	rows := make([]ReportProcess, 0, len(counts))
	for row, n := range counts {
		row.Count = n
		rows = append(rows, row)
	}
	slices.SortFunc(rows, func(x, y ReportProcess) int {
		return cmp.Or(cmp.Compare(x.Name, y.Name), cmp.Compare(x.User, y.User), cmp.Compare(x.Command, y.Command))
	})
	if kernel > 0 {
		sec.Notes = append(sec.Notes, fmt.Sprintf("%d kernel threads are not listed.", kernel))
	}
	list := reportList(rows, maxReportRows, 0, "by name")
	cut := &InventoryCut{}
	for i := range list.Items {
		cut.text(MaxInventoryTextBytes, &list.Items[i].Name, &list.Items[i].Command)
	}
	b.out.Processes = &list
	return nil
}

// --- lists read on request ---

// ReportItems is a list read from the host on request (#473).
type ReportItems struct {
	// Source is where it is from, such as the package manager.
	Source string `json:"source,omitempty"`
	ReportList[HostFact]
}

func reportHostList(kind string) func(*reportBuild, *ReportSection) error {
	return func(b *reportBuild, sec *ReportSection) error {
		stored, _, err := b.s.hostList(b.ctx, kind, b.call.Host.ID)
		if err != nil {
			return err
		}
		if stored == nil {
			return errReportDataGone
		}
		if stored.Total > len(stored.Items) {
			sec.incomplete(strings.ToUpper(kind[:1]) + kind[1:] + ": " + hostListCutNote(stored, kind) + ".")
		}
		limit, order := maxReportRows, "by name"
		switch kind {
		case storage.HostListPackages:
			limit = maxReportPackages
		case storage.HostListListeners:
			order = "by port"
		}
		rows := make([]HostFact, min(len(stored.Items), limit))
		cut := &InventoryCut{}
		for i := range rows {
			rows[i] = HostFact{Name: stored.Items[i].Name, Value: stored.Items[i].Value}
			cut.text(MaxInventoryTextBytes, &rows[i].Name, &rows[i].Value)
		}
		out := &ReportItems{Source: stored.Source, ReportList: reportList(rows, limit, max(len(stored.Items), stored.Total), order)}
		switch kind {
		case storage.HostListPackages:
			b.out.Packages = out
		case storage.HostListServices:
			b.out.Services = out
		default:
			b.out.Listeners = out
		}
		return nil
	}
}
