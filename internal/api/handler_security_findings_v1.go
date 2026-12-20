package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// SecurityFindingsHandler serves the project-level cross-host
// findings list — the flat table that powers the Security top-tab
// in the UI. The per-host history endpoints live next to the host
// CRUD on HostsHandler.
type SecurityFindingsHandler struct {
	db *storage.DB
}

func NewSecurityFindingsHandler(db *storage.DB) *SecurityFindingsHandler {
	return &SecurityFindingsHandler{db: db}
}

// findingsPageResponse is the JSON shape for List: one keyset page.
// Total is set on the first page only (no cursor) and counts at most
// storage.FindingsCountCap rows; TotalCapped marks a lower bound.
type findingsPageResponse struct {
	Findings    []findingResponse `json:"findings"`
	NextCursor  string            `json:"next_cursor,omitempty"`
	Total       *int              `json:"total,omitempty"`
	TotalCapped bool              `json:"total_capped,omitempty"`
}

// List handles GET /api/v1/projects/:pid/security-findings.
//
// Query params (all optional):
//
//	severity=critical,high   CSV — restrict to one or more severities
//	category=ssh,kernel      CSV — restrict to one or more categories
//	host_id=<uuid>           single — restrict to one host
//	q=<substring>            case-insensitive match on title + evidence
//	cursor=<opaque>          next_cursor of the previous page
//	limit=<n>                page size; default 50, capped at 200
//
// The storage layer restricts results to the latest scan per host so
// the project view always shows current posture (operators don't
// have to filter out historical noise from older scans).
func (h *SecurityFindingsHandler) List(c *gin.Context) {
	pid := c.Param("pid")
	filter := findingsFilterFromQuery(c)
	ctx := c.Request.Context()

	findings, next, err := h.db.SecurityScans().ListFindings(ctx, pid, filter)
	if errors.Is(err, storage.ErrInvalidCursor) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid cursor"})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "list findings"})
		return
	}
	out := findingsPageResponse{
		Findings:   make([]findingResponse, 0, len(findings)),
		NextCursor: next,
	}
	if filter.Cursor == "" {
		n, capped, err := h.db.SecurityScans().CountFindings(ctx, pid, filter)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "count findings"})
			return
		}
		out.Total, out.TotalCapped = &n, capped
	}
	for _, f := range findings {
		out.Findings = append(out.Findings, toFindingResponse(f, true))
	}
	c.JSON(http.StatusOK, out)
}

func findingsFilterFromQuery(c *gin.Context) storage.ListFindingsFilter {
	filter := storage.ListFindingsFilter{
		HostID:   c.Query("host_id"),
		Q:        c.Query("q"),
		Cursor:   c.Query("cursor"),
		Severity: splitCSV(c.Query("severity")),
		Category: splitCSV(c.Query("category")),
	}
	if n, err := strconv.Atoi(c.Query("limit")); err == nil {
		filter.Limit = n
	}
	return filter
}

// RegisterV1SecurityFindingsRoutes mounts the project-scoped
// findings routes. Read-only — the writes happen via the per-host
// rescan endpoint on HostsHandler.
func RegisterV1SecurityFindingsRoutes(engine *gin.Engine, h *SecurityFindingsHandler, rbac *RBAC) {
	g := engine.Group("/api/v1/projects/:pid/security-findings")
	g.Use(rbac.RequireAuth(), rbac.RequireProjectRole("pid", user.RoleViewer))
	g.GET("", h.List)
}

