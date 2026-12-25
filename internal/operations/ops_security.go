package operations

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	"github.com/google/uuid"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Host security scans: run one on a host (hosts:scan: it drives agent
// work and writes a row every hosts view shows), read the stored ones
// and the checks the agent offers (hosts:read), and the project's
// cross-host findings list (hosts:read).

// SecurityScanRequest runs a security scan. Empty CheckIDs and
// Categories run every check; otherwise the scan is partial and is
// merged with the host's previous one.
type SecurityScanRequest struct {
	HostTarget
	CheckIDs          []string `json:"check_ids,omitempty"`
	Categories        []string `json:"categories,omitempty"`
	PerCheckTimeoutMs uint32   `json:"per_check_timeout_ms,omitempty"`
}

func (r *SecurityScanRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// SecurityScanResult is a stored scan and its findings.
type SecurityScanResult struct {
	Scan     *storage.SecurityScan
	Findings []*storage.SecurityFinding
}

// GetSecurityScanRequest reads a host's latest scan, or the scan
// ScanID of that host.
type GetSecurityScanRequest struct {
	HostTarget
	ScanID string `json:"scan_id,omitempty"`
}

func (r *GetSecurityScanRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// HostHistoryRequest lists a host's stored runs, newest first, at most
// Limit (the storage bounds it).
type HostHistoryRequest struct {
	HostTarget
	Limit int `json:"limit,omitempty"`
}

func (r *HostHistoryRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// SecurityScans are scan rows without their findings.
type SecurityScans struct {
	Scans []*storage.SecurityScan
}

// SecurityChecks are the checks the host's agent offers.
type SecurityChecks struct {
	Checks []*v2pb.AvailableSecurityCheck
}

// ListFindingsRequest lists a project's current findings, the latest
// scan of each host, one keyset page at a time.
type ListFindingsRequest struct {
	Project string                     `json:"project"`
	Filter  storage.ListFindingsFilter `json:"-"`
}

func (r *ListFindingsRequest) scope() Scope { return Scope{Project: r.Project} }

// FindingsPage is one page; Total (first page only) counts at most
// storage.FindingsCountCap rows, Capped marks a lower bound.
type FindingsPage struct {
	Findings []*storage.SecurityFinding
	Next     string
	Total    *int
	Capped   bool
	// HostNames has the names of the findings' hosts by id.
	HostNames map[string]string
}

func scanAudit(action string) *AuditSpec {
	return &AuditSpec{Category: storage.CategoryAgent, Action: action, Target: TargetHost}
}

func (s *Service) registerSecurity() {
	s.SecurityScan = define(s, Spec{
		Name: "security_scan", Action: authz.HostsScan, Reach: ReachHost, SideEffect: Additive, Audit: scanAudit("security.scan"),
	}, s.securityScan)
	s.GetSecurityScan = define(s, Spec{Name: "get_security_scan", Action: authz.HostsRead, Reach: ReachHost}, s.getSecurityScan)
	s.ListSecurityScans = define(s, Spec{Name: "list_security_scans", Action: authz.HostsRead, Reach: ReachHost}, s.listSecurityScans)
	s.ListSecurityChecks = define(s, Spec{Name: "list_security_checks", Action: authz.HostsRead, Reach: ReachHost}, s.listSecurityChecks)
	s.ListFindings = define(s, Spec{Name: "list_security_findings", Action: authz.HostsRead, Reach: ReachFiltered}, s.listFindings)
	s.FindingsSummary = define(s, Spec{Name: "security_findings_summary", Action: authz.HostsRead, Reach: ReachFiltered}, s.findingsSummary)
}

// liveAgent returns the call's host agent, for the operations that ask
// it live; notConfigured is the message when the server has no links.
func (s *Service) liveAgent(c *Call, notConfigured string) (string, error) {
	if s.links == nil {
		return "", Errorf(apierror.CodeNotConfigured, "%s", notConfigured)
	}
	return needAgent(c)
}

// securityAgent is the host's agent, if it is new enough for the checks.
func (s *Service) securityAgent(c *Call) (string, error) {
	agentID, err := s.liveAgent(c, "live security scan not configured")
	if err != nil {
		return "", err
	}
	if c.Host.OS == "windows" && !plugincompat.Resolve(c.Host.AgentSupport).HasFeature(plugincompat.FeatureWindowsSecurity) {
		return "", Errorf(apierror.CodeNeedsAgentUpgrade, "the agent on this host is too old for the security checks of Windows: upgrade the agent")
	}
	return agentID, nil
}

func (s *Service) securityScan(ctx context.Context, c *Call, req *SecurityScanRequest) (*SecurityScanResult, error) {
	agentID, err := s.securityAgent(c)
	if err != nil {
		return nil, err
	}
	resp, err := s.callAgent(ctx, c, agentID, &v2pb.RpcRequest{
		Payload: &v2pb.RpcRequest_SecurityScan{SecurityScan: &v2pb.SecurityScanRequest{
			CheckIds: req.CheckIDs, Categories: req.Categories, PerCheckTimeoutMs: req.PerCheckTimeoutMs,
		}},
	}, false)
	if err != nil {
		return nil, err
	}
	src := resp.GetSecurityScan()
	if src == nil {
		return nil, Errorf(apierror.CodeUpstream, "agent returned empty scan response")
	}
	// As in configAudit.
	if src.GetError() != "" && len(src.GetChecks())+len(src.GetFindings()) == 0 {
		return nil, AgentError(src.GetError())
	}
	scan, findings := buildStorageRows(c.Resource.ProjectID, c.Host.ID, src)
	// A partial scan keeps the other checks' state from the previous
	// one, so re-running one check does not clear the rest.
	if len(req.CheckIDs) > 0 || len(req.Categories) > 0 {
		prev, prevFindings, err := s.db.SecurityScans().LatestForHost(ctx, c.Host.ID)
		switch {
		case err == nil:
			scan, findings = mergePartialScan(scan, findings, prev, prevFindings, src)
		case !errors.Is(err, storage.ErrNotFound):
			log.L.Warn("security_scan: load prior scan for merge failed", "host_id", c.Host.ID, "error", err.Error())
		}
	}
	c.setMeta("finding_count", len(findings))
	if err := s.db.SecurityScans().Save(ctx, scan, findings); err != nil {
		log.L.Warn("security_scan: persist failed", "host_id", c.Host.ID, "error", err.Error())
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "persist scan", Err: err}
	}
	return s.withInventory(ctx, c.visible(), c.Host.ID, &SecurityScanResult{Scan: scan, Findings: findings})
}

func (s *Service) getSecurityScan(ctx context.Context, c *Call, req *GetSecurityScanRequest) (*SecurityScanResult, error) {
	var (
		scan     *storage.SecurityScan
		findings []*storage.SecurityFinding
		err      error
	)
	if req.ScanID != "" {
		scan, findings, err = s.db.SecurityScans().GetScan(ctx, req.ScanID)
		// The scan of this host only: an id of another host's or
		// project's scan reads as missing.
		if err == nil && (scan.HostID != c.Host.ID || scan.ProjectID != c.Resource.ProjectID) {
			err = storage.ErrNotFound
		}
	} else {
		scan, findings, err = s.db.SecurityScans().LatestForHost(ctx, c.Host.ID)
	}
	if errors.Is(err, storage.ErrNotFound) {
		return s.unscannedHost(ctx, c, req)
	}
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "load scan", Err: err}
	}
	res := &SecurityScanResult{Scan: scan, Findings: findings}
	if req.ScanID != "" {
		return res, nil // what that scan found, as it was
	}
	return s.withInventory(ctx, c.visible(), c.Host.ID, res)
}

// unscannedHost answers for a host without a scan: the findings of its
// inventory, in a scan without an id or a time, if there are any.
func (s *Service) unscannedHost(ctx context.Context, c *Call, req *GetSecurityScanRequest) (*SecurityScanResult, error) {
	if req.ScanID == "" {
		res, err := s.withInventory(ctx, c.visible(), c.Host.ID, &SecurityScanResult{
			Scan: &storage.SecurityScan{HostID: c.Host.ID, ProjectID: c.Resource.ProjectID},
		})
		if err != nil || len(res.Findings) > 0 {
			return res, err
		}
	}
	return nil, Errorf(apierror.CodeNotFound, "host has never been scanned")
}

func (s *Service) inventorySecurity(ctx context.Context, reach storage.HostReach, hostID string) (*storage.InventorySecurity, map[string]struct{}, error) {
	inv, err := s.db.SecurityScans().InventoryForHost(ctx, reach, hostID)
	if err != nil {
		return nil, nil, &Error{Kind: apierror.CodeInternal, Msg: "load inventory findings", Err: err}
	}
	replaced := map[string]struct{}{}
	if inv.Replaces {
		replaced[storage.SSHConfigCheckID] = struct{}{}
	}
	return inv, replaced, nil
}

// withInventory puts the findings of the host's SSH audit into its
// current result, in place of the ssh.config check unless the audit is
// stale. Only the answer changes, not the stored scan.
func (s *Service) withInventory(ctx context.Context, reach storage.HostReach, hostID string, res *SecurityScanResult) (*SecurityScanResult, error) {
	inv, replaced, err := s.inventorySecurity(ctx, reach, hostID)
	if err != nil {
		return nil, err
	}
	res.Findings, res.Scan.SeverityCounts = inv.Apply(res.Findings)
	if len(inv.Findings) == 0 && !inv.Replaces {
		return res, nil
	}
	rows := make([]scanCheckRow, len(inv.Findings))
	for i, f := range inv.Findings {
		rows[i] = scanCheckRow{ID: f.CheckID, Category: f.Category, Status: "ok", FindingCount: 1}
	}
	fresh, err := json.Marshal(rows)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "encode inventory checks", Err: err}
	}
	res.Scan.ChecksJSON = mergeResultRows(string(fresh), res.Scan.ChecksJSON, replaced,
		func(r scanCheckRow) string { return r.ID })
	return res, nil
}

