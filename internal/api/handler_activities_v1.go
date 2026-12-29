package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/storage"
)

// ActivitiesHandler serves read/export over the unified activity log
// through the activity operations (internal/operations), which
// authorize and decide what each caller sees. Writes always go via
// the activity recorder, never this handler.
type ActivitiesHandler struct {
	ops *operations.Service
}

// NewActivitiesHandler builds a handler bound to the given storage.
func NewActivitiesHandler(db *storage.DB) *ActivitiesHandler {
	return &ActivitiesHandler{ops: operations.New(operations.Deps{DB: db})}
}

type listActivitiesResponse struct {
	Items      []operations.ActivityView `json:"items"`
	NextCursor string                    `json:"next_cursor,omitempty"`
	Total      *int64                    `json:"total,omitempty"`
	// TotalCapped is true when more rows match than the server counts
	// (storage.ActivityCountCap); Total is then that cap, a lower bound.
	TotalCapped bool `json:"total_capped,omitempty"`
}

// ListProject handles GET /api/v1/projects/:pid/activities.
//
// Query parameters:
//
//	from / to       RFC3339 timestamps (inclusive)
//	category        comma-separated list
//	action          repeated
//	actor           username or actor_user, exact match
//	actor_type      comma-separated list of raw actor types
//	                (user|api_token|agent|system|anonymous)
//	source          high-level alias mapping to actor_type sets:
//	                  human  → user, api_token
//	                  agent  → agent
//	                  system → system, anonymous
//	                Multiple values may be comma-separated; combined
//	                with actor_type they union. Powers the
//	                "Users / Agents / System" segment in the UI.
//	outcome         success|denied|error
//	session_id      exact match on session_id
//	target_type     exact match
//	target_id       exact match
//	q               full-text search (FTS5, prefix match per term) on
//	                action / target_label / meta
//	limit           default 50, max 200
//	cursor          opaque keyset cursor
//	include_global  when true, merge the project_id IS NULL (global)
//	                rows the caller may see: every one for a global
//	                admin, the caller's own for anyone else
//	include_total   when true, include Total count (extra query, opt-in).
//	                Counting stops at 10,000; total_capped marks a
//	                capped (lower-bound) total.
//
// @Summary     List a project's activity
// @Description Newest first. Repeated reads may be coalesced into one row with
// @Description count, first_at and last_at. A long command is shortened in meta;
// @Description full_command has all of it, and q finds it there, for callers with
// @Description inventory:history in the project.
// @ID          list_activities
// @Tags        activities
// @Produce     json
// @Param       pid            path  string true  "Project ID"
// @Param       from           query string false "RFC3339 lower bound (inclusive)"
// @Param       to             query string false "RFC3339 upper bound (inclusive)"
// @Param       category       query string false "Comma-separated categories"
// @Param       action         query string false "Action (repeatable, comma-separated)"
// @Param       actor          query string false "Actor: username or ID, exact match"
// @Param       actor_type     query string false "Comma-separated: user, api_token, agent, system, anonymous"
// @Param       source         query string false "Comma-separated: human, agent, system"
// @Param       outcome        query string false "success | denied | error"
// @Param       session_id     query string false "Session ID"
// @Param       token          query string false "ID of the personal access token used"
// @Param       target_type    query string false "Target type"
// @Param       target_id      query string false "Target ID"
// @Param       q              query string false "Full-text search, prefix match per term"
// @Param       limit          query int    false "Default 50, max 200"
// @Param       cursor         query string false "Opaque keyset cursor"
// @Param       include_total  query bool   false "Include a total count (capped at 10,000)"
// @Param       include_global query bool   false "Merge global (project-less) rows: all of them for a global admin, the caller's own otherwise"
// @Success     200 {object} listActivitiesResponse
// @Failure     400 {object} errorJSON
// @Failure     404 {object} errorJSON "no such project"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/activities [get]
func (h *ActivitiesHandler) ListProject(c *gin.Context) {
	filter, err := parseActivityListQuery(c)
	if err != nil {
		badRequest(c, "%s", err)
		return
	}
	page, err := h.ops.ListActivities.Do(c.Request.Context(), restCaller(c), &operations.ListActivitiesRequest{
		Project: c.Param("pid"), Filter: filter,
		IncludeGlobal: queryBool(c, "include_global"), IncludeTotal: queryBool(c, "include_total"),
	})
	serveActivityPage(c, page, err)
}