// splitCSV splits "a,b,,c" into []string{"a","b","c"}, trimming
// whitespace and dropping empties. Used for the comma-separated
// query params.
func splitCSV(s string) []string {
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// --- Security scan ---

// scanResponse is the JSON shape returned by the per-host scan
// endpoints (POST + GET). Mirrors storage.SecurityScan + the
// findings list, with the proto-style snake_case fields the rest of
// the API uses.
type scanResponse struct {
	ID             string                 `json:"id"`
	HostID         string                 `json:"host_id"`
	ProjectID      string                 `json:"project_id"`
	StartedAtUnix  int64                  `json:"started_at_unix"`
	ElapsedMs      int64                  `json:"elapsed_ms"`
	Error          string                 `json:"error,omitempty"`
	SeverityCounts storage.SeverityCounts `json:"severity_counts"`
	Findings       []findingResponse      `json:"findings"`
	// Checks travels as the raw JSON array stored on the row — the
	// shape (id/category/status/error/elapsed_ms/finding_count)
	// matches the agent's CheckResult proto and the UI consumes it
	// directly. We use json.RawMessage so the server doesn't pay
	// the unmarshal/remarshal cost on a payload it doesn't touch.
	ChecksRaw json.RawMessage `json:"checks"`
}

type scanSummaryResponse struct {
	ID             string                 `json:"id"`
	StartedAtUnix  int64                  `json:"started_at_unix"`
	ElapsedMs      int64                  `json:"elapsed_ms"`
	Error          string                 `json:"error,omitempty"`
	SeverityCounts storage.SeverityCounts `json:"severity_counts"`
}

type findingResponse struct {
	ID            string   `json:"id"`         // storage row id
	FindingID     string   `json:"finding_id"` // stable id like "ssh.permitrootlogin"
	CheckID       string   `json:"check_id"`
	Category      string   `json:"category"`
	Severity      string   `json:"severity"`
	Title         string   `json:"title"`
	Description   string   `json:"description"`
	Evidence      string   `json:"evidence"`
	Remediation   string   `json:"remediation"`
	References    []string `json:"references,omitempty"`
	HostID        string   `json:"host_id,omitempty"`
	ScannedAtUnix int64    `json:"scanned_at_unix,omitempty"`
}

func toFindingResponse(f *storage.SecurityFinding, includeContext bool) findingResponse {
	out := findingResponse{
		ID:          f.ID,
		FindingID:   f.FindingID,
		CheckID:     f.CheckID,
		Category:    f.Category,
		Severity:    f.Severity,
		Title:       f.Title,
		Description: f.Description,
		Evidence:    f.Evidence,
		Remediation: f.Remediation,
	}
	if f.ReferencesJSON != "" && f.ReferencesJSON != "null" {
		var refs []string
		if err := json.Unmarshal([]byte(f.ReferencesJSON), &refs); err == nil {
			out.References = refs
		}
	}
	if includeContext {
		out.HostID = f.HostID
		out.ScannedAtUnix = f.ScannedAtUnix
	}
	return out
}

func toScanResponse(scan *storage.SecurityScan, findings []*storage.SecurityFinding) scanResponse {
	checks := json.RawMessage(scan.ChecksJSON)
	if len(checks) == 0 {
		checks = json.RawMessage("[]")
	}
	out := scanResponse{
		ID:             scan.ID,
		HostID:         scan.HostID,
		ProjectID:      scan.ProjectID,
		StartedAtUnix:  scan.StartedAtUnix,
		ElapsedMs:      scan.ElapsedMs,
		Error:          scan.Error,
		SeverityCounts: scan.SeverityCounts,
		Findings:       make([]findingResponse, 0, len(findings)),
		ChecksRaw:      checks,
	}
	for _, f := range findings {
		out.Findings = append(out.Findings, toFindingResponse(f, false))
	}
	return out
}

// rescanRequest is the optional JSON body for POST .../security-scan.
// Empty body is fine — the agent runs every registered checker.
type rescanRequest struct {
	CheckIDs          []string `json:"check_ids,omitempty"`
	Categories        []string `json:"categories,omitempty"`
	PerCheckTimeoutMs uint32   `json:"per_check_timeout_ms,omitempty"`
}

// RescanHost handles POST /projects/:pid/hosts/:hid/security-scan.
// Triggers a fresh SecurityScan RPC against the connected agent,
// persists the result, and returns it.
//
// Operator role required: this both calls into the agent (which can
// be expensive — file walks, /proc reads) and writes a DB row that
// shows up on the audit-adjacent hosts list. Viewer is too low.
func (h *HostsHandler) RescanHost(c *gin.Context) {
	start := time.Now()
	pid := c.Param("pid")
	hid := c.Param("hid")
	log.L.Info("http_security_scan_enter", "project_id", pid, "host_id", hid)

	var findingCount int
	var persisted bool
	defer func() {
		log.L.Info("http_security_scan_exit",
			"project_id", pid, "host_id", hid,
			"status", c.Writer.Status(),
			"finding_count", findingCount,
			"persisted", persisted,
			"elapsed_ms", time.Since(start).Milliseconds(),
		)
	}()

	if h.svc == nil {
		c.JSON(http.StatusNotImplemented, gin.H{"error": "live security scan not configured"})
		return
	}

	host, err := h.db.Hosts().GetByID(c.Request.Context(), hid)
	if errors.Is(err, storage.ErrNotFound) || (err == nil && host.ProjectID != pid) {
		c.JSON(http.StatusNotFound, gin.H{"error": "host not found"})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "lookup host"})
		return
	}
	if host.AgentID == "" {
		c.JSON(http.StatusNotFound, gin.H{"error": "host has no registered agent"})
		return
	}

	var body rescanRequest
	_ = c.ShouldBindJSON(&body)

	resp, err := core.CallAgentRPC(c.Request.Context(), h.svc, host.AgentID, &v2pb.RpcRequest{
		Payload: &v2pb.RpcRequest_SecurityScan{SecurityScan: &v2pb.SecurityScanRequest{
			CheckIds:          body.CheckIDs,
			Categories:        body.Categories,
			PerCheckTimeoutMs: body.PerCheckTimeoutMs,
		}},
	})
	if err != nil {
		var notConnected *core.ErrAgentNotConnected
		if errors.As(err, &notConnected) {
			c.JSON(http.StatusNotFound, gin.H{"error": "agent not connected"})
			return
		}
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
		return
	}
	if resp.Error != "" {
		c.JSON(http.StatusBadGateway, gin.H{"error": resp.Error})
		return
	}
	scanProto := resp.GetSecurityScan()
	if scanProto == nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": "agent returned empty scan response"})
		return
	}

	scan, findings := buildStorageRows(pid, host.ID, scanProto)

	// Partial scan: merge with the prior persisted scan so re-
	// running one check (e.g. ssh.config) doesn't lose findings
	// from the others (kernel, sysctl, …). When this is a full
	// scan or there is no prior, the merge is a no-op.
	partial := len(body.CheckIDs) > 0 || len(body.Categories) > 0
	if partial {
		if prev, prevFindings, prevErr := h.db.SecurityScans().LatestForHost(c.Request.Context(), host.ID); prevErr == nil {
			scan, findings = mergePartialScan(scan, findings, prev, prevFindings, scanProto)
		} else if !errors.Is(prevErr, storage.ErrNotFound) {
			log.L.Warn("http_security_scan: load prior scan for merge failed",
				"host_id", host.ID, "error", prevErr.Error())
		}
	}

	findingCount = len(findings)
	if err := h.db.SecurityScans().Save(c.Request.Context(), scan, findings); err != nil {
		log.L.Warn("http_security_scan: persist failed",
			"host_id", host.ID, "error", err.Error())
		c.JSON(http.StatusInternalServerError, gin.H{"error": "persist scan"})
		return
	}
	persisted = true

	c.JSON(http.StatusOK, toScanResponse(scan, findings))
}

