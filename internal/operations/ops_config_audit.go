package operations

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/resumable"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Config audits (sensitive-information leak detection), the sibling
// of the security scans: run one on a host (hosts:scan), read the
// stored ones and the auditors the agent offers (hosts:read).

// ConfigAuditRequest runs a config audit. Empty AuditorIDs and
// Categories run every auditor; otherwise the audit is partial and is
// merged with the host's previous one.
type ConfigAuditRequest struct {
	HostTarget
	AuditorIDs          []string `json:"auditor_ids,omitempty"`
	Categories          []string `json:"categories,omitempty"`
	PerAuditorTimeoutMs uint32   `json:"per_auditor_timeout_ms,omitempty"`
}

func (r *ConfigAuditRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// ConfigAuditResult is a stored audit and its leaks.
type ConfigAuditResult struct {
	Audit *storage.ConfigAudit
	Leaks []*storage.ConfigLeak
}

// GetConfigAuditRequest reads a host's latest audit, or the audit
// AuditID of that host.
type GetConfigAuditRequest struct {
	HostTarget
	AuditID string `json:"audit_id,omitempty"`
}

func (r *GetConfigAuditRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// ConfigAudits are audit rows without their leaks.
type ConfigAudits struct {
	Audits []*storage.ConfigAudit
}

// ConfigAuditors are the auditors the host's agent offers.
type ConfigAuditors struct {
	Auditors []*v2pb.AvailableAuditor
}

func (s *Service) registerConfigAudit() {
	s.ConfigAudit = define(s, Spec{
		Name: "config_audit", Action: authz.HostsScan, Reach: ReachHost, SideEffect: Additive, Audit: scanAudit("config.audit"),
	}, s.configAudit)
	s.GetConfigAudit = define(s, Spec{Name: "get_config_audit", Action: authz.HostsRead, Reach: ReachHost}, s.getConfigAudit)
	s.ListConfigAudits = define(s, Spec{Name: "list_config_audits", Action: authz.HostsRead, Reach: ReachHost}, s.listConfigAudits)
	s.ListConfigAuditors = define(s, Spec{Name: "list_config_auditors", Action: authz.HostsRead, Reach: ReachHost}, s.listConfigAuditors)
}

func (s *Service) configAudit(ctx context.Context, c *Call, req *ConfigAuditRequest) (*ConfigAuditResult, error) {
	agentID, err := s.liveAgent(c, "live config audit not configured")
	if err != nil {
		return nil, err
	}
	resp, err := s.callAgent(ctx, c, agentID, &v2pb.RpcRequest{
		Payload: &v2pb.RpcRequest_ConfigAudit{ConfigAudit: &v2pb.ConfigAuditRequest{
			AuditorIds: req.AuditorIDs, Categories: req.Categories, PerAuditorTimeoutMs: req.PerAuditorTimeoutMs,
		}},
	}, false)
	if err != nil {
		return nil, err
	}
	src := resp.GetConfigAudit()
	if src == nil {
		return nil, Errorf(apierror.CodeUpstream, "agent returned empty audit response")
	}
	// Nothing ran, so nothing is known: such as before the plugin is installed.
	if src.GetError() != "" && len(src.GetAuditors())+len(src.GetLeaks()) == 0 {
		return nil, AgentError(src.GetError())
	}
	resumable.MaskConfigAudit(src)
	audit, leaks := BuildConfigAuditRows(c.Resource.ProjectID, c.Host.ID, src)
	if len(req.AuditorIDs) > 0 || len(req.Categories) > 0 {
		prev, prevLeaks, err := s.db.ConfigAudits().LatestForHost(ctx, c.Host.ID)
		switch {
		case err == nil:
			audit, leaks = MergePartialAudit(audit, leaks, prev, prevLeaks, src)
		case !errors.Is(err, storage.ErrNotFound):
			log.L.Warn("config_audit: load prior audit for merge failed", "host_id", c.Host.ID, "error", err.Error())
		}
	}
	c.setMeta("leak_count", len(leaks))
	if err := s.db.ConfigAudits().Save(ctx, audit, leaks); err != nil {
		log.L.Warn("config_audit: persist failed", "host_id", c.Host.ID, "error", err.Error())
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "persist audit", Err: err}
	}
	return &ConfigAuditResult{Audit: audit, Leaks: leaks}, nil
}

// MaskStoredConfigAudits masks what earlier versions stored as agents sent
// it, once: call it when the server starts.
func MaskStoredConfigAudits(ctx context.Context, db *storage.DB) (int, error) {
	red := inventory.NewRedactor(inventory.StrictPolicy(nil), true)
	rule, _ := systemPluginRule(resumable.ConfigAuditPluginID, resumable.ConfigAuditMethod)
	return db.ConfigAudits().MaskStored(ctx, red.Command, func(result []byte) []byte {
		before := red.Masked()
		masked, err := rule.mask(red, result)
		if err != nil {
			log.L.Warn("config_audit: a stored job result is not JSON and stays as it is", "error", err.Error())
		}
		if err != nil || red.Masked() == before {
			return result
		}
		return masked
	})
}

func (s *Service) getConfigAudit(ctx context.Context, c *Call, req *GetConfigAuditRequest) (*ConfigAuditResult, error) {
	var (
		audit *storage.ConfigAudit
		leaks []*storage.ConfigLeak
		err   error
	)
	if req.AuditID != "" {
		audit, leaks, err = s.db.ConfigAudits().GetAudit(ctx, req.AuditID)
		if err == nil && (audit.HostID != c.Host.ID || audit.ProjectID != c.Resource.ProjectID) {
			err = storage.ErrNotFound
		}
	} else {
		audit, leaks, err = s.db.ConfigAudits().LatestForHost(ctx, c.Host.ID)
	}
	if errors.Is(err, storage.ErrNotFound) {
		return nil, Errorf(apierror.CodeNotFound, "host has never been audited")
	}
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "load audit", Err: err}
	}
	return &ConfigAuditResult{Audit: audit, Leaks: leaks}, nil
}

