package operations

import (
	"context"
	"encoding/json"
	"slices"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/storage"
)

const (
	// packageInstallHosts install at a time, and packageInstallFailures stop
	// the rest: an update that breaks a host should not reach them all.
	packageInstallHosts    = 5
	packageInstallFailures = 1
	// packageCheckAge is how old a check may be to install on its hosts.
	packageCheckAge = 24 * time.Hour
)

// CheckPackagesRequest asks hosts what an update would change.
type CheckPackagesRequest struct {
	BulkRequest
	SecurityOnly bool
	// Vulnerability is one that Packages have, by the names of
	// ListVulnerabilities. Without SecurityOnly only they are updated.
	Vulnerability string
	Packages      []string
	RetryOf       string
}

// InstallPackagesRequest installs updates on the hosts of a check that have any.
type InstallPackagesRequest struct {
	Project string
	CheckID string
	// Agents, when given, are the only hosts of the check to install on.
	Agents  []string
	Restart bool
	RetryOf string
}

func (r *InstallPackagesRequest) scope() Scope {
	return Scope{Project: r.Project, BulkTask: r.CheckID}
}

func (s *Service) registerPackageUpdates() {
	audit := func(action string) *AuditSpec {
		return &AuditSpec{Category: storage.CategoryCommand, Action: action, Target: TargetProject}
	}
	s.CheckPackages = define(s, Spec{
		Name: "package_updates_check", Action: authz.HostsExec, Reach: ReachHost, HostUser: HostUserRuns, SideEffect: Additive, RateLimited: true, Audit: audit("package_updates.check"),
	}, s.checkPackages)
	s.InstallPackages = define(s, Spec{
		Name: "package_updates_install", Action: authz.HostsExec, Reach: ReachFiltered, HostUser: HostUserRuns, SideEffect: Destructive, RateLimited: true, Audit: audit("package_updates.install"),
	}, s.installPackages)
}

func (t *packageTask) title() string {
	if t.Vulnerability != "" {
		return t.Vulnerability
	}
	if t.SecurityOnly {
		return "security updates"
	}
	return "all updates"
}

func (s *Service) checkPackages(ctx context.Context, c *Call, req *CheckPackagesRequest) (*BulkTaskView, error) {
	if err := needAgents(c, &req.BulkRequest); err != nil {
		return nil, err
	}
	task := packageTask{SecurityOnly: req.SecurityOnly, Vulnerability: req.Vulnerability, Packages: req.Packages}
	if err := task.checkFix(); err != nil {
		return nil, err
	}
	c.setMeta("agents", len(req.Agents))
	setSelectorMeta(c, req.Selector)
	hosts := linuxHosts(c, "only Linux hosts with apt or dnf")
	return s.startPackageTask(ctx, c, &req.BulkRequest, &storage.BulkTask{Kind: bulkKindPackageCheck, RetryOf: req.RetryOf}, task, hosts)
}

func (s *Service) installPackages(ctx context.Context, c *Call, req *InstallPackagesRequest) (*BulkTaskView, error) {
	check, reach := c.Object.(*storage.BulkTask), c.visible()
	c.setMeta("check_id", check.ID)
	c.setMeta("restart", req.Restart)
	task := packageTask{CheckID: check.ID, Restart: req.Restart}
	switch {
	case check.Kind != bulkKindPackageCheck:
		return nil, Errorf(apierror.CodeInvalidArgument, "check_id is not a check for updates")
	case check.FinishedAt == 0:
		return nil, Errorf(apierror.CodeConflict, "the check is still running")
	case s.now().Sub(time.UnixMilli(check.FinishedAt)) > packageCheckAge:
		return nil, Errorf(apierror.CodeConflict, "the check is older than a day; check again")
	}
	var checked packageTask
	if check.Request == "" || json.Unmarshal([]byte(check.Request), &checked) != nil {
		return nil, Errorf(apierror.CodeConflict, "the stored check cannot be read; check again")
	}
	task.SecurityOnly, task.Vulnerability, task.Packages = checked.SecurityOnly, checked.Vulnerability, checked.Packages
	rows, err := s.db.BulkTasks().Hosts(ctx, reach, check.ID, storage.BulkHostFilter{States: []string{storage.BulkSucceeded}})
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "read task", Err: err}
	}
	var hosts []*storage.BulkTaskHost
	for _, h := range rows {
		if found := packageUpdatesOf(h); found == nil || len(found.Changes) == 0 || req.Agents != nil && !slices.Contains(req.Agents, h.AgentID) {
			continue
		}
		hosts = append(hosts, &storage.BulkTaskHost{HostID: h.HostID, AgentID: h.AgentID, Hostname: h.Hostname})
	}
	switch wanted := countDistinct(req.Agents); {
	case wanted > len(hosts):
		return nil, Errorf(apierror.CodeInvalidArgument, "the check found no updates on %d of the hosts", wanted-len(hosts))
	case len(hosts) == 0:
		return nil, Errorf(apierror.CodeConflict, "the check found no updates to install")
	}
	c.setMeta("agents", len(hosts))
	return s.startPackageTask(ctx, c, &BulkRequest{Selector: check.Selector, MaxConcurrency: packageInstallHosts},
		&storage.BulkTask{Kind: bulkKindPackageInstall, StopAfter: packageInstallFailures, RetryOf: req.RetryOf}, task, hosts)
}