// GetSecurityScan handles GET /projects/:pid/hosts/:hid/security-scan
// and returns the latest persisted scan + findings, or 404 when the
// host has never been scanned. Read-only, viewer role.
//
// Optional ?scan_id=... selects a specific historical scan (used by
// the per-host History dropdown).
func (h *HostsHandler) GetSecurityScan(c *gin.Context) {
	pid := c.Param("pid")
	hid := c.Param("hid")
	host, err := h.db.Hosts().GetByID(c.Request.Context(), hid)
	if errors.Is(err, storage.ErrNotFound) || (err == nil && host.ProjectID != pid) {
		c.JSON(http.StatusNotFound, gin.H{"error": "host not found"})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "lookup host"})
		return
	}

	var scan *storage.SecurityScan
	var findings []*storage.SecurityFinding
	if scanID := c.Query("scan_id"); scanID != "" {
		scan, findings, err = h.db.SecurityScans().GetScan(c.Request.Context(), scanID)
		// Defensive: a scan id leaked from a different host or
		// project must not surface here. ErrNotFound from the wrong
		// project is more honest than 200 with a stranger's data.
		if err == nil && (scan.HostID != host.ID || scan.ProjectID != pid) {
			err = storage.ErrNotFound
		}
	} else {
		scan, findings, err = h.db.SecurityScans().LatestForHost(c.Request.Context(), host.ID)
	}
	if errors.Is(err, storage.ErrNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"error": "host has never been scanned"})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load scan"})
		return
	}
	c.JSON(http.StatusOK, toScanResponse(scan, findings))
}