func (s *Service) listSecurityScans(ctx context.Context, c *Call, req *HostHistoryRequest) (*SecurityScans, error) {
	scans, err := s.db.SecurityScans().ListScansForHost(ctx, c.Host.ID, req.Limit)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "list scans", Err: err}
	}
	return &SecurityScans{Scans: scans}, nil
}

func (s *Service) listSecurityChecks(ctx context.Context, c *Call, _ *GetHostRequest) (*SecurityChecks, error) {
	agentID, err := s.securityAgent(c)
	if err != nil {
		return nil, err
	}
	resp, err := s.callAgent(ctx, c, agentID, &v2pb.RpcRequest{
		Payload: &v2pb.RpcRequest_ListSecurityChecks{ListSecurityChecks: &v2pb.ListSecurityChecksRequest{}},
	}, false)
	if err != nil {
		return nil, err
	}
	list := resp.GetListSecurityChecks()
	if list == nil {
		return nil, Errorf(apierror.CodeUpstream, "agent returned empty checks response")
	}
	if list.GetError() != "" {
		return nil, AgentError(list.GetError())
	}
	// As withInventory, so the checks and the results name the same.
	inv, replaced, err := s.inventorySecurity(ctx, c.visible(), c.Host.ID)
	if err != nil {
		return nil, err
	}
	checks := slices.DeleteFunc(list.GetChecks(), func(c *v2pb.AvailableSecurityCheck) bool {
		_, gone := replaced[c.GetId()]
		return gone
	})
	for _, f := range inv.Findings {
		checks = append(checks, &v2pb.AvailableSecurityCheck{Id: f.CheckID, Category: f.Category, Applicable: true, Title: f.Title, Description: f.Description})
	}
	return &SecurityChecks{Checks: checks}, nil
}

