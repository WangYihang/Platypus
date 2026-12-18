package api

import (
	"errors"
	"net/http"
	"regexp"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/WangYihang/Platypus/internal/logfwd"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

// ProjectsHandler serves /projects and /projects/:pid/members routes.
// Handlers assume the routing layer has already applied the right auth
// gate via RBAC middleware (RequireAuth + either RequireGlobalRole or
// RequireProjectRole depending on the route).
type ProjectsHandler struct {
	db  *storage.DB
	ops *operations.Service
	// onLogForwardLevel, when set, is told about every change of a
	// project's log forwarding level so connected agents get it.
	onLogForwardLevel func(projectID string, level logfwd.Level)
}

// WithLogForwardNotifier makes level changes reach connected agents
// (logingest.Hub.SetProjectLevel in production).
func (h *ProjectsHandler) WithLogForwardNotifier(fn func(projectID string, level logfwd.Level)) *ProjectsHandler {
	h.onLogForwardLevel = fn
	return h
}

func NewProjectsHandler(db *storage.DB) *ProjectsHandler {
	return &ProjectsHandler{db: db, ops: operations.New(operations.Deps{DB: db})}
}

// slugPattern matches "prod", "staging-eu", "red_team_2026". Rejects slashes,
// colons, and whitespace so the value is safe to splice into routes and
// logs directly.
var slugPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,62}$`)

type createProjectRequest struct {
	Name string `json:"name" binding:"required"`
	Slug string `json:"slug" binding:"required"`
}

type addMemberRequest struct {
	UserID string `json:"user_id" binding:"required"`
	Role   string `json:"role" binding:"required"`
}

type projectResponse struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Slug      string    `json:"slug"`
	CreatedAt time.Time `json:"created_at"`
	CreatedBy string    `json:"created_by"`
	// AISummariesEnabled mirrors the per-project opt-in for sending
	// finished terminal recordings to an LLM for a one-line summary.
	// Always present (not omitempty) so the settings UI can render the
	// toggle's real state rather than inferring off from a missing key.
	AISummariesEnabled bool `json:"ai_summaries_enabled"`
	// LogForwardLevel is the minimum level of agent and plugin log
	// lines the project's agents forward: off, error, warn, info or
	// debug.
	LogForwardLevel string `json:"log_forward_level"`
}

type memberResponse struct {
	UserID   string    `json:"user_id"`
	Username string    `json:"username"`
	Role     user.Role `json:"role"`
}

func toProjectResponse(p *storage.Project) projectResponse {
	return projectResponse{
		ID:                 p.ID,
		Name:               p.Name,
		Slug:               p.Slug,
		CreatedAt:          p.CreatedAt,
		CreatedBy:          p.CreatedBy,
		AISummariesEnabled: p.AISummariesEnabled,
		LogForwardLevel:    p.LogForwardLevel,
	}
}

// Create handles POST /projects. Requires RoleAdmin globally.
func (h *ProjectsHandler) Create(c *gin.Context) {
	var req createProjectRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if !slugPattern.MatchString(req.Slug) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "slug must match " + slugPattern.String()})
		return
	}

	claims, _ := ClaimsFromContext(c)
	p := &storage.Project{
		ID:        uuid.NewString(),
		Name:      req.Name,
		Slug:      req.Slug,
		CreatedAt: time.Now().UTC(),
		CreatedBy: claims.UserID,
	}
	if err := h.db.Projects().Create(c.Request.Context(), p); err != nil {
		if isUniqueViolation(err) {
			c.JSON(http.StatusConflict, gin.H{"error": "slug already in use"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "create project"})
		return
	}
	RecordActivity(c, ActivityInput{
		ProjectID:   &p.ID,
		Category:    storage.CategoryProject,
		Action:      "project.create",
		TargetType:  "project",
		TargetID:    p.ID,
		TargetLabel: p.Slug,
		Meta:        map[string]any{"name": p.Name, "slug": p.Slug},
	})
	c.JSON(http.StatusCreated, toProjectResponse(p))
}

// List handles GET /projects and returns projects visible to the caller:
// global admins see everything; everyone else sees only projects they
// hold a project_members row in.
func (h *ProjectsHandler) List(c *gin.Context) {
	caller := restCaller(c)
	if caller == nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "no claims"})
		return
	}
	res, err := h.ops.ListProjects.Do(c.Request.Context(), caller, &operations.ListProjectsRequest{})
	if err != nil {
		writeOpJSONError(c, err)
		return
	}
	out := make([]projectResponse, 0, len(res.Projects))
	for _, p := range res.Projects {
		out = append(out, toProjectResponse(p.Row))
	}
	c.JSON(http.StatusOK, gin.H{"projects": out})
}

// Get handles GET /projects/:pid. Gated by RequireProjectRole(viewer) so
// the reply is only sent to members (or global admins).
func (h *ProjectsHandler) Get(c *gin.Context) {
	p, err := h.db.Projects().GetByID(c.Request.Context(), c.Param("pid"))
	if errors.Is(err, storage.ErrNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"error": "project not found"})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "lookup project"})
		return
	}
	c.JSON(http.StatusOK, toProjectResponse(p))
}

// Delete handles DELETE /projects/:pid. Global-admin only.
func (h *ProjectsHandler) Delete(c *gin.Context) {
	pid := c.Param("pid")
	err := h.db.Projects().Delete(c.Request.Context(), pid)
	if errors.Is(err, storage.ErrNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"error": "project not found"})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "delete project"})
		return
	}
	RecordActivity(c, ActivityInput{
		ProjectID:   &pid,
		Category:    storage.CategoryProject,
		Action:      "project.delete",
		TargetType:  "project",
		TargetID:    pid,
		TargetLabel: pid,
	})
	c.Status(http.StatusNoContent)
}

// updateProjectRequest is the body for PATCH /projects/:pid. Pointer
// fields so "absent" and "explicitly false" stay distinguishable — a
// PATCH that omits the key must not silently turn the opt-in off.
type updateProjectRequest struct {
	AISummariesEnabled *bool   `json:"ai_summaries_enabled"`
	LogForwardLevel    *string `json:"log_forward_level"`
}

// Update handles PATCH /projects/:pid: the AI-summary opt-in and the
// agent log forwarding level. Gated at the project-admin level rather
// than viewer: enabling summaries sends terminal output to a third
// party, and the forwarding level decides what host logs leave the
// hosts, which are not read-only decisions.
func (h *ProjectsHandler) Update(c *gin.Context) {
	var req updateProjectRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid body"})
		return
	}
	if req.AISummariesEnabled == nil && req.LogForwardLevel == nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "no updatable fields in body"})
		return
	}
	var level logfwd.Level
	if req.LogForwardLevel != nil {
		var err error
		if level, err = logfwd.ParseLevel(*req.LogForwardLevel); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
	}

	pid := c.Param("pid")
	if req.AISummariesEnabled != nil && !h.setAISummaries(c, pid, *req.AISummariesEnabled) {
		return
	}
	if req.LogForwardLevel != nil && !h.setLogForwardLevel(c, pid, level) {
		return
	}

	p, err := h.db.Projects().GetByID(c.Request.Context(), pid)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "reload project"})
		return
	}
	c.JSON(http.StatusOK, toProjectResponse(p))
}

// projectUpdated reports whether a project update succeeded (err is
// nil); otherwise it answers the request with the error.
func projectUpdated(c *gin.Context, err error) bool {
	if errors.Is(err, storage.ErrNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"error": "project not found"})
		return false
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "update project"})
		return false
	}
	return true
}

func (h *ProjectsHandler) setAISummaries(c *gin.Context, pid string, enabled bool) bool {
	err := h.db.Projects().SetAISummariesEnabled(c.Request.Context(), pid, enabled)
	if !projectUpdated(c, err) {
		return false
	}
	action := "project.ai_summaries.disable"
	if enabled {
		action = "project.ai_summaries.enable"
	}
	recordProjectChange(c, pid, action, nil)
	return true
}

func (h *ProjectsHandler) setLogForwardLevel(c *gin.Context, pid string, level logfwd.Level) bool {
	err := h.db.Projects().SetLogForwardLevel(c.Request.Context(), pid, string(level))
	if !projectUpdated(c, err) {
		return false
	}
	recordProjectChange(c, pid, "project.log_forward_level.set", map[string]any{"level": string(level)})
	if h.onLogForwardLevel != nil {
		h.onLogForwardLevel(pid, level)
	}
	return true
}

func recordProjectChange(c *gin.Context, pid, action string, meta map[string]any) {
	RecordActivity(c, ActivityInput{
		ProjectID:   &pid,
		Category:    storage.CategoryProject,
		Action:      action,
		TargetType:  "project",
		TargetID:    pid,
		TargetLabel: pid,
		Meta:        meta,
	})
}

// AddMember handles POST /projects/:pid/members. Gated by
// RequireProjectRole(admin) — project-admins can add/update members
// without being global admins.
func (h *ProjectsHandler) AddMember(c *gin.Context) {
	var req addMemberRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	role, err := user.ParseRole(req.Role)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	pid := c.Param("pid")
	if err := h.db.Projects().AddMember(c.Request.Context(), pid, req.UserID, role); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "add member"})
		return
	}
	RecordActivity(c, ActivityInput{
		ProjectID:   &pid,
		Category:    storage.CategoryProject,
		Action:      "project.member_add",
		TargetType:  "user",
		TargetID:    req.UserID,
		TargetLabel: req.UserID,
		Meta:        map[string]any{"role": string(role)},
	})
	c.Status(http.StatusNoContent)
}

func (h *ProjectsHandler) RemoveMember(c *gin.Context) {
	pid := c.Param("pid")
	uid := c.Param("uid")
	err := h.db.Projects().RemoveMember(c.Request.Context(), pid, uid)
	if errors.Is(err, storage.ErrNotFound) {
		c.Status(http.StatusNotFound)
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "remove member"})
		return
	}
	RecordActivity(c, ActivityInput{
		ProjectID:   &pid,
		Category:    storage.CategoryProject,
		Action:      "project.member_remove",
		TargetType:  "user",
		TargetID:    uid,
		TargetLabel: uid,
	})
	c.Status(http.StatusNoContent)
}

func (h *ProjectsHandler) ListMembers(c *gin.Context) {
	members, err := h.db.Projects().ListMembers(c.Request.Context(), c.Param("pid"))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "list members"})
		return
	}
	out := make([]memberResponse, 0, len(members))
	for _, m := range members {
		out = append(out, memberResponse{
			UserID:   m.UserID,
			Username: m.Username,
			Role:     m.Role,
		})
	}
	c.JSON(http.StatusOK, gin.H{"members": out})
}

// RegisterV1ProjectsRoutes mounts the /projects surface. The auth model
// varies per route, so the middleware chain is expressed here rather than
// on a single shared group.
func RegisterV1ProjectsRoutes(engine *gin.Engine, h *ProjectsHandler, rbac *RBAC) {
	// Authenticated routes: list + create.
	engine.GET("/api/v1/projects",
		rbac.RequireAuth(),
		h.List,
	)
	engine.POST("/api/v1/projects",
		rbac.RequireAuth(),
		rbac.RequireGlobalRole(user.RoleAdmin),
		h.Create,
	)

	// Per-project routes: viewer for reads, admin for member management.
	engine.GET("/api/v1/projects/:pid",
		rbac.RequireAuth(),
		rbac.RequireProjectRole("pid", user.RoleViewer),
		h.Get,
	)
	engine.DELETE("/api/v1/projects/:pid",
		rbac.RequireAuth(),
		rbac.RequireGlobalRole(user.RoleAdmin),
		h.Delete,
	)
	engine.PATCH("/api/v1/projects/:pid",
		rbac.RequireAuth(),
		rbac.RequireProjectRole("pid", user.RoleAdmin),
		h.Update,
	)
	engine.GET("/api/v1/projects/:pid/members",
		rbac.RequireAuth(),
		rbac.RequireProjectRole("pid", user.RoleViewer),
		h.ListMembers,
	)
	engine.POST("/api/v1/projects/:pid/members",
		rbac.RequireAuth(),
		rbac.RequireProjectRole("pid", user.RoleAdmin),
		h.AddMember,
	)
	engine.DELETE("/api/v1/projects/:pid/members/:uid",
		rbac.RequireAuth(),
		rbac.RequireProjectRole("pid", user.RoleAdmin),
		h.RemoveMember,
	)
}