// ListGlobal handles GET /api/v1/activities (global admins only).
//
// @Summary     List activity across all projects (global admin)
// @Description Same filters as the project listing, plus scope. full_command needs
// @Description inventory:history among the scopes of a token.
// @ID          list_all_activities
// @Tags        activities
// @Produce     json
// @Param       from           query string false "RFC3339 lower bound (inclusive)"
// @Param       to             query string false "RFC3339 upper bound (inclusive)"
// @Param       category       query string false "Comma-separated categories"
// @Param       action         query string false "Action (repeatable, comma-separated)"
// @Param       actor          query string false "Actor: username or ID, exact match"
// @Param       actor_type     query string false "Comma-separated: user, api_token, agent, system, anonymous"
// @Param       source         query string false "Comma-separated: human, agent, system"
// @Param       outcome        query string false "success | denied | error"
// @Param       session_id     query string false "Session ID"
// @Param       token          query string false "ID of the personal access token used"
// @Param       target_type    query string false "Target type"
// @Param       target_id      query string false "Target ID"
// @Param       q              query string false "Full-text search, prefix match per term"
// @Param       limit          query int    false "Default 50, max 200"
// @Param       cursor         query string false "Opaque keyset cursor"
// @Param       include_total  query bool   false "Include a total count (capped at 10,000)"
// @Param       id             query int    false "Only this entry"
// @Param       scope          query string false "global (project-less rows only) | project (with project_id)"
// @Param       project_id     query string false "Project ID, with scope=project"
// @Success     200 {object} listActivitiesResponse
// @Failure     400 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/activities [get]
func (h *ActivitiesHandler) ListGlobal(c *gin.Context) {
	filter, err := parseActivityListQuery(c)
	if err != nil {
		badRequest(c, "%s", err)
		return
	}
	if raw := c.Query("id"); raw != "" {
		if filter.ID, err = strconv.ParseInt(raw, 10, 64); err != nil || filter.ID <= 0 {
			badRequest(c, "id must be the id of an entry")
			return
		}
	}
	// No ProjectID filter → every row. A caller who wants only global
	// rows passes ?scope=global.
	switch strings.ToLower(c.Query("scope")) {
	case "global":
		empty := ""
		filter.ProjectID = &empty
	case "project":
		if pid := c.Query("project_id"); pid != "" {
			filter.ProjectID = &pid
		}
	}
	page, err := h.ops.ListAllActivities.Do(c.Request.Context(), restCaller(c), &operations.ListAllActivitiesRequest{
		Filter: filter, IncludeTotal: queryBool(c, "include_total"),
	})
	serveActivityPage(c, page, err)
}

func serveActivityPage(c *gin.Context, page *operations.ActivityPage, err error) {
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, listActivitiesResponse{
		Items:       operations.ActivityViews(page.Items),
		NextCursor:  page.NextCursor,
		Total:       page.Total,
		TotalCapped: page.TotalCapped,
	})
}