// availableCheckResponse mirrors v2pb.AvailableSecurityCheck on the
// wire. Returned by the GET .../security-checks endpoint so the UI
// can render its checklist + Coverage panel before any scan completes.
type availableCheckResponse struct {
	ID          string   `json:"id"`
	Category    string   `json:"category"`
	Applicable  bool     `json:"applicable"`
	Title       string   `json:"title,omitempty"`
	Description string   `json:"description,omitempty"`
	References  []string `json:"references,omitempty"`
}

// ListAvailableSecurityChecks handles
// GET /projects/:pid/hosts/:hid/security-checks. Proxies a live
// ListSecurityChecks RPC so the UI gets the full set of registered
// checks (not just the ones that have run before). Falls back to a
// 404 when the agent isn't connected — UI degrades to deriving the
// list from the persisted scan's checks[] in that case.
func (h *HostsHandler) ListAvailableSecurityChecks(c *gin.Context) {
	pid := c.Param("pid")
	hid := c.Param("hid")
	if h.svc == nil {
		c.JSON(http.StatusNotImplemented, gin.H{"error": "live security scan not configured"})
		return
	}
	host, err := h.db.Hosts().GetByID(c.Request.Context(), hid)
	if errors.Is(err, storage.ErrNotFound) || (err == nil && host.ProjectID != pid) {
		c.JSON(http.StatusNotFound, gin.H{"error": "host not found"})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "lookup host"})
		return
	}
	if host.AgentID == "" {
		c.JSON(http.StatusNotFound, gin.H{"error": "host has no registered agent"})
		return
	}
	resp, err := core.CallAgentRPC(c.Request.Context(), h.svc, host.AgentID, &v2pb.RpcRequest{
		Payload: &v2pb.RpcRequest_ListSecurityChecks{ListSecurityChecks: &v2pb.ListSecurityChecksRequest{}},
	})
	if err != nil {
		var notConnected *core.ErrAgentNotConnected
		if errors.As(err, &notConnected) {
			c.JSON(http.StatusNotFound, gin.H{"error": "agent not connected"})
			return
		}
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
		return
	}
	if resp.Error != "" {
		c.JSON(http.StatusBadGateway, gin.H{"error": resp.Error})
		return
	}
	listProto := resp.GetListSecurityChecks()
	if listProto == nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": "agent returned empty checks response"})
		return
	}
	out := make([]availableCheckResponse, 0, len(listProto.GetChecks()))
	for _, ch := range listProto.GetChecks() {
		out = append(out, availableCheckResponse{
			ID:          ch.GetId(),
			Category:    ch.GetCategory(),
			Applicable:  ch.GetApplicable(),
			Title:       ch.GetTitle(),
			Description: ch.GetDescription(),
			References:  append([]string(nil), ch.GetReferences()...),
		})
	}
	c.JSON(http.StatusOK, gin.H{"checks": out})
}

