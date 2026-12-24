package api

import (
	"encoding/json"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/storage"
)

// SecurityFindingsHandler serves the project-level cross-host
// findings list — the flat table that powers the Security top-tab
// in the UI. The per-host history endpoints live next to the host
// CRUD on HostsHandler.
type SecurityFindingsHandler struct {
	ops *operations.Service
}

func NewSecurityFindingsHandler(db *storage.DB) *SecurityFindingsHandler {
	return &SecurityFindingsHandler{ops: operations.New(operations.Deps{DB: db})}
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
//	finding_id=a.b,c.*       CSV — ids that q matches as well as its text
//	cursor=<opaque>          next_cursor of the previous page
//	limit=<n>                page size; default 50, capped at 200
//
// The storage layer restricts results to the latest scan per host so
// the project view always shows current posture (operators don't
// have to filter out historical noise from older scans).
//
// @Summary     List the security findings of a project
// @Description From the newest scan of each host. Needs hosts:read.
// @ID          list_security_findings
// @Tags        security
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       severity query string false "Only these severities, separated by commas"
// @Param       category query string false "Only these categories, separated by commas"
// @Param       host_id query string false "Only this host"
// @Param       q query string false "Text in the title or evidence"
// @Param       finding_id query string false "Only with q: finding IDs that match as well as the text, separated by commas, at most 100. A part of an ID may be *"
// @Param       limit query int false "Page size (default 50, max 200)"
// @Param       cursor query string false "next_cursor of the previous page"
// @Success     200 {object} findingsPageResponse
// @Failure     400 {object} errorJSON "invalid cursor or finding_id"
// @Failure     403 {object} deniedJSON "missing hosts:read"
// @Failure     404 {object} errorJSON "no such project"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/security-findings [get]
func (h *SecurityFindingsHandler) List(c *gin.Context) {
	filter := findingsFilterFromQuery(c)
	if ids := filter.OrFindingIDs; len(ids) > 0 {
		wrong := func(id string) bool { return !findingIDPattern.MatchString(id) }
		if strings.TrimSpace(filter.Q) == "" || len(ids) > maxFindingIDs || slices.ContainsFunc(ids, wrong) {
			badRequest(c, "finding_id needs q and takes at most %d finding IDs", maxFindingIDs)
			return
		}
	}
	page, err := h.ops.ListFindings.Do(c.Request.Context(), restCaller(c), &operations.ListFindingsRequest{
		Project: c.Param("pid"), Filter: filter,
	})
	if err != nil {
		writeError(c, err)
		return
	}
	out := findingsPageResponse{
		Findings:   make([]findingResponse, 0, len(page.Findings)),
		NextCursor: page.Next,
		Total:      page.Total,
	}
	if page.Total != nil {
		out.TotalCapped = page.Capped
	}
	for _, f := range page.Findings {
		row := toFindingResponse(f, true)
		row.HostName = page.HostNames[f.HostID]
		out.Findings = append(out.Findings, row)
	}
	c.JSON(http.StatusOK, out)
}

// Summary handles GET /api/v1/projects/:pid/security-findings/summary.
//
// @Summary     Count a project's critical and high findings
// @Description The critical and high findings of each host's current results,
// @Description as security-findings?severity=critical,high lists them: how many of
// @Description each, on how many hosts, and per category. scanned_hosts says how
// @Description many of the approved hosts have been scanned at all. Needs
// @Description hosts:read.
// @ID          security_findings_summary
// @x-web-ui    true
// @Tags        security
// @Produce     json
// @Param       pid path string true "Project ID"
// @Success     200 {object} storage.FindingsSummary
// @Failure     403 {object} deniedJSON "missing hosts:read"
// @Failure     404 {object} errorJSON "no such project"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/security-findings/summary [get]
func (h *SecurityFindingsHandler) Summary(c *gin.Context) {
	res, err := h.ops.FindingsSummary.Do(c.Request.Context(), restCaller(c), &operations.ProjectRequest{Project: c.Param("pid")})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

const maxFindingIDs = 100

// findingIDPattern is an ID such as ssh.x11_forwarding, or one with "*" for
// a whole part, such as *.jwt.
var findingIDPattern = regexp.MustCompile(`^(\*|[\w-]+)(\.(\*|[\w-]+))+$`)

func findingsFilterFromQuery(c *gin.Context) storage.ListFindingsFilter {
	filter := storage.ListFindingsFilter{
		HostID:   c.Query("host_id"),
		Q:        c.Query("q"),
		Cursor:   c.Query("cursor"),
		Severity: splitCSV(c.Query("severity")),
		Category: splitCSV(c.Query("category")),

		OrFindingIDs: splitCSV(c.Query("finding_id")),
	}
	if n, err := strconv.Atoi(c.Query("limit")); err == nil {
		filter.Limit = n
	}
	return filter
}

// RegisterV1SecurityFindingsRoutes mounts the project-scoped
// findings routes. Read-only — the writes happen via the per-host
// rescan endpoint on HostsHandler. Authentication only: the operation
// authorizes (hosts:read on the project).
func RegisterV1SecurityFindingsRoutes(engine *gin.Engine, h *SecurityFindingsHandler, rbac *RBAC) {
	g := engine.Group("/api/v1/projects/:pid/security-findings")
	g.Use(rbac.RequireAuth())
	g.GET("", h.List)
	g.GET("/summary", h.Summary)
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
	ChecksRaw json.RawMessage `json:"checks" swaggertype:"array,object"`
}

type scanSummaryResponse struct {
	ID             string                 `json:"id"`
	StartedAtUnix  int64                  `json:"started_at_unix"`
	ElapsedMs      int64                  `json:"elapsed_ms"`
	Error          string                 `json:"error,omitempty"`
	SeverityCounts storage.SeverityCounts `json:"severity_counts"`
}

type findingResponse struct {
	ID          string   `json:"id"`         // storage row id
	FindingID   string   `json:"finding_id"` // stable id like "ssh.permitrootlogin"
	CheckID     string   `json:"check_id"`
	Category    string   `json:"category"`
	Severity    string   `json:"severity" enums:"critical,high,medium,low,info"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Evidence    string   `json:"evidence"`
	Remediation string   `json:"remediation"`
	References  []string `json:"references,omitempty"`
	// Only in lists across hosts.
	HostID        string `json:"host_id,omitempty"`
	HostName      string `json:"host_name,omitempty"`
	ScannedAtUnix int64  `json:"scanned_at_unix,omitempty"`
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
// persists the result, and returns it. The security_scan operation
// needs hosts:scan: the call drives agent work (file walks, /proc
// reads) and writes a row the hosts list shows.
//
// @Summary     Scan a host for security problems
// @Description Runs the checks now, saves the result and answers it. Naming checks or
// @Description categories runs only those and keeps what the others found last. Needs
// @Description hosts:scan.
// @ID          security_scan
// @Tags        security
// @Accept      json
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       hid path string true "Host ID"
// @Param       body body rescanRequest false "What to run; everything without it"
// @Success     200 {object} scanResponse
// @Failure     403 {object} deniedJSON "missing hosts:scan"
// @Failure     404 {object} errorJSON "no such host in the project, or its agent is offline"
// @Failure     409 {object} errorJSON "a Windows host whose agent is too old for the checks (needs_agent_upgrade)"
// @Failure     502 {object} errorJSON "the agent failed or lacks the plugin"
// @Failure     504 {object} errorJSON "no answer in time"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/security-scan [post]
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

	var body rescanRequest
	_ = c.ShouldBindJSON(&body)
	res, err := h.ops.SecurityScan.Do(c.Request.Context(), restCaller(c), &operations.SecurityScanRequest{
		HostTarget: restHostTarget(c),
		CheckIDs:   body.CheckIDs, Categories: body.Categories, PerCheckTimeoutMs: body.PerCheckTimeoutMs,
	})
	if err != nil {
		writeError(c, err)
		return
	}
	findingCount, persisted = len(res.Findings), true
	c.JSON(http.StatusOK, toScanResponse(res.Scan, res.Findings))
}

// GetSecurityScan handles GET /projects/:pid/hosts/:hid/security-scan
// and returns the latest persisted scan + findings, or 404 when the
// host has never been scanned. Read-only (hosts:read).
//
// Optional ?scan_id=... selects a specific historical scan of this
// host (used by the per-host History dropdown).
//
// @Summary     Get a security scan of a host
// @Description The newest one unless scan_id names another. Needs hosts:read.
// @ID          get_security_scan
// @Tags        security
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       hid path string true "Host ID"
// @Param       scan_id query string false "ID of a scan of this host"
// @Success     200 {object} scanResponse
// @Failure     403 {object} deniedJSON "missing hosts:read"
// @Failure     404 {object} errorJSON "no such host or scan, or the host was never scanned"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/security-scan [get]
func (h *HostsHandler) GetSecurityScan(c *gin.Context) {
	res, err := h.ops.GetSecurityScan.Do(c.Request.Context(), restCaller(c), &operations.GetSecurityScanRequest{
		HostTarget: restHostTarget(c), ScanID: c.Query("scan_id"),
	})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, toScanResponse(res.Scan, res.Findings))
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
//
// @Summary     List the security checks of a host
// @Description What a scan of this host can run. Needs hosts:read.
// @ID          list_security_checks
// @Tags        security
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       hid path string true "Host ID"
// @Success     200 {object} object{checks=[]availableCheckResponse}
// @Failure     403 {object} deniedJSON "missing hosts:read"
// @Failure     404 {object} errorJSON "no such host in the project, or its agent is offline"
// @Failure     409 {object} errorJSON "a Windows host whose agent is too old for the checks (needs_agent_upgrade)"
// @Failure     502 {object} errorJSON "the agent failed or lacks the plugin"
// @Failure     504 {object} errorJSON "no answer in time"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/security-checks [get]
func (h *HostsHandler) ListAvailableSecurityChecks(c *gin.Context) {
	res, err := h.ops.ListSecurityChecks.Do(c.Request.Context(), restCaller(c), &operations.GetHostRequest{
		HostTarget: restHostTarget(c),
	})
	if err != nil {
		writeError(c, err)
		return
	}
	out := make([]availableCheckResponse, 0, len(res.Checks))
	for _, ch := range res.Checks {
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
//
// @Summary     List the security scans of a host
// @Description Newest first, without what they found. Needs hosts:read.
// @ID          list_security_scans
// @Tags        security
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       hid path string true "Host ID"
// @Param       limit query int false "At most this many (default 10, max 50)"
// @Success     200 {object} object{scans=[]scanSummaryResponse}
// @Failure     403 {object} deniedJSON "missing hosts:read"
// @Failure     404 {object} errorJSON "no such project or host"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/security-scans [get]
func (h *HostsHandler) ListSecurityScans(c *gin.Context) {
	res, err := h.ops.ListSecurityScans.Do(c.Request.Context(), restCaller(c), &operations.HostHistoryRequest{
		HostTarget: restHostTarget(c), Limit: historyLimit(c),
	})
	if err != nil {
		writeError(c, err)
		return
	}
	out := make([]scanSummaryResponse, 0, len(res.Scans))
	for _, s := range res.Scans {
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

// historyLimit is the ?limit= of a per-host history list, 10 when
// absent or not a number.
func historyLimit(c *gin.Context) int {
	limit := 10
	if s := c.Query("limit"); s != "" {
		if n, err := strconv.Atoi(s); err == nil {
			limit = n
		}
	}
	return limit
}

// registerHostSecurityScanRoutes mounts the per-host security scan
// routes under /api/v1/projects/:pid/hosts. Authentication only: the
// operations authorize (hosts:read for the reads, hosts:scan to run a
// scan, which calls the agent and writes a new row).
func registerHostSecurityScanRoutes(engine *gin.Engine, h *HostsHandler, rbac *RBAC) {
	g := engine.Group("/api/v1/projects/:pid/hosts")
	g.Use(rbac.RequireAuth())
	g.GET("/:hid/security-scan", h.GetSecurityScan)
	g.GET("/:hid/security-scans", h.ListSecurityScans)
	g.GET("/:hid/security-checks", h.ListAvailableSecurityChecks)
	g.POST("/:hid/security-scan", h.RescanHost)
}
