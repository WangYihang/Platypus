package operations

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/resumable"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// A security scan and a config audit take up to minutes, so each runs as a
// resumable job: the caller may leave, a second one on the same host is refused
// while the first is active, and a restart of the server continues it. When the
// job is done, its result is stored as the scan or audit.

// scanJobRequest is how a job stores what to run.
var scanJobRequest = protojson.MarshalOptions{UseProtoNames: true}

// startScan starts the job of a scan on the host of c, which must be connected.
func (s *Service) startScan(ctx context.Context, c *Call, agentID, pluginID, method string, what proto.Message) (*ResumableJob, error) {
	if _, ok := s.links.Get(agentID); !ok {
		return nil, Errorf(apierror.CodeOffline, "agent %s not connected", agentID)
	}
	request, err := scanJobRequest.Marshal(what)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "store what to scan", Err: err}
	}
	return s.startJob(ctx, c, resumable.StartRequest{AgentID: agentID, PluginID: pluginID, Method: method, Request: request})
}

// finishedScan reads the result and the request of a job that is done.
func finishedScan(job *storage.ResumableJob, result, request proto.Message) error {
	lenient := protojson.UnmarshalOptions{DiscardUnknown: true}
	if err := lenient.Unmarshal(job.Result, result); err != nil {
		return err
	}
	return lenient.Unmarshal([]byte(job.RequestJSON), request)
}

// StoreFinishedScans has the runner store each scan and audit that is done.
func StoreFinishedScans(runner *resumable.Runner, db *storage.DB, links *core.AgentLinkService) {
	runner.RegisterCompletionHook(resumable.ConfigAuditPluginID, resumable.ConfigAuditMethod, ConfigAuditCompletionHook(db))
	for _, goos := range []string{"linux", "windows"} {
		runner.RegisterCompletionHook(resumable.SecurityPluginID(goos), resumable.SecurityScanMethod, SecurityScanCompletionHook(db, links))
	}
}

// jobTook is when a job began, in seconds, and how long it took: the scan is all
// of the job, not only its last segment.
func jobTook(job *storage.ResumableJob) (startedAt int64, elapsedMs uint64) {
	return job.CreatedAt / 1000, uint64(max(job.FinishedAt-job.CreatedAt, 0))
}

// ConfigAuditCompletionHook stores a finished config_audit job as an audit of
// the host. One of only some auditors keeps what the others found last.
func ConfigAuditCompletionHook(db *storage.DB) resumable.CompletionHook {
	return func(ctx context.Context, job *storage.ResumableJob) error {
		var resp v2pb.ConfigAuditResponse
		var req v2pb.ConfigAuditRequest
		if err := finishedScan(job, &resp, &req); err != nil {
			return err
		}
		resp.StartedAtUnix, resp.ElapsedMs = jobTook(job)
		audit, leaks := BuildConfigAuditRows(job.ProjectID, job.HostID, &resp)
		if len(req.GetAuditorIds()) > 0 || len(req.GetCategories()) > 0 {
			prev, prevLeaks, err := db.ConfigAudits().LatestForHost(ctx, job.HostID)
			switch {
			case err == nil:
				audit, leaks = MergePartialAudit(audit, leaks, prev, prevLeaks, &resp)
			case !errors.Is(err, storage.ErrNotFound):
				return err
			}
		}
		return db.ConfigAudits().Save(ctx, audit, leaks)
	}
}

// SecurityScanCompletionHook is ConfigAuditCompletionHook for security_scan jobs.
// The checks that come from the inventory run again with it.
func SecurityScanCompletionHook(db *storage.DB, links *core.AgentLinkService) resumable.CompletionHook {
	return func(ctx context.Context, job *storage.ResumableJob) error {
		var resp v2pb.SecurityScanResponse
		var req v2pb.SecurityScanRequest
		if err := finishedScan(job, &resp, &req); err != nil {
			return err
		}
		resp.StartedAtUnix, resp.ElapsedMs = jobTook(job)
		partial := len(req.GetCheckIds()) > 0 || len(req.GetCategories()) > 0
		if err := storeSecurityScan(ctx, db, job, &resp, partial); err != nil {
			return err
		}
		if !partial || len(req.GetCheckIds()) > 0 {
			if err := collectSecurity(ctx, db, links, job, req.GetCheckIds()); err != nil {
				return err
			}
		}
		return countFound(ctx, db, job, &resp, &req, partial)
	}
}

