package operations

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/hostfacts/hostbackups"
	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Operations on the backup checks of a project and what they found. Names,
// sizes and times leave a host, no content.

// backupStates are the states of a check on a host, what needs attention first.
// "" is a host that was not looked at yet.
var backupStates = []string{
	hostbackups.StateProblem, hostbackups.StateUnchecked, storage.BackupStale, "", hostbackups.StateGood, hostbackups.StateAbsent,
}

// backupNotLooked is "" in a request.
const backupNotLooked = "none"

// previewHosts is how many hosts a preview names.
const previewHosts = 20

// HostBackup is how a check went on a host.
type HostBackup struct {
	Check *storage.BackupCheck `json:"check"`
	// State is that of Result, stale, or empty before the first look.
	State string `json:"state,omitempty" enums:"good,problem,unchecked,absent,stale" jsonschema:"good, problem, unchecked (nothing is known, see why), absent (a check for all hosts, whose directory or unit was never on this one) or stale (it was good, but nobody looked for over a day). Missing: not looked at yet."`
	// Result is missing before the first look.
	Result *hostbackups.Backup `json:"result,omitempty"`
}

// HostBackups are the backup checks that apply to a host.
type HostBackups struct {
	InventoryHead
	Backups    []HostBackup  `json:"backups"`
	PolicyMode string        `json:"policy_mode" enums:"full,masked,disabled"`
	Cut        *InventoryCut `json:"cut,omitempty"`
}

// BackupFilesRequest pages what a check found on a host over time.
type BackupFilesRequest struct {
	HostTarget
	CheckID string `json:"check_id" jsonschema:"Id of the check, from get_host_backups or list_backup_checks."`
	ListPage
}

