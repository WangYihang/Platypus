package api

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// --- Config audit (sensitive-info leak detection) ---
//
// The handlers here are the sensitive-info-leak sibling of the
// security scan endpoints in handler_hosts_v1.go. They share the
// HostsHandler struct (so they get the same DB + AgentLinkService)
// but live in their own file because the request/response shapes,
// the storage tables, and the RPC payloads are independent.
//
// The wire types deliberately mirror the security ones (same field
// naming style, same status taxonomy) so the frontend can reuse most
// of its rendering, but the keys differ (`risk` vs `severity`,
// `leaks` vs `findings`, `auditors` vs `checks`) so a typo doesn't
// silently merge the two domains in either direction.

type auditResponse struct {
	ID            string             `json:"id"`
	HostID        string             `json:"host_id"`
	ProjectID     string             `json:"project_id"`
	StartedAtUnix int64              `json:"started_at_unix"`
	ElapsedMs     int64              `json:"elapsed_ms"`
	Error         string             `json:"error,omitempty"`
	RiskCounts    storage.RiskCounts `json:"risk_counts"`
	Leaks         []leakResponse     `json:"leaks"`
	// Auditors travels as the raw JSON the storage layer keeps; the
	// shape (id/category/status/error/elapsed_ms/leak_count/coverage,
	// see configAuditorRow) matches the agent's AuditorResult proto.
	AuditorsRaw json.RawMessage `json:"auditors"`
}

type auditSummaryResponse struct {
	ID            string             `json:"id"`
	StartedAtUnix int64              `json:"started_at_unix"`
	ElapsedMs     int64              `json:"elapsed_ms"`
	Error         string             `json:"error,omitempty"`
	RiskCounts    storage.RiskCounts `json:"risk_counts"`
}

type leakResponse struct {
	ID            string   `json:"id"`
	LeakID        string   `json:"leak_id"`
	AuditorID     string   `json:"auditor_id"`
	Category      string   `json:"category"`
	Risk          string   `json:"risk"`
	Title         string   `json:"title"`
	Location      string   `json:"location"`
	Match         string   `json:"match"` // already redacted on the agent
	Pattern       string   `json:"pattern"`
	Description   string   `json:"description"`
	Remediation   string   `json:"remediation"`
	References    []string `json:"references,omitempty"`
	HostID        string   `json:"host_id,omitempty"`
	ScannedAtUnix int64    `json:"scanned_at_unix,omitempty"`
}

type availableAuditorResponse struct {
	ID          string   `json:"id"`
	Category    string   `json:"category"`
	Applicable  bool     `json:"applicable"`
	Title       string   `json:"title,omitempty"`
	Description string   `json:"description,omitempty"`
	References  []string `json:"references,omitempty"`
}

func toLeakResponse(l *storage.ConfigLeak, includeContext bool) leakResponse {
	out := leakResponse{
		ID:          l.ID,
		LeakID:      l.LeakID,
		AuditorID:   l.AuditorID,
		Category:    l.Category,
		Risk:        l.Risk,
		Title:       l.Title,
		Location:    l.Location,
		Match:       l.MatchRedacted,
		Pattern:     l.Pattern,
		Description: l.Description,
		Remediation: l.Remediation,
	}
	if l.ReferencesJSON != "" && l.ReferencesJSON != "null" {
		var refs []string
		if err := json.Unmarshal([]byte(l.ReferencesJSON), &refs); err == nil {
			out.References = refs
		}
	}
	if includeContext {
		out.HostID = l.HostID
		out.ScannedAtUnix = l.ScannedAtUnix
	}
	return out
}

func toAuditResponse(audit *storage.ConfigAudit, leaks []*storage.ConfigLeak) auditResponse {
	auditors := json.RawMessage(audit.AuditorsJSON)
	if len(auditors) == 0 {
		auditors = json.RawMessage("[]")
	}
	out := auditResponse{
		ID:            audit.ID,
		HostID:        audit.HostID,
		ProjectID:     audit.ProjectID,
		StartedAtUnix: audit.StartedAtUnix,
		ElapsedMs:     audit.ElapsedMs,
		Error:         audit.Error,
		RiskCounts:    audit.RiskCounts,
		Leaks:         make([]leakResponse, 0, len(leaks)),
		AuditorsRaw:   auditors,
	}
	for _, l := range leaks {
		out.Leaks = append(out.Leaks, toLeakResponse(l, false))
	}
	return out
}

// reauditRequest is the optional JSON body for POST .../config-audit.
// Empty body = run every registered auditor.
type reauditRequest struct {
	AuditorIDs          []string `json:"auditor_ids,omitempty"`
	Categories          []string `json:"categories,omitempty"`
	PerAuditorTimeoutMs uint32   `json:"per_auditor_timeout_ms,omitempty"`
}