func (s *Service) startPackageTask(
	ctx context.Context, c *Call, req *BulkRequest, t *storage.BulkTask, task packageTask, hosts []*storage.BulkTaskHost,
) (*BulkTaskView, error) {
	c.setMeta("security_only", task.SecurityOnly)
	if task.Vulnerability != "" {
		c.setMeta("vulnerability", task.Vulnerability)
		c.setMeta("packages", task.Packages)
	}
	t.Title = task.title()
	return s.startStoredTask(ctx, c, req, t, task, hosts)
}

// linuxHosts are the hosts of c; another system has failed already, because why.
func linuxHosts(c *Call, why string) []*storage.BulkTaskHost {
	hosts := taskHosts(c.Hosts)
	for _, h := range hosts {
		if i := slices.IndexFunc(c.Hosts, func(v *storage.Host) bool { return v.ID == h.HostID }); c.Hosts[i].OS != "linux" {
			h.State, h.Code, h.Error = storage.BulkFailed, bulkCodeUnsupported, why
		}
	}
	return hosts
}

// startStoredTask stores t with its request and begins it.
func (s *Service) startStoredTask(
	ctx context.Context, c *Call, req *BulkRequest, t *storage.BulkTask, request any, hosts []*storage.BulkTaskHost,
) (*BulkTaskView, error) {
	if s.links == nil && !s.bulk.kinds[t.Kind].stored {
		return nil, Errorf(apierror.CodeNotConfigured, "agent links not configured")
	}
	raw, err := json.Marshal(request)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "store task", Err: err}
	}
	t.Request = string(raw)
	if t, err = s.createBulkTask(ctx, c, req, t, "", hosts); err != nil {
		return nil, err
	}
	view := s.bulkTaskView(ctx, t, map[string]string{})
	if t.FinishedAt == 0 {
		s.bulk.start(ctx, t.ID, nil)
	}
	return &view, nil
}

func (s *Service) retryPackageTask(ctx context.Context, caller *Caller, t *storage.BulkTask, agents []string) (*BulkTaskView, error) {
	var task packageTask
	if t.Request == "" || json.Unmarshal([]byte(t.Request), &task) != nil {
		return nil, Errorf(apierror.CodeConflict, "the stored request cannot be read; send it again")
	}
	if t.Kind == bulkKindPackageCheck {
		return s.CheckPackages.Do(ctx, caller, &CheckPackagesRequest{
			BulkRequest:  BulkRequest{Project: t.ProjectID, Agents: agents, Selector: t.Selector, MaxConcurrency: t.MaxConcurrency},
			SecurityOnly: task.SecurityOnly, Vulnerability: task.Vulnerability, Packages: task.Packages, RetryOf: t.ID,
		})
	}
	return s.InstallPackages.Do(ctx, caller, &InstallPackagesRequest{
		Project: t.ProjectID, CheckID: task.CheckID, Agents: agents, Restart: task.Restart, RetryOf: t.ID,
	})
}
