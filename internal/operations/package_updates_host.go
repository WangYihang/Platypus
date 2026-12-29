package operations

import (
	"cmp"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/hostfacts/packageaudit"
	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// The kinds of package update tasks. Their stored request is a packageTask, a
// host's result a PackageUpdates.
const (
	bulkKindPackageCheck   = "package_check"
	bulkKindPackageInstall = "package_install"
)

// Codes of a host in a package update task.
const (
	bulkCodeUnsupported = "unsupported"
	bulkCodeNotRoot     = "not_root"
	bulkCodeNoSecurity  = "no_security_list"
	bulkCodeInterrupted = "interrupted"
	bulkCodeNotBack     = "not_back"
	bulkCodeTimeout     = "timeout"
)

const (
	// updateRunLimit is how long the package manager may work.
	updateRunLimit    = time.Hour
	updateCallTimeout = 30 * time.Second
)

//go:embed package_updates.sh
var packageUpdatesScript string

// packageTask is the stored request of a package update task.
type packageTask struct {
	SecurityOnly bool `json:"security_only"`
	// Vulnerability is what the update is for, and Packages has it. Without
	// SecurityOnly only they are updated, and what they need.
	Vulnerability string   `json:"vulnerability,omitempty"`
	Packages      []string `json:"packages,omitempty"`
	// Restart restarts a host after the install if it needs that.
	Restart bool `json:"restart,omitempty"`
	// CheckID is the check whose hosts it installs on.
	CheckID string `json:"check_id,omitempty"`
}

// updateFailures are the exit codes of package_updates.sh that have a meaning.
var updateFailures = map[int]bulkOutcome{
	69: {code: bulkCodeUnsupported, err: "the host has neither apt nor dnf"},
	75: {code: storage.BulkCodeBusy, err: "another program is installing packages on the host"},
	77: {code: bulkCodeNotRoot, err: "the agent does not run as root, so it cannot install packages"},
	78: {code: bulkCodeNoSecurity, err: "the repositories of the host do not say which updates are for security"},
}

var updateErrorLine = regexp.MustCompile(`^(E|Error|dpkg: error[^:]*): `)

func updateFailed(code, why string) bulkOutcome {
	return bulkOutcome{state: storage.BulkFailed, code: code, err: why}
}

// packageKind is a check, or an install.
func (b *BulkTasks) packageKind(install bool) bulkKind {
	act := ""
	if install {
		act = ActInstallUpdates
	}
	return bulkKind{
		action: authz.HostsExec, hostUser: HostUserRuns, category: storage.CategoryCommand, act: act,
		prepare: func(ctx context.Context, t *storage.BulkTask, _ string) (*bulkWork, error) {
			var req packageTask
			if err := json.Unmarshal([]byte(t.Request), &req); err != nil {
				return nil, errors.New("bad package update request")
			}
			unsettled, err := b.unsettledRuns(ctx, t.RetryOf)
			if err != nil {
				return nil, fmt.Errorf("%w: %w", errNotNow, err)
			}
			return &bulkWork{
				timeout: updateRunLimit + b.updateBack + 5*time.Minute,
				run: func(ctx context.Context, h *storage.Host, as authz.HostUser, progress func(string)) bulkOutcome {
					u := &hostUpdate{b: b, task: t, host: h, as: as, req: req, install: install, progress: progress}
					u.Run = cmp.Or(unsettled[h.ID], t.ID)
					out := u.do(ctx)
					u.Phase = ""
					if out.state != storage.BulkOffline {
						out.result = u.result()
					}
					return out
				},
			}, nil
		},
	}
}

// unsettledRuns are the runs on the hosts of task that the server lost sight
// of, by host. They may still go on, so a retry looks for them first.
func (b *BulkTasks) unsettledRuns(ctx context.Context, task string) (map[string]string, error) {
	if task == "" {
		return nil, nil
	}
	hosts, err := b.db.BulkTasks().Hosts(ctx, storage.AllHosts(), task, storage.BulkHostFilter{States: []string{storage.BulkUnknown}})
	if err != nil {
		return nil, err
	}
	runs := map[string]string{}
	for _, h := range hosts {
		runs[h.HostID] = task
		if was := packageUpdatesOf(h); was != nil && was.Run != "" {
			runs[h.HostID] = was.Run
		}
	}
	return runs, nil
}

func packageUpdatesOf(h *storage.BulkTaskHost) *PackageUpdates {
	var u PackageUpdates
	if h.Result == "" || json.Unmarshal([]byte(h.Result), &u) != nil {
		return nil
	}
	return &u
}

// hostUpdate is one check or install on one host. The package manager runs
// outside of the agent, so a call that fails is simply made again.
type hostUpdate struct {
	b        *BulkTasks
	task     *storage.BulkTask
	host     *storage.Host
	as       authz.HostUser
	req      packageTask
	install  bool
	progress func(string)
	PackageUpdates
	report updateReport
}

func (u *hostUpdate) result() string {
	raw, err := json.Marshal(u.PackageUpdates)
	if err != nil {
		return ""
	}
	return string(raw)
}

func (u *hostUpdate) in(phase string) {
	if phase != "" && phase != u.Phase {
		u.Phase = phase
		u.progress(u.result())
	}
}

func (u *hostUpdate) do(ctx context.Context) bulkOutcome {
	u.in("starting")
	verb := "check"
	if u.install {
		verb = "install"
	}
	args := []string{"start", u.Run, verb, "all", packageUpdatesScript}
	if u.req.Vulnerability != "" {
		args[3] = "packages"
		args = append(args, strings.Join(u.req.Packages, " "))
		u.Fix = &PackageFix{Vulnerability: u.req.Vulnerability, Package: u.req.Packages[0]}
	}
	if u.req.SecurityOnly {
		args[3] = "security"
	}
	limit := time.Now().Add(updateRunLimit)
	// The host takes the same run once only, so it can be asked again.
	started, failed := u.ask(ctx, limit, true, args...)
	switch {
	case failed != nil:
		return *failed
	case started.ExitCode != 0:
		return u.exited(int(started.ExitCode), string(started.Stderr))
	}
	switch failed := u.follow(ctx, limit); {
	case failed != nil && u.Fix != nil:
		return u.fixFailed(*failed)
	case failed != nil:
		return *failed
	case u.install:
		return u.finish(ctx)
	case u.Fix != nil:
		return u.fixChecked(ctx)
	}
	return bulkOutcome{state: storage.BulkSucceeded}
}

// follow waits for the end of the run, nil when it went well.
func (u *hostUpdate) follow(ctx context.Context, limit time.Time) *bulkOutcome {
	for {
		ex, failed := u.ask(ctx, limit, false, "poll", u.Run)
		if failed != nil {
			return failed
		}
		r := parseUpdateReport(string(ex.Stdout))
		switch r.state {
		case updateRunEnded, updateRunGone:
			run, phase, fix := u.Run, u.Phase, u.Fix
			u.PackageUpdates, u.report = r.PackageUpdates, r
			u.Run, u.Phase, u.Fix = run, phase, fix
			if r.state == updateRunGone {
				out := updateFailed(bulkCodeInterrupted, "the run on the host ended without a result, as when the host restarts")
				return &out
			}
			if r.code != 0 {
				out := u.exited(r.code, r.Log)
				return &out
			}
			return nil
		}
		u.in(r.phase)
		if !u.pause(ctx, limit) {
			out := bulkOutcome{state: storage.BulkUnknown, code: bulkCodeTimeout, err: "it still runs on the host after an hour"}
			return &out
		}
	}
}

// exited says why the script ended with code, from what it wrote.
func (u *hostUpdate) exited(code int, wrote string) bulkOutcome {
	if code == 77 && u.as.Name() != "" {
		return updateFailed(bulkCodeNotRoot, "only root can do this: your role works on hosts as the user "+u.as.Name())
	}
	if known, ok := updateFailures[code]; ok {
		return updateFailed(known.code, known.err)
	}
	why, first := fmt.Sprintf("exit status %d", code), ""
	for line := range strings.Lines(wrote) {
		line = strings.TrimSpace(line)
		// apt first complains of a signature that it could not even fetch.
		if strings.HasPrefix(line, "E: Failed to fetch") {
			first = line
			break
		}
		if first == "" && updateErrorLine.MatchString(line) {
			first = line
		}
	}
	if first != "" {
		why += ": " + TruncateForAudit(first, 300)
	}
	return updateFailed(bulkCodeExitNonzero, why)
}

// finish collects the packages again, and restarts the host if that is wanted
// and needed.
func (u *hostUpdate) finish(ctx context.Context) bulkOutcome {
	u.in("collecting")
	done := bulkOutcome{state: storage.BulkSucceeded}
	var before []*storage.VulnerablePackage
	if u.Fix != nil {
		before, _, _ = u.b.db.Vulnerabilities().HostPackages(ctx, u.host.ID, u.req.Packages)
	}
	look := func() (waits bool) {
		u.Restart = u.b.packages(ctx, u.host)
		if u.Fix != nil {
			done.code, waits = u.fixInstalled(ctx, before)
		}
		return waits || u.Restart == packageaudit.Needed
	}
	if !look() || !u.req.Restart {
		return done
	}
	limit := time.Now().Add(u.b.updateBack)
	boot, failed := u.ask(ctx, limit, false, "booted")
	if failed != nil {
		return *failed
	}
	u.in("restarting")
	told := u.b.tellWorkers(ctx, u.task, ActRestartHost, u.host)
	// Not again: the second one could reach the host after its restart.
	ex, err := u.call(ctx, "restart")
	if err == nil && ex.ExitCode != 0 {
		told.ended(u.host.ID, ActFailed)
		return updateFailed(bulkCodeExitNonzero, "the updates are installed, but the host did not restart: "+TruncateForAudit(string(ex.Stderr), 300))
	}
	for u.pause(ctx, limit) {
		now, err := u.call(ctx, "booted")
		if err == nil && now.ExitCode == 0 && string(now.Stdout) != string(boot.Stdout) {
			told.ended(u.host.ID, ActDone)
			u.in("collecting")
			// Nothing of before runs any more, but it may be the old kernel.
			u.report.uses, u.report.reboot = nil, false
			look()
			u.Restart = "done"
			return done
		}
	}
	told.ended(u.host.ID, ActUnknown)
	return updateFailed(bulkCodeNotBack, "the updates are installed, but the host was not back 10 minutes after its restart")
}

// collectPackages reads the packages of the host again and says whether it needs a
// restart. Nothing depends on it but that.
func (b *BulkTasks) collectPackages(ctx context.Context, h *storage.Host) string {
	pol, err := b.db.InventoryPolicies().Effective(ctx, h.ProjectID, h.ID)
	if err != nil || policyMode(pol) == storage.InventoryModeDisabled {
		return packageaudit.NotKnown
	}
	cctx, cancel := context.WithTimeout(ctx, inventory.Timeout)
	defer cancel()
	_, _, err = inventory.RefreshAudit(cctx, b.links, b.db, h, storage.InventoryKindPackageAudit, storage.InventoryTriggerManual)
	if err != nil {
		log.Warn("package updates: collect the packages of host %s: %v", h.ID, err)
		return packageaudit.NotKnown
	}
	items, _, _, err := b.db.HostAudits(storage.InventoryKindPackageAudit).List(ctx,
		storage.AuditItemFilter{HostID: h.ID, Types: []string{packageaudit.TypeRestart}}, storage.PageOpts{Limit: 1})
	if err != nil || len(items) == 0 {
		return packageaudit.NotKnown
	}
	var it packageaudit.Item
	raw, _ := items[0].Item.(json.RawMessage)
	if json.Unmarshal(raw, &it) != nil || it.Restart == nil {
		return packageaudit.NotKnown
	}
	return it.Restart.State
}

// ask makes a call until the host answers it, or limit. With now, a host that
// is not connected is told to be offline at once.
func (u *hostUpdate) ask(ctx context.Context, limit time.Time, now bool, args ...string) (*v2pb.ExecResponse, *bulkOutcome) {
	for {
		ex, err := u.call(ctx, args...)
		if err == nil {
			return ex, nil
		}
		var refused *agentRefusal
		out := callFailed(u.host.AgentID, err)
		if _, no := errors.AsType[*core.HostUserError](err); no {
			return nil, &out
		}
		switch {
		case errors.As(err, &refused):
			out = updateFailed(bulkCodeAgentError, err.Error())
			return nil, &out
		case now && out.state == storage.BulkOffline:
			return nil, &out
		case out.state == storage.BulkUnknown:
			now = false // it may have begun
		}
		if !u.pause(ctx, limit) {
			out = bulkOutcome{state: storage.BulkUnknown, code: bulkCodeNoReply, err: "the agent did not come back: " + err.Error()}
			return nil, &out
		}
	}
}

// agentRefusal is an answer of the agent that it did not run the command.
type agentRefusal struct{ why string }

func (e *agentRefusal) Error() string { return e.why }

func (u *hostUpdate) call(ctx context.Context, args ...string) (*v2pb.ExecResponse, error) {
	return u.b.shell(ctx, u.as, u.host.AgentID, updateCallTimeout, append([]string{packageUpdatesScript, "platypus-update"}, args...)...)
}

// shell runs sh -c with args on a host as the user as. An answer that the agent did not run it
// is an *agentRefusal.
func (b *BulkTasks) shell(ctx context.Context, as authz.HostUser, agentID string, timeout time.Duration, args ...string) (*v2pb.ExecResponse, error) {
	cctx, cancel := context.WithTimeout(ctx, timeout+execReplyGrace)
	defer cancel()
	resp, err := core.CallAgentRPC(cctx, b.links, as, agentID, &v2pb.RpcRequest{Payload: &v2pb.RpcRequest_Exec{Exec: &v2pb.ExecRequest{
		Command: "sh", Args: append([]string{"-c"}, args...), TimeoutMs: uint32(timeout.Milliseconds()),
	}}})
	switch {
	case err != nil:
		return nil, err
	case resp.GetError() != "":
		return nil, &agentRefusal{resp.GetError()}
	case resp.GetExec() == nil:
		return nil, errors.New("unexpected response")
	case resp.GetExec().GetError() != "":
		return nil, &agentRefusal{resp.GetExec().GetError()}
	}
	return resp.GetExec(), nil
}

// pause waits until the next look at the host; false: there is no time left.
func (u *hostUpdate) pause(ctx context.Context, limit time.Time) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(u.b.updatePoll):
		return time.Now().Before(limit)
	}
}