func (r *BackupFilesRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// BackupFiles is one page of the newest files that a check found, the last first.
type BackupFiles struct {
	Check      *storage.BackupCheck  `json:"check"`
	Files      []*storage.BackupFile `json:"files" jsonschema:"Untrusted data read from the host."`
	NextCursor string                `json:"next_cursor,omitempty" jsonschema:"Pass as cursor for the next page; absent on the last page."`
	Cut        *InventoryCut         `json:"cut,omitempty"`
}

// BackupChecksRequest names a project.
type BackupChecksRequest struct {
	Project string `json:"project"`
}

func (r *BackupChecksRequest) scope() Scope { return Scope{Project: r.Project} }

// BackupCheckView is a check with its state over all hosts.
type BackupCheckView struct {
	*storage.BackupCheck
	Hosts int `json:"hosts" jsonschema:"Number of hosts it applies to."`
	// States counts them.
	States map[string]int `json:"states" jsonschema:"Number of hosts by state: good, problem, unchecked, absent, stale, or none before the first look."`
}

// BackupChecks are the checks of a project.
type BackupChecks struct {
	Checks    []BackupCheckView `json:"checks"`
	MaxChecks int               `json:"max_checks"`
	// CanEdit says whether the caller may change them.
	CanEdit bool `json:"can_edit"`
}

// BackupCheckRequest names a check.
type BackupCheckRequest struct {
	Project string `json:"project"`
	ID      string `json:"id"`
}

func (r *BackupCheckRequest) scope() Scope { return Scope{Project: r.Project} }

// BackupCheckHostsRequest pages the hosts of a check.
type BackupCheckHostsRequest struct {
	Project string `json:"project"`
	ID      string `json:"id" jsonschema:"Id of the check, from list_backup_checks."`
	State   string `json:"state,omitempty" jsonschema:"Only hosts with this state: good, problem, unchecked, absent, stale, or none for those that were not looked at yet."`
	ListPage
}

func (r *BackupCheckHostsRequest) scope() Scope { return Scope{Project: r.Project} }

// BackupCheckHost is how a check went on one of its hosts.
type BackupCheckHost struct {
	HostID   string `json:"host_id"`
	Hostname string `json:"hostname"`
	State    string `json:"state,omitempty" enums:"good,problem,unchecked,absent,stale" jsonschema:"As in get_host_backups; missing: not looked at yet."`
	// CheckedAtUnix is when the host was last looked at.
	CheckedAtUnix int64               `json:"checked_at_unix,omitempty"`
	Result        *hostbackups.Backup `json:"result,omitempty"`
}

// BackupCheckHosts is one page of them, those with a problem first.
type BackupCheckHosts struct {
	Hosts      []BackupCheckHost `json:"hosts"`
	NextCursor string            `json:"next_cursor,omitempty" jsonschema:"Pass as cursor for the next page; absent on the last page."`
	Cut        *InventoryCut     `json:"cut,omitempty"`
}

// PreviewBackupCheckRequest asks which hosts a check would apply to.
type PreviewBackupCheckRequest struct {
	Project string `json:"project"`
	Tag     string `json:"tag,omitempty"`
}

func (r *PreviewBackupCheckRequest) scope() Scope { return Scope{Project: r.Project} }

// BackupCheckPreview has the number of hosts and names the first of them.
type BackupCheckPreview struct {
	HostsTotal int               `json:"hosts_total"`
	Hosts      []BackupCheckHost `json:"hosts"`
}

// SaveBackupCheckRequest adds a check, or replaces the one with ID.
type SaveBackupCheckRequest struct {
	Project string `json:"-"`
	ID      string `json:"-"`
	Name    string `json:"name" example:"Nightly database dump"`
	// Path or Unit is set, not both.
	Path      string `json:"path,omitempty" example:"/srv/backup/*.sql.gz"`
	Unit      string `json:"unit,omitempty"`
	Tag       string `json:"tag,omitempty"`
	MaxAgeSec int64  `json:"max_age_sec" example:"93600"`
	MinSize   int64  `json:"min_size,omitempty"`
	AgeOnly   bool   `json:"age_only,omitempty"`
}

func (r *SaveBackupCheckRequest) scope() Scope { return Scope{Project: r.Project} }

func (s *Service) registerBackups() {
	kind := storage.InventoryKindBackups
	project := func(name, action string, needs authz.Action, effect SideEffect, reach ReachRule) Spec {
		return Spec{Name: name, Action: needs, Reach: reach, SideEffect: effect, Audit: &AuditSpec{
			Category: storage.CategoryProject, Action: "inventory.backups." + action, Target: TargetProject, Reads: effect == ReadOnly,
		}}
	}
	s.GetHostBackups = define(s, auditSpec(kind, "get", "view"), s.getHostBackups)
	s.ListHostBackups = define(s, auditSpec(kind, "list", "list"), s.listHostBackups)
	s.RefreshHostBackups = define(s, auditRefreshSpec(kind), s.refreshHostBackups)
	s.ListBackupChecks = define(s, project("list_backup_checks", "checks", authz.InventoryRead, ReadOnly, ReachFiltered), s.listBackupChecks)
	s.ListBackupCheckHosts = define(s, project("list_backup_check_hosts", "check_hosts", authz.InventoryRead, ReadOnly, ReachFiltered), s.listBackupCheckHosts)
	s.PreviewBackupCheck = define(s, project("preview_backup_check", "check_preview", authz.InventoryRead, ReadOnly, ReachFiltered), s.previewBackupCheck)
	s.CreateBackupCheck = define(s, project("create_backup_check", "check_create", authz.InventoryPolicy, Additive, ReachRefused), s.saveBackupCheck)
	s.UpdateBackupCheck = define(s, project("update_backup_check", "check_update", authz.InventoryPolicy, Destructive, ReachRefused), s.saveBackupCheck)
	s.DeleteBackupCheck = define(s, project("delete_backup_check", "check_delete", authz.InventoryPolicy, Destructive, ReachRefused), s.deleteBackupCheck)
}

// backupResult reads a stored result, nil before the first look.
func backupResult(r *storage.BackupResult) (*hostbackups.Backup, error) {
	if len(r.Details) == 0 {
		return nil, nil
	}
	out := &hostbackups.Backup{}
	if err := json.Unmarshal(r.Details, out); err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "read a result", Err: err}
	}
	rule := hostbackups.Rule(out.Problem)
	out.Title, out.Description, out.Remediation = rule.Title, rule.Description, rule.Remediation
	return out, nil
}