// ReauditHost handles POST /projects/:pid/hosts/:hid/config-audit.
// Triggers a fresh ConfigAudit RPC against the connected agent,
// merges with any prior audit (so a partial re-run keeps the other
// auditors' leaks), persists the result, and returns it. The
// config_audit operation needs hosts:scan, like a security scan: the
// call drives agent work (filesystem walks, /proc reads) and writes a
// row that shows up on aggregation pages.
func (h *HostsHandler) ReauditHost(c *gin.Context) {
	start := time.Now()
	pid := c.Param("pid")
	hid := c.Param("hid")
	log.L.Info("http_config_audit_enter", "project_id", pid, "host_id", hid)

	var leakCount int
	var persisted bool
	defer func() {
		log.L.Info("http_config_audit_exit",
			"project_id", pid, "host_id", hid,
			"status", c.Writer.Status(),
			"leak_count", leakCount,
			"persisted", persisted,
			"elapsed_ms", time.Since(start).Milliseconds(),
		)
	}()

	var body reauditRequest
	_ = c.ShouldBindJSON(&body)
	res, err := h.ops.ConfigAudit.Do(c.Request.Context(), restCaller(c), &operations.ConfigAuditRequest{
		HostTarget: restHostTarget(c),
		AuditorIDs: body.AuditorIDs, Categories: body.Categories, PerAuditorTimeoutMs: body.PerAuditorTimeoutMs,
	})
	if err != nil {
		writeHostRPCError(c, err)
		return
	}
	leakCount, persisted = len(res.Leaks), true
	c.JSON(http.StatusOK, toAuditResponse(res.Audit, res.Leaks))
}

// GetConfigAudit handles GET /projects/:pid/hosts/:hid/config-audit
// and returns the latest persisted audit, or 404 when the host has
// never been audited. Optional ?audit_id=... selects a historical
// audit of this host (used by the per-host History dropdown).
func (h *HostsHandler) GetConfigAudit(c *gin.Context) {
	res, err := h.ops.GetConfigAudit.Do(c.Request.Context(), restCaller(c), &operations.GetConfigAuditRequest{
		HostTarget: restHostTarget(c), AuditID: c.Query("audit_id"),
	})
	if err != nil {
		writeOpJSONError(c, err)
		return
	}
	c.JSON(http.StatusOK, toAuditResponse(res.Audit, res.Leaks))
}

// ListConfigAudits handles GET /projects/:pid/hosts/:hid/config-audits
// and returns lightweight audit summaries newest-first.
func (h *HostsHandler) ListConfigAudits(c *gin.Context) {
	res, err := h.ops.ListConfigAudits.Do(c.Request.Context(), restCaller(c), &operations.HostHistoryRequest{
		HostTarget: restHostTarget(c), Limit: historyLimit(c),
	})
	if err != nil {
		writeOpJSONError(c, err)
		return
	}
	out := make([]auditSummaryResponse, 0, len(res.Audits))
	for _, a := range res.Audits {
		out = append(out, auditSummaryResponse{
			ID:            a.ID,
			StartedAtUnix: a.StartedAtUnix,
			ElapsedMs:     a.ElapsedMs,
			Error:         a.Error,
			RiskCounts:    a.RiskCounts,
		})
	}
	c.JSON(http.StatusOK, gin.H{"audits": out})
}

// ListAvailableAuditors handles GET /projects/:pid/hosts/:hid/config-auditors.
// Proxies a live ListConfigAuditors RPC so the UI gets the full set
// of registered auditors regardless of whether any audit has run.
func (h *HostsHandler) ListAvailableAuditors(c *gin.Context) {
	res, err := h.ops.ListConfigAuditors.Do(c.Request.Context(), restCaller(c), &operations.GetHostRequest{
		HostTarget: restHostTarget(c),
	})
	if err != nil {
		writeHostRPCError(c, err)
		return
	}
	out := make([]availableAuditorResponse, 0, len(res.Auditors))
	for _, a := range res.Auditors {
		out = append(out, availableAuditorResponse{
			ID:          a.GetId(),
			Category:    a.GetCategory(),
			Applicable:  a.GetApplicable(),
			Title:       a.GetTitle(),
			Description: a.GetDescription(),
			References:  append([]string(nil), a.GetReferences()...),
		})
	}
	c.JSON(http.StatusOK, gin.H{"auditors": out})
}

// buildConfigAuditRows and mergePartialAudit are the config_audit
// operation's, shared with the resumable config-audit job's
// completion hook.
func buildConfigAuditRows(projectID, hostID string, src *v2pb.ConfigAuditResponse) (*storage.ConfigAudit, []*storage.ConfigLeak) {
	return operations.BuildConfigAuditRows(projectID, hostID, src)
}

func mergePartialAudit(
	freshAudit *storage.ConfigAudit,
	freshLeaks []*storage.ConfigLeak,
	priorAudit *storage.ConfigAudit,
	priorLeaks []*storage.ConfigLeak,
	respProto *v2pb.ConfigAuditResponse,
) (*storage.ConfigAudit, []*storage.ConfigLeak) {
	return operations.MergePartialAudit(freshAudit, freshLeaks, priorAudit, priorLeaks, respProto)
}

// RegisterV1ConfigAuditRoutes mounts the per-host config-audit routes.
// Authentication only: the operations authorize, like the security
// routes (hosts:read for the reads, hosts:scan to run an audit, which
// calls the agent and writes a row).
func RegisterV1ConfigAuditRoutes(engine *gin.Engine, h *HostsHandler, rbac *RBAC) {
	g := engine.Group("/api/v1/projects/:pid/hosts")
	g.Use(rbac.RequireAuth())
	g.GET("/:hid/config-audit", h.GetConfigAudit)
	g.GET("/:hid/config-audits", h.ListConfigAudits)
	g.GET("/:hid/config-auditors", h.ListAvailableAuditors)
	g.POST("/:hid/config-audit", h.ReauditHost)
}