// ExportProject streams every matching activity as JSONL or CSV. No
// cursor-based pagination here — export is expected to be a one-shot,
// download-to-disk operation. The export itself is recorded as an
// activity (meta-audit).
//
// @Summary     Export the activity of a project
// @Description Newest first, all that match. The export is itself an entry of the
// @Description activity log. Needs activity:export. full_command is empty without
// @Description inventory:history.
// @ID          export_activities
// @Tags        activities
// @Produce     application/x-ndjson,text/csv,json
// @Param       pid path string true "Project ID"
// @Param       format query string false "File format (default jsonl)" Enums(jsonl, csv)
// @Param       from query string false "From this time (RFC3339)"
// @Param       to query string false "Until this time (RFC3339)"
// @Param       category query string false "Only these categories, separated by commas"
// @Param       action query string false "Only these actions, separated by commas"
// @Param       actor query string false "User name or ID"
// @Param       actor_type query string false "user, api_token, agent, system or anonymous, separated by commas"
// @Param       source query string false "human, agent or system, separated by commas"
// @Param       outcome query string false "success, denied or error"
// @Param       session_id query string false "Session ID"
// @Param       token query string false "ID of the personal access token used"
// @Param       target_type query string false "Target type"
// @Param       target_id query string false "Target ID"
// @Param       q query string false "Words in the entry"
// @Param       include_global query bool false "Also entries of no project: all of them for a global admin, the caller's own otherwise"
// @Success     200 {file} file
// @Failure     400 {object} errorJSON "invalid filter or format"
// @Failure     403 {object} deniedJSON "missing activity:export"
// @Failure     404 {object} errorJSON "no such project"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/activities/export [get]
func (h *ActivitiesHandler) ExportProject(c *gin.Context) {
	filter, err := parseActivityListQuery(c)
	if err != nil {
		badRequest(c, "%s", err)
		return
	}
	projectID := c.Param("pid")
	exp, err := h.ops.ExportActivities.Do(c.Request.Context(), restCaller(c), &operations.ExportActivitiesRequest{
		Project: projectID, Filter: filter, IncludeGlobal: queryBool(c, "include_global"), Format: activityExportFormat(c),
	})
	streamActivityExport(c, exp, err, projectID)
}

// ExportGlobal is the cross-project export; restricted to global admin.
//
// @Summary     Export the activity of the server
// @Description Newest first, all that match. The export is itself an entry of the
// @Description activity log. Needs activity:export. full_command is empty without
// @Description inventory:history.
// @ID          export_all_activities
// @Tags        activities
// @Produce     application/x-ndjson,text/csv,json
// @Param       format query string false "File format (default jsonl)" Enums(jsonl, csv)
// @Param       from query string false "From this time (RFC3339)"
// @Param       to query string false "Until this time (RFC3339)"
// @Param       category query string false "Only these categories, separated by commas"
// @Param       action query string false "Only these actions, separated by commas"
// @Param       actor query string false "User name or ID"
// @Param       actor_type query string false "user, api_token, agent, system or anonymous, separated by commas"
// @Param       source query string false "human, agent or system, separated by commas"
// @Param       outcome query string false "success, denied or error"
// @Param       session_id query string false "Session ID"
// @Param       token query string false "ID of the personal access token used"
// @Param       target_type query string false "Target type"
// @Param       target_id query string false "Target ID"
// @Param       q query string false "Words in the entry"
// @Success     200 {file} file
// @Failure     400 {object} errorJSON "invalid filter or format"
// @Failure     403 {object} deniedJSON "missing activity:export"
// @Security    BearerAuth
// @Router      /api/v1/activities/export [get]
func (h *ActivitiesHandler) ExportGlobal(c *gin.Context) {
	filter, err := parseActivityListQuery(c)
	if err != nil {
		badRequest(c, "%s", err)
		return
	}
	exp, err := h.ops.ExportAllActivities.Do(c.Request.Context(), restCaller(c), &operations.ExportAllActivitiesRequest{
		Filter: filter, Format: activityExportFormat(c),
	})
	streamActivityExport(c, exp, err, "")
}

func activityExportFormat(c *gin.Context) string {
	return strings.ToLower(c.DefaultQuery("format", "jsonl"))
}