func (s *Service) listFindings(ctx context.Context, c *Call, req *ListFindingsRequest) (*FindingsPage, error) {
	repo := s.db.SecurityScans()
	findings, next, err := repo.ListFindings(ctx, c.visible(), req.Project, req.Filter)
	if err != nil {
		return nil, listError("list findings", err)
	}
	names, err := hostNames(ctx, s, findings, func(f *storage.SecurityFinding) string { return f.HostID })
	if err != nil {
		return nil, err
	}
	out := &FindingsPage{Findings: findings, Next: next, HostNames: names}
	if req.Filter.Cursor == "" {
		n, capped, err := repo.CountFindings(ctx, c.visible(), req.Project, req.Filter)
		if err != nil {
			return nil, &Error{Kind: apierror.CodeInternal, Msg: "count findings", Err: err}
		}
		out.Total, out.Capped = &n, capped
	}
	return out, nil
}

// scanCheckRow is one check's entry in SecurityScan.ChecksJSON: the
// agent's CheckResult in snake_case.
type scanCheckRow struct {
	ID           string `json:"id"`
	Category     string `json:"category"`
	Status       string `json:"status"`
	Error        string `json:"error,omitempty"`
	ElapsedMs    uint64 `json:"elapsed_ms"`
	FindingCount uint32 `json:"finding_count"`
}

// referencesJSON encodes a reference list for a findings row.
func referencesJSON(refs []string) string {
	if len(refs) > 0 {
		if b, err := json.Marshal(refs); err == nil {
			return string(b)
		}
	}
	return "[]"
}