// ListSecurityScans handles GET /projects/:pid/hosts/:hid/security-scans
// and returns lightweight summary rows (no findings) newest-first.
// Optional ?limit=N (default 10, max 50).
func (h *HostsHandler) ListSecurityScans(c *gin.Context) {
	pid := c.Param("pid")
	hid := c.Param("hid")
	host, err := h.db.Hosts().GetByID(c.Request.Context(), hid)
	if errors.Is(err, storage.ErrNotFound) || (err == nil && host.ProjectID != pid) {
		c.JSON(http.StatusNotFound, gin.H{"error": "host not found"})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "lookup host"})
		return
	}
	limit := 10
	if s := c.Query("limit"); s != "" {
		if n, err := strconv.Atoi(s); err == nil {
			limit = n
		}
	}
	scans, err := h.db.SecurityScans().ListScansForHost(c.Request.Context(), host.ID, limit)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "list scans"})
		return
	}
	out := make([]scanSummaryResponse, 0, len(scans))
	for _, s := range scans {
		out = append(out, scanSummaryResponse{
			ID:             s.ID,
			StartedAtUnix:  s.StartedAtUnix,
			ElapsedMs:      s.ElapsedMs,
			Error:          s.Error,
			SeverityCounts: s.SeverityCounts,
		})
	}
	c.JSON(http.StatusOK, gin.H{"scans": out})
}

// buildStorageRows turns an agent SecurityScanResponse into the
// storage rows we'll persist. Generates fresh row UUIDs so two
// concurrent scans on the same host can't collide. Severity counts
// on the scan row are recomputed by storage.Save from the findings,
// so we leave those zero here.
func buildStorageRows(projectID, hostID string, src *v2pb.SecurityScanResponse) (*storage.SecurityScan, []*storage.SecurityFinding) {
	scanID := uuid.NewString()
	checksJSON := []byte("[]")
	if checks := src.GetChecks(); len(checks) > 0 {
		// Convert each proto CheckResult to a small JSON-friendly
		// struct. The shape mirrors the proto; defining it inline
		// keeps the wire shape close to the storage shape.
		type checkRow struct {
			ID           string `json:"id"`
			Category     string `json:"category"`
			Status       string `json:"status"`
			Error        string `json:"error,omitempty"`
			ElapsedMs    uint64 `json:"elapsed_ms"`
			FindingCount uint32 `json:"finding_count"`
		}
		rows := make([]checkRow, 0, len(checks))
		for _, c := range checks {
			rows = append(rows, checkRow{
				ID:           c.GetId(),
				Category:     c.GetCategory(),
				Status:       c.GetStatus(),
				Error:        c.GetError(),
				ElapsedMs:    c.GetElapsedMs(),
				FindingCount: c.GetFindingCount(),
			})
		}
		if b, err := json.Marshal(rows); err == nil {
			checksJSON = b
		}
	}
	scan := &storage.SecurityScan{
		ID:            scanID,
		ProjectID:     projectID,
		HostID:        hostID,
		StartedAtUnix: src.GetStartedAtUnix(),
		ElapsedMs:     int64(src.GetElapsedMs()),
		Error:         src.GetError(),
		ChecksJSON:    string(checksJSON),
	}
	findings := make([]*storage.SecurityFinding, 0, len(src.GetFindings()))
	for _, f := range src.GetFindings() {
		refsJSON := "[]"
		if refs := f.GetReferences(); len(refs) > 0 {
			if b, err := json.Marshal(refs); err == nil {
				refsJSON = string(b)
			}
		}
		findings = append(findings, &storage.SecurityFinding{
			ID:             uuid.NewString(),
			ScanID:         scanID,
			HostID:         hostID,
			ProjectID:      projectID,
			FindingID:      f.GetId(),
			CheckID:        f.GetCheckId(),
			Category:       f.GetCategory(),
			Severity:       f.GetSeverity(),
			Title:          f.GetTitle(),
			Description:    f.GetDescription(),
			Evidence:       f.GetEvidence(),
			Remediation:    f.GetRemediation(),
			ReferencesJSON: refsJSON,
		})
	}
	return scan, findings
}