// streamActivityExport writes an authorized export page by page, so
// the whole result set is never held in memory. The operation recorded
// the export itself.
func streamActivityExport(c *gin.Context, exp *operations.ActivityExport, err error, projectID string) {
	if err != nil {
		writeError(c, err)
		return
	}
	switch exp.Format {
	case "jsonl":
		c.Header("Content-Type", "application/x-ndjson; charset=utf-8")
		streamJSONL(c, exp)
	case "csv":
		fname := "platypus-activities"
		if projectID != "" {
			fname += "-" + projectID
		}
		c.Header("Content-Type", "text/csv; charset=utf-8")
		c.Header("Content-Disposition", `attachment; filename="`+fname+`.csv"`)
		streamCSV(c, exp)
	}
}

func streamJSONL(c *gin.Context, exp *operations.ActivityExport) {
	enc := json.NewEncoder(c.Writer)
	for {
		page, err := exp.Next(c.Request.Context())
		if err != nil {
			_, _ = fmt.Fprintf(c.Writer,
				"\n{\"error\":%q}\n", err.Error())
			return
		}
		if page == nil {
			return
		}
		for _, a := range page {
			if err := enc.Encode(operations.NewActivityView(a)); err != nil {
				return
			}
		}
	}
}

func streamCSV(c *gin.Context, exp *operations.ActivityExport) {
	w := newCSVWriter(c.Writer)
	defer w.Flush()

	if err := w.Write([]string{
		"id", "at", "project_id", "actor_type", "actor_user", "actor_ip",
		"actor_ua", "actor_token_id", "category", "action",
		"target_type", "target_id", "target_label", "outcome", "error",
		"duration_ms", "request_id", "session_id", "meta",
		"count", "first_at", "last_at", "actor_name", "full_command",
	}); err != nil {
		return
	}
	for {
		page, err := exp.Next(c.Request.Context())
		if err != nil {
			_, _ = fmt.Fprintf(c.Writer,
				"\n# error: %s\n", err.Error())
			return
		}
		if page == nil {
			return
		}
		for _, a := range page {
			if err := w.Write(activityCSVRow(a)); err != nil {
				return
			}
		}
		w.Flush()
	}
}

// activityCSVRow is a's export row, in streamCSV's column order.
func activityCSVRow(a *storage.Activity) []string {
	projectID := ""
	if a.ProjectID != nil {
		projectID = *a.ProjectID
	}
	duration := ""
	if a.DurationMs != nil {
		duration = strconv.FormatInt(*a.DurationMs, 10)
	}
	v := operations.NewActivityView(a)
	return []string{
		strconv.FormatInt(a.ID, 10),
		a.At.UTC().Format(time.RFC3339Nano),
		projectID, a.ActorType, a.ActorUser, a.ActorIP, a.ActorUA,
		a.ActorTokenID, a.Category, a.Action, a.TargetType,
		a.TargetID, a.TargetLabel, a.Outcome, a.Error,
		duration, a.RequestID, a.SessionID, a.Meta,
		strconv.FormatInt(v.Count, 10),
		a.At.UTC().Format(time.RFC3339Nano),
		v.LastAt.Format(time.RFC3339Nano),
		a.ActorName, a.FullCommand,
	}
}