// buildStorageRows turns an agent SecurityScanResponse into the rows to
// persist, with fresh ids so concurrent scans of one host cannot
// collide. Severity counts are computed by the storage on save.
func buildStorageRows(projectID, hostID string, src *v2pb.SecurityScanResponse) (*storage.SecurityScan, []*storage.SecurityFinding) {
	scanID := uuid.NewString()
	checksJSON := []byte("[]")
	if checks := src.GetChecks(); len(checks) > 0 {
		rows := make([]scanCheckRow, 0, len(checks))
		for _, c := range checks {
			rows = append(rows, scanCheckRow{
				ID: c.GetId(), Category: c.GetCategory(), Status: c.GetStatus(), Error: c.GetError(),
				ElapsedMs: c.GetElapsedMs(), FindingCount: c.GetFindingCount(),
			})
		}
		if b, err := json.Marshal(rows); err == nil {
			checksJSON = b
		}
	}
	scan := &storage.SecurityScan{
		ID: scanID, ProjectID: projectID, HostID: hostID,
		StartedAtUnix: src.GetStartedAtUnix(), ElapsedMs: int64(src.GetElapsedMs()), Error: src.GetError(),
		ChecksJSON: string(checksJSON),
	}
	findings := make([]*storage.SecurityFinding, 0, len(src.GetFindings()))
	for _, f := range src.GetFindings() {
		findings = append(findings, &storage.SecurityFinding{
			ID: uuid.NewString(), ScanID: scanID, HostID: hostID, ProjectID: projectID,
			FindingID: f.GetId(), CheckID: f.GetCheckId(), Category: f.GetCategory(), Severity: f.GetSeverity(),
			Title: f.GetTitle(), Description: f.GetDescription(), Evidence: f.GetEvidence(),
			Remediation: f.GetRemediation(), ReferencesJSON: referencesJSON(f.GetReferences()),
		})
	}
	return scan, findings
}

// mergePartialScan adds to a scan of only some checks the results of the
// others from prior, so that the new row has the latest state of every check.
func mergePartialScan(
	freshScan *storage.SecurityScan,
	freshFindings []*storage.SecurityFinding,
	priorScan *storage.SecurityScan,
	priorFindings []*storage.SecurityFinding,
	respProto *v2pb.SecurityScanResponse,
) (*storage.SecurityScan, []*storage.SecurityFinding) {
	if priorScan == nil {
		return freshScan, freshFindings
	}
	targeted := make(map[string]struct{}, len(respProto.GetChecks()))
	for _, c := range respProto.GetChecks() {
		targeted[c.GetId()] = struct{}{}
	}
	merged := make([]*storage.SecurityFinding, 0, len(freshFindings)+len(priorFindings))
	merged = append(merged, freshFindings...)
	for _, f := range priorFindings {
		if _, hit := targeted[f.CheckID]; hit {
			continue
		}
		clone := *f
		clone.ID = uuid.NewString()
		clone.ScanID = freshScan.ID
		clone.ScannedAtUnix = freshScan.StartedAtUnix
		merged = append(merged, &clone)
	}
	freshScan.ChecksJSON = mergeResultRows[scanCheckRow](freshScan.ChecksJSON, priorScan.ChecksJSON, targeted,
		func(r scanCheckRow) string { return r.ID })
	return freshScan, merged
}

// mergeResultRows merges two JSON arrays of per-check (per-auditor)
// results: every fresh row, then the prior rows of checks not in
// targeted. On a marshal failure fresh is kept.
func mergeResultRows[T any](fresh, prior string, targeted map[string]struct{}, id func(T) string) string {
	merged := []T{}
	if fresh != "" {
		_ = json.Unmarshal([]byte(fresh), &merged)
	}
	if prior != "" {
		var rows []T
		if err := json.Unmarshal([]byte(prior), &rows); err == nil {
			for _, r := range rows {
				if _, hit := targeted[id(r)]; !hit {
					merged = append(merged, r)
				}
			}
		}
	}
	b, err := json.Marshal(merged)
	if err != nil {
		return fresh
	}
	return string(b)
}

// findingsSummary counts the project's current findings that need a
// decision soon: the critical and the high ones.
func (s *Service) findingsSummary(ctx context.Context, c *Call, req *ProjectRequest) (*storage.FindingsSummary, error) {
	sum, err := s.db.SecurityScans().Summary(ctx, c.visible(), req.Project)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "count findings", Err: err}
	}
	return sum, nil
}