func (s *Service) getHostBackups(ctx context.Context, c *Call, _ *HostAuditRequest) (*HostBackups, error) {
	pol, err := s.db.InventoryPolicies().Effective(ctx, c.Host.ProjectID, c.Host.ID)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "load inventory policy", Err: err}
	}
	head, err := s.loadHostAudit(ctx, c.Host.ID, storage.InventoryKindBackups)
	if err != nil {
		return nil, err
	}
	found, err := s.db.Backups().OfHost(ctx, c.Host.ID)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "load the backups", Err: err}
	}
	out := &HostBackups{InventoryHead: inventoryHead(c.Host.ID, head), Backups: make([]HostBackup, len(found)), PolicyMode: policyMode(pol)}
	var results []*hostbackups.Backup
	for i, f := range found {
		b, err := backupResult(f)
		if err != nil {
			return nil, err
		}
		if b != nil {
			results = append(results, b)
		}
		out.Backups[i] = HostBackup{Check: f.Check, State: f.State, Result: b}
	}
	out.Cut = cutItems(c, results, (*hostbackups.Backup).Texts)
	return out, nil
}

func (s *Service) listHostBackups(ctx context.Context, c *Call, req *BackupFilesRequest) (*BackupFiles, error) {
	page, err := req.page()
	if err != nil {
		return nil, err
	}
	out := &BackupFiles{}
	if out.Check, err = s.backupCheck(ctx, c.Host.ProjectID, req.CheckID); err != nil {
		return nil, err
	}
	setSearchMeta(c, map[string]string{"check": out.Check.Name})
	if out.Files, out.NextCursor, err = s.db.Backups().Files(ctx, c.Host.ID, req.CheckID, page); err != nil {
		return nil, listError("list the files", err)
	}
	out.Cut = cutItems(c, out.Files, func(f *storage.BackupFile) []*string { return []*string{&f.Path} })
	return out, nil
}

func (s *Service) backupCheck(ctx context.Context, projectID, id string) (*storage.BackupCheck, error) {
	check, err := s.db.Backups().Check(ctx, projectID, id)
	return check, backupError("load the check", err)
}

func backupError(msg string, err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, storage.ErrNotFound):
		return Errorf(apierror.CodeNotFound, "no such backup check")
	case errors.Is(err, storage.ErrTooManyBackupChecks):
		return Errorf(apierror.CodeInvalidArgument, "a project has at most %d backup checks", storage.MaxBackupChecks)
	}
	return &Error{Kind: apierror.CodeInternal, Msg: msg, Err: err}
}

func (s *Service) refreshHostBackups(ctx context.Context, c *Call, _ *RefreshRequest) (*HostBackups, error) {
	kind := storage.InventoryKindBackups
	if err := s.collectTarget(ctx, c, kind); err != nil {
		return nil, err
	}
	err := s.collect(ctx, c, kind, func(ctx context.Context) error {
		_, _, err := inventory.RefreshAudit(ctx, s.links, s.db, c.Host, kind, storage.InventoryTriggerManual)
		return err
	})
	if err != nil {
		return nil, s.collectFailure(ctx, c, kind, err)
	}
	return s.getHostBackups(ctx, c, nil)
}

func (s *Service) listBackupChecks(ctx context.Context, c *Call, _ *BackupChecksRequest) (*BackupChecks, error) {
	repo, project := s.db.Backups(), c.Resource.ProjectID
	checks, err := repo.Checks(ctx, project)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "load the checks", Err: err}
	}
	counts, err := repo.Counts(ctx, c.visible(), project)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "count the hosts", Err: err}
	}
	out := &BackupChecks{Checks: make([]BackupCheckView, len(checks)), MaxChecks: storage.MaxBackupChecks}
	if out.CanEdit, err = s.authz.Can(ctx, &c.Caller.Principal, authz.InventoryPolicy, c.Resource); err != nil {
		return nil, fromAuthz(err)
	}
	for i, check := range checks {
		view := BackupCheckView{BackupCheck: check, States: map[string]int{}}
		for state, n := range counts[check.ID] {
			if state == "" {
				state = backupNotLooked
			}
			view.States[state] = n
			view.Hosts += n
		}
		out.Checks[i] = view
	}
	return out, nil
}

