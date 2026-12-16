package api

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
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