func (s *Service) listConfigAudits(ctx context.Context, c *Call, req *HostHistoryRequest) (*ConfigAudits, error) {
	audits, err := s.db.ConfigAudits().ListAuditsForHost(ctx, c.Host.ID, req.Limit)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "list audits", Err: err}
	}
	return &ConfigAudits{Audits: audits}, nil
}

func (s *Service) listConfigAuditors(ctx context.Context, c *Call, _ *GetHostRequest) (*ConfigAuditors, error) {
	agentID, err := s.liveAgent(c, "live config audit not configured")
	if err != nil {
		return nil, err
	}
	resp, err := s.callAgent(ctx, c, agentID, &v2pb.RpcRequest{
		Payload: &v2pb.RpcRequest_ListConfigAuditors{ListConfigAuditors: &v2pb.ListConfigAuditorsRequest{}},
	}, false)
	if err != nil {
		return nil, err
	}
	list := resp.GetListConfigAuditors()
	if list == nil {
		return nil, Errorf(apierror.CodeUpstream, "agent returned empty auditors response")
	}
	if list.GetError() != "" {
		return nil, AgentError(list.GetError())
	}
	return &ConfigAuditors{Auditors: list.GetAuditors()}, nil
}

// configAuditorRow is one auditor's entry in ConfigAudit.AuditorsJSON
// (and the API's "auditors" array): the AuditorResult proto in
// snake_case, coverage included when the plugin reports it.
type configAuditorRow struct {
	ID        string             `json:"id"`
	Category  string             `json:"category"`
	Status    string             `json:"status"`
	Error     string             `json:"error,omitempty"`
	ElapsedMs uint64             `json:"elapsed_ms"`
	LeakCount uint32             `json:"leak_count"`
	Coverage  *auditCoverageJSON `json:"coverage,omitempty"`
}

// auditCoverageJSON mirrors v2pb.AuditCoverage.
type auditCoverageJSON struct {
	DerivedDirsFound      uint32   `json:"derived_dirs_found,omitempty"`
	DerivedDirsScanned    uint32   `json:"derived_dirs_scanned,omitempty"`
	DerivedDirsUnreadable uint32   `json:"derived_dirs_unreadable,omitempty"`
	RootsTotal            uint32   `json:"roots_total,omitempty"`
	RootsScanned          uint32   `json:"roots_scanned,omitempty"`
	DirsScanned           uint32   `json:"dirs_scanned,omitempty"`
	DirsExcluded          uint32   `json:"dirs_excluded,omitempty"`
	DirsTruncated         uint32   `json:"dirs_truncated,omitempty"`
	DirsUnreadable        uint32   `json:"dirs_unreadable,omitempty"`
	DirsDepthLimited      uint32   `json:"dirs_depth_limited,omitempty"`
	DirsGitStopped        uint32   `json:"dirs_git_stopped,omitempty"`
	FilesScanned          uint32   `json:"files_scanned,omitempty"`
	ProcessesTotal        uint32   `json:"processes_total,omitempty"`
	ProcessesScanned      uint32   `json:"processes_scanned,omitempty"`
	ProcessesSkipped      uint32   `json:"processes_skipped,omitempty"`
	EntriesSeen           uint64   `json:"entries_seen,omitempty"`
	Segments              uint32   `json:"segments,omitempty"`
	Complete              bool     `json:"complete"`
	Notes                 []string `json:"notes,omitempty"`
}