// parseActivityListQuery extracts filter parameters from the request.
// Returns an error on malformed timestamps or numeric fields; the rest
// are tolerated (unknown values just don't match).
func parseActivityListQuery(c *gin.Context) (storage.ActivityFilter, error) {
	f := storage.ActivityFilter{
		ActorUser:    c.Query("actor"),
		Outcome:      c.Query("outcome"),
		SessionID:    c.Query("session_id"),
		ActorTokenID: c.Query("token"),
		TargetType:   c.Query("target_type"),
		TargetID:     c.Query("target_id"),
		Search:       c.Query("q"),
		Cursor:       c.Query("cursor"),
	}
	if s := c.Query("from"); s != "" {
		t, err := parseTimeFlexible(s)
		if err != nil {
			return f, fmt.Errorf("invalid from=%q: %w", s, err)
		}
		f.From = t
	}
	if s := c.Query("to"); s != "" {
		t, err := parseTimeFlexible(s)
		if err != nil {
			return f, fmt.Errorf("invalid to=%q: %w", s, err)
		}
		f.To = t
	}
	if s := c.Query("category"); s != "" {
		for p := range strings.SplitSeq(s, ",") {
			p = strings.TrimSpace(p)
			if p != "" {
				f.Categories = append(f.Categories, p)
			}
		}
	}
	if actions := c.QueryArray("action"); len(actions) > 0 {
		for _, a := range actions {
			for p := range strings.SplitSeq(a, ",") {
				p = strings.TrimSpace(p)
				if p != "" {
					f.Actions = append(f.Actions, p)
				}
			}
		}
	}
	// actor_type and source merge into the same dimension. We
	// dedupe so a caller passing both ?source=human&actor_type=user
	// doesn't end up with `actor_type IN ('user','user')` and a
	// confusing query plan.
	seenActor := make(map[string]struct{})
	addActorType := func(t string) {
		t = strings.TrimSpace(t)
		if t == "" {
			return
		}
		if _, ok := seenActor[t]; ok {
			return
		}
		seenActor[t] = struct{}{}
		f.ActorTypes = append(f.ActorTypes, t)
	}
	if s := c.Query("actor_type"); s != "" {
		for p := range strings.SplitSeq(s, ",") {
			addActorType(p)
		}
	}
	if s := c.Query("source"); s != "" {
		for p := range strings.SplitSeq(s, ",") {
			for _, t := range expandSourceAlias(p) {
				addActorType(t)
			}
		}
	}
	if s := c.Query("limit"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 0 {
			return f, fmt.Errorf("invalid limit=%q", s)
		}
		f.Limit = n
	}
	return f, nil
}

// expandSourceAlias maps a source of the web UI to the actor_type values of
// the rows. An unknown one gives nil and is skipped, so a typo shows all
// sources instead of an error. "system" includes anonymous: what happens
// before anybody is authenticated.
func expandSourceAlias(alias string) []string {
	switch strings.ToLower(strings.TrimSpace(alias)) {
	case "human", "users", "user":
		return []string{storage.ActorTypeUser, storage.ActorTypeAPIToken}
	case "agent", "agents", "link":
		return []string{storage.ActorTypeAgent}
	case "system":
		return []string{storage.ActorTypeSystem, storage.ActorTypeAnonymous}
	default:
		return nil
	}
}

// parseTimeFlexible accepts RFC3339 or unix seconds. RFC3339 is preferred
// for human-written URLs; unix seconds stays for legacy integrations.
func parseTimeFlexible(s string) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.UTC(), nil
	}
	if sec, err := strconv.ParseInt(s, 10, 64); err == nil {
		return time.Unix(sec, 0).UTC(), nil
	}
	return time.Time{}, fmt.Errorf("not RFC3339 or unix seconds")
}

func queryBool(c *gin.Context, key string) bool {
	switch strings.ToLower(c.Query(key)) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

// RegisterV1ActivitiesRoutes mounts the read/export surface.
// Authentication only: the operations authorize (activity:read to
// list a project's log, activity:export to download it; the global
// log is for global admins).
func RegisterV1ActivitiesRoutes(engine *gin.Engine, h *ActivitiesHandler, rbac *RBAC) {
	proj := engine.Group("/api/v1/projects/:pid/activities")
	proj.Use(rbac.RequireAuth())
	{
		proj.GET("", h.ListProject)
		proj.GET("/export", h.ExportProject)
	}
	global := engine.Group("/api/v1/activities")
	global.Use(rbac.RequireAuth())
	{
		global.GET("", h.ListGlobal)
		global.GET("/export", h.ExportGlobal)
	}
}