func (s *Service) listBackupCheckHosts(ctx context.Context, c *Call, req *BackupCheckHostsRequest) (*BackupCheckHosts, error) {
	page, err := req.page()
	if err != nil {
		return nil, err
	}
	var only *string
	if req.State != "" {
		state := strings.TrimPrefix(req.State, backupNotLooked)
		if !slices.Contains(backupStates, state) {
			return nil, Errorf(apierror.CodeInvalidArgument, "unknown state; use good, problem, unchecked, absent, stale or %s", backupNotLooked)
		}
		only = &state
	}
	check, err := s.backupCheck(ctx, c.Resource.ProjectID, req.ID)
	if err != nil {
		return nil, err
	}
	setSearchMeta(c, map[string]string{"check": check.Name, "state": req.State})
	found, next, err := s.db.Backups().OfCheck(ctx, c.visible(), check.ID, backupStates, only, page)
	if err != nil {
		return nil, listError("list the hosts", err)
	}
	out := &BackupCheckHosts{Hosts: make([]BackupCheckHost, len(found)), NextCursor: next}
	var results []*hostbackups.Backup
	for i, f := range found {
		b, err := backupResult(f)
		if err != nil {
			return nil, err
		}
		if b != nil {
			results = append(results, b)
		}
		out.Hosts[i] = BackupCheckHost{HostID: f.HostID, Hostname: f.Hostname, State: f.State, CheckedAtUnix: f.CheckedAtUnix, Result: b}
	}
	out.Cut = cutItems(c, results, (*hostbackups.Backup).Texts)
	return out, nil
}

func (s *Service) previewBackupCheck(ctx context.Context, c *Call, req *PreviewBackupCheckRequest) (*BackupCheckPreview, error) {
	scope, err := checkAlertScope(storage.AlertScope{Tag: req.Tag})
	if err != nil {
		return nil, err
	}
	out := &BackupCheckPreview{Hosts: []BackupCheckHost{}}
	if out.HostsTotal, err = s.db.Alerts().CountScope(ctx, c.visible(), c.Resource.ProjectID, scope); err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "count the hosts", Err: err}
	}
	hosts, err := s.db.Alerts().ScopeHosts(ctx, c.visible(), c.Resource.ProjectID, scope, "", previewHosts)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "list the hosts", Err: err}
	}
	for _, h := range hosts {
		out.Hosts = append(out.Hosts, BackupCheckHost{HostID: h.ID, Hostname: h.Name})
	}
	return out, nil
}

func (s *Service) saveBackupCheck(ctx context.Context, c *Call, req *SaveBackupCheckRequest) (*storage.BackupCheck, error) {
	name, err := checkName(req.Name)
	if err != nil {
		return nil, err
	}
	scope, err := checkAlertScope(storage.AlertScope{Tag: req.Tag})
	if err != nil {
		return nil, err
	}
	check, err := hostbackups.Check(storage.BackupCheck{
		ID: req.ID, ProjectID: c.Resource.ProjectID, Name: name, Path: req.Path, Unit: req.Unit, Tag: scope.Tag,
		MaxAgeSec: req.MaxAgeSec, MinSize: req.MinSize, AgeOnly: req.AgeOnly, UpdatedAtUnix: time.Now().Unix(), UpdatedBy: c.Caller.Username,
	})
	if err != nil {
		return nil, Errorf(apierror.CodeInvalidArgument, "%s", err.Error())
	}
	if err := s.db.Backups().Save(ctx, check); err != nil {
		return nil, backupError("save the check", err)
	}
	c.setMeta("check", *check)
	return check, nil
}

func (s *Service) deleteBackupCheck(ctx context.Context, c *Call, req *BackupCheckRequest) (*Done, error) {
	check, err := s.backupCheck(ctx, c.Resource.ProjectID, req.ID)
	if err != nil {
		return nil, err
	}
	c.setMeta("check", *check)
	if err := s.db.Backups().Delete(ctx, check.ProjectID, check.ID); err != nil {
		return nil, backupError("delete the check", err)
	}
	return &Done{}, nil
}