// mergePartialScan folds a partial-scan result (only the targeted
// checks ran) into the prior persisted scan so the new row carries
// every check's most-recent state. Without this, re-running just
// `ssh.config` would produce a saved scan with no kernel/sysctl
// findings and the HostCard severity badge would suddenly turn green
// — visually correct only for the latest single check, not the host.
//
// Algorithm:
//   - "targeted" = the set of check ids the agent actually ran this
//     time (i.e. every entry in the proto response's checks[]).
//   - For checks NOT in `targeted`: copy their findings + their
//     CheckResult entry from the prior scan, re-stamped with the
//     fresh scan id so they live under the new row.
//   - For checks IN `targeted`: keep the fresh data verbatim.
//
// Returns the same `fresh.scan` (mutated in place) and the merged
// findings slice. Caller saves that pair as one transaction.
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

	// Carry over non-targeted findings, re-stamped onto the new
	// scan so they ride into the same row save.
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

	// Merge the per-check status array. Targeted checks come from
	// the fresh proto response; non-targeted ones are pulled from
	// the prior row's checks_json.
	type checkRow struct {
		ID           string `json:"id"`
		Category     string `json:"category"`
		Status       string `json:"status"`
		Error        string `json:"error,omitempty"`
		ElapsedMs    uint64 `json:"elapsed_ms"`
		FindingCount uint32 `json:"finding_count"`
	}
	mergedChecks := []checkRow{}
	if len(freshScan.ChecksJSON) > 0 {
		_ = json.Unmarshal([]byte(freshScan.ChecksJSON), &mergedChecks)
	}
	if priorScan.ChecksJSON != "" {
		var prior []checkRow
		if err := json.Unmarshal([]byte(priorScan.ChecksJSON), &prior); err == nil {
			for _, p := range prior {
				if _, hit := targeted[p.ID]; hit {
					continue
				}
				mergedChecks = append(mergedChecks, p)
			}
		}
	}
	if b, err := json.Marshal(mergedChecks); err == nil {
		freshScan.ChecksJSON = string(b)
	}
	return freshScan, merged
}

// registerHostSecurityScanRoutes mounts the per-host security scan
// routes under /api/v1/projects/:pid/hosts. They still carry the
// project-role middleware; they move behind the operation layer with
// the other security routes (#441).
func registerHostSecurityScanRoutes(engine *gin.Engine, h *HostsHandler, rbac *RBAC) {
	viewer := engine.Group("/api/v1/projects/:pid/hosts")
	viewer.Use(rbac.RequireAuth(), rbac.RequireProjectRole("pid", user.RoleViewer))
	viewer.GET("/:hid/security-scan", h.GetSecurityScan)
	viewer.GET("/:hid/security-scans", h.ListSecurityScans)
	viewer.GET("/:hid/security-checks", h.ListAvailableSecurityChecks)

	// Re-scan triggers an agent RPC and writes a new DB row, so it
	// sits one tier above the reads in the role gate.
	operator := engine.Group("/api/v1/projects/:pid/hosts")
	operator.Use(rbac.RequireAuth(), rbac.RequireProjectRole("pid", user.RoleOperator))
	operator.POST("/:hid/security-scan", h.RescanHost)
}