func coverageRow(c *v2pb.AuditCoverage) *auditCoverageJSON {
	if c == nil {
		return nil
	}
	return &auditCoverageJSON{
		DerivedDirsFound:      c.GetDerivedDirsFound(),
		DerivedDirsScanned:    c.GetDerivedDirsScanned(),
		DerivedDirsUnreadable: c.GetDerivedDirsUnreadable(),
		RootsTotal:            c.GetRootsTotal(),
		RootsScanned:          c.GetRootsScanned(),
		DirsScanned:           c.GetDirsScanned(),
		DirsExcluded:          c.GetDirsExcluded(),
		DirsTruncated:         c.GetDirsTruncated(),
		DirsUnreadable:        c.GetDirsUnreadable(),
		DirsDepthLimited:      c.GetDirsDepthLimited(),
		DirsGitStopped:        c.GetDirsGitStopped(),
		FilesScanned:          c.GetFilesScanned(),
		ProcessesTotal:        c.GetProcessesTotal(),
		ProcessesScanned:      c.GetProcessesScanned(),
		ProcessesSkipped:      c.GetProcessesSkipped(),
		EntriesSeen:           c.GetEntriesSeen(),
		Segments:              c.GetSegments(),
		Complete:              c.GetComplete(),
		Notes:                 append([]string(nil), c.GetNotes()...),
	}
}

// BuildConfigAuditRows turns a ConfigAuditResponse into the rows to
// persist, with fresh ids so concurrent audits of one host cannot
// collide. Shared with the resumable config-audit job's completion.
func BuildConfigAuditRows(projectID, hostID string, src *v2pb.ConfigAuditResponse) (*storage.ConfigAudit, []*storage.ConfigLeak) {
	auditID := uuid.NewString()
	auditorsJSON := []byte("[]")
	if auditors := src.GetAuditors(); len(auditors) > 0 {
		rows := make([]configAuditorRow, 0, len(auditors))
		for _, a := range auditors {
			rows = append(rows, configAuditorRow{
				ID: a.GetId(), Category: a.GetCategory(), Status: a.GetStatus(), Error: a.GetError(),
				ElapsedMs: a.GetElapsedMs(), LeakCount: a.GetLeakCount(), Coverage: coverageRow(a.GetCoverage()),
			})
		}
		if b, err := json.Marshal(rows); err == nil {
			auditorsJSON = b
		}
	}
	audit := &storage.ConfigAudit{
		ID: auditID, ProjectID: projectID, HostID: hostID,
		StartedAtUnix: src.GetStartedAtUnix(), ElapsedMs: int64(src.GetElapsedMs()), Error: src.GetError(),
		AuditorsJSON: string(auditorsJSON),
	}
	leaks := make([]*storage.ConfigLeak, 0, len(src.GetLeaks()))
	for _, l := range src.GetLeaks() {
		leaks = append(leaks, &storage.ConfigLeak{
			ID: uuid.NewString(), AuditID: auditID, HostID: hostID, ProjectID: projectID,
			LeakID: l.GetId(), AuditorID: l.GetAuditorId(), Category: l.GetCategory(), Risk: l.GetRisk(),
			Title: l.GetTitle(), Location: l.GetLocation(), MatchRedacted: l.GetMatch(), Pattern: l.GetPattern(),
			Description: l.GetDescription(), Remediation: l.GetRemediation(), ReferencesJSON: referencesJSON(l.GetReferences()),
		})
	}
	return audit, leaks
}

// MergePartialAudit folds a partial audit (only the targeted auditors
// ran) into the prior one, like mergePartialScan. Shared with the
// resumable config-audit job's completion.
func MergePartialAudit(
	freshAudit *storage.ConfigAudit,
	freshLeaks []*storage.ConfigLeak,
	priorAudit *storage.ConfigAudit,
	priorLeaks []*storage.ConfigLeak,
	respProto *v2pb.ConfigAuditResponse,
) (*storage.ConfigAudit, []*storage.ConfigLeak) {
	if priorAudit == nil {
		return freshAudit, freshLeaks
	}
	targeted := make(map[string]struct{}, len(respProto.GetAuditors()))
	for _, a := range respProto.GetAuditors() {
		targeted[a.GetId()] = struct{}{}
	}
	merged := make([]*storage.ConfigLeak, 0, len(freshLeaks)+len(priorLeaks))
	merged = append(merged, freshLeaks...)
	for _, l := range priorLeaks {
		if _, hit := targeted[l.AuditorID]; hit {
			continue
		}
		clone := *l
		clone.ID = uuid.NewString()
		clone.AuditID = freshAudit.ID
		clone.ScannedAtUnix = freshAudit.StartedAtUnix
		merged = append(merged, &clone)
	}
	freshAudit.AuditorsJSON = mergeResultRows[configAuditorRow](freshAudit.AuditorsJSON, priorAudit.AuditorsJSON, targeted,
		func(r configAuditorRow) string { return r.ID })
	return freshAudit, merged
}