func storeSecurityScan(ctx context.Context, db *storage.DB, job *storage.ResumableJob, resp *v2pb.SecurityScanResponse, partial bool) error {
	if partial && len(resp.GetChecks()) == 0 {
		return nil // all that was asked for comes from the inventory
	}
	scan, findings := buildStorageRows(job.ProjectID, job.HostID, resp)
	if partial {
		prev, prevFindings, err := db.SecurityScans().LatestForHost(ctx, job.HostID)
		switch {
		case err == nil:
			scan, findings = mergePartialScan(scan, findings, prev, prevFindings, resp)
		case !errors.Is(err, storage.ErrNotFound):
			return err
		}
	}
	return db.SecurityScans().Save(ctx, scan, findings)
}

// collectSecurity collects again the inventory that checks come from, that of all
// the host has without checks. A failure is in the status of the kind.
func collectSecurity(ctx context.Context, db *storage.DB, links *core.AgentLinkService, job *storage.ResumableJob, checks []string) error {
	inv, err := db.SecurityScans().InventoryForHost(ctx, storage.AllHosts(), job.HostID)
	if err != nil {
		return err
	}
	kinds := inv.Kinds(checks)
	if len(kinds) == 0 {
		return nil
	}
	host, err := db.Hosts().GetByID(ctx, job.HostID)
	if err != nil {
		return err
	}
	for _, kind := range kinds {
		one, cancel := context.WithTimeout(ctx, inventory.Timeout)
		if err := inventory.Refresh(one, links, db, host, kind, storage.InventoryTriggerManual); err != nil {
			log.L.Warn("security scan: collect inventory", "host_id", host.ID, "kind", kind, "error", err.Error())
		}
		cancel()
	}
	return nil
}

// countFound sets job.Found to the problems that the Security page has now for
// the checks that ran.
func countFound(
	ctx context.Context, db *storage.DB, job *storage.ResumableJob, resp *v2pb.SecurityScanResponse, req *v2pb.SecurityScanRequest, partial bool,
) error {
	_, findings, err := db.SecurityScans().LatestForHost(ctx, job.HostID)
	if err != nil && !errors.Is(err, storage.ErrNotFound) {
		return err
	}
	inv, err := db.SecurityScans().InventoryForHost(ctx, storage.AllHosts(), job.HostID)
	if err != nil {
		return err
	}
	found, counts := inv.Apply(findings)
	if partial {
		ran := slices.Clone(req.GetCheckIds())
		for _, c := range resp.GetChecks() {
			ran = append(ran, c.GetId())
		}
		counts = storage.CountSeverities(slices.DeleteFunc(found, func(f *storage.SecurityFinding) bool { return !slices.Contains(ran, f.CheckID) }))
	}
	job.Found = &counts
	return nil
}

// JobMayRun asks before each segment of a job whether who started it may still
// do so on its host (resumable.Runner.SetMayRun). A refusal wraps
// resumable.ErrNotAllowed.
func (s *Service) JobMayRun(ctx context.Context, job *storage.ResumableJob) error {
	err := s.jobMayRun(ctx, job)
	if no, ok := errors.AsType[*authz.Denied](err); ok {
		return fmt.Errorf("%w: %s", resumable.ErrNotAllowed, no.Msg)
	}
	return err
}

func (s *Service) jobMayRun(ctx context.Context, job *storage.ResumableJob) error {
	// With its task: also the token that it was started with, and the user of
	// the hosts.
	t, err := s.db.BulkTasks().Get(ctx, storage.AllHosts(), job.ID)
	switch {
	case t != nil:
		may, err := s.bulk.creatorAs(ctx, t)
		if err != nil {
			return err
		}
		return s.mustReach(ctx, may.Hosts, job.HostID)
	case !errors.Is(err, storage.ErrNotFound):
		return err
	}
	caller, err := storedCaller(ctx, s.db, job.CreatedBy, "", OriginSchedule)
	if err != nil {
		return err
	}
	// What the method itself needs: rpc:invoke comes on top only for who
	// called it by its name.
	rule, _ := systemPluginRule(job.PluginID, job.Method)
	needs := slices.Clone(rule.needs)
	if len(needs) == 0 {
		needs = []authz.Action{authz.RPCInvoke}
	}
	for _, action := range needs {
		may, err := s.accessInProject(ctx, caller, action, job.ProjectID)
		if err != nil {
			return err
		}
		if err := s.mustReach(ctx, may.Hosts, job.HostID); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) mustReach(ctx context.Context, reach storage.HostReach, hostID string) error {
	seen, err := s.db.Hosts().Reached(ctx, reach, hostID)
	if err == nil && !seen[hostID] {
		err = &authz.Denied{Kind: authz.ErrForbidden, Msg: "the host is not one of theirs"}
	}
	return err
}
