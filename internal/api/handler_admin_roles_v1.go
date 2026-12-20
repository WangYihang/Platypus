package api

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/storage"
)

// AdminRolesHandler exposes the read-only permission catalogue and the
// CRUD surface for roles. The routes carry authentication only; the
// operations decide (the server permission admin:roles, and the
// permissions of the roles involved; #441).
type AdminRolesHandler struct {
	deps operations.Deps
	ops  *operations.Service
}

func NewAdminRolesHandler(db *storage.DB) *AdminRolesHandler {
	deps := operations.Deps{DB: db}
	return &AdminRolesHandler{deps: deps, ops: operations.New(deps)}
}

// WithRoleChangeHook sets fn to run after a role's permissions are
// edited, before the response is written. Production wires it to
// TokenVerifier.InvalidateRole so cached tokens of the role's holders
// pick up the new permission set at once (#439).
func (h *AdminRolesHandler) WithRoleChangeHook(fn func(slug string)) *AdminRolesHandler {
	h.deps.Hooks.RoleChanged = fn
	h.ops = operations.New(h.deps)
	return h
}

// --- Wire shapes ----------------------------------------------------------

type permissionDTO struct {
	Slug        string `json:"slug"`
	Resource    string `json:"resource"`
	Description string `json:"description"`
}

type roleDTO struct {
	Slug        string    `json:"slug"`
	Name        string    `json:"name"`
	Description string    `json:"description,omitempty"`
	IsBuiltin   bool      `json:"is_builtin"`
	IsGlobal    bool      `json:"is_global"`
	IsProject   bool      `json:"is_project"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
	Permissions []string  `json:"permissions,omitempty"`
}

func toRoleDTO(r *storage.Role) roleDTO {
	return roleDTO{
		Slug:        r.Slug,
		Name:        r.Name,
		Description: r.Description,
		IsBuiltin:   r.IsBuiltin,
		IsGlobal:    r.IsGlobal,
		IsProject:   r.IsProject,
		CreatedAt:   r.CreatedAt,
		UpdatedAt:   r.UpdatedAt,
		Permissions: r.Permissions,
	}
}

type createRoleRequest struct {
	Slug        string   `json:"slug"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	IsGlobal    bool     `json:"is_global"`
	IsProject   bool     `json:"is_project"`
	Permissions []string `json:"permissions"`
}

type updateRoleRequest struct {
	// Pointer-typed so a missing field stays unchanged. The
	// permissions slice is required if present (empty list = strip
	// everything, allowed for non-admin roles).
	Name        *string   `json:"name,omitempty"`
	Description *string   `json:"description,omitempty"`
	IsGlobal    *bool     `json:"is_global,omitempty"`
	IsProject   *bool     `json:"is_project,omitempty"`
	Permissions *[]string `json:"permissions,omitempty"`
}

// --- Permissions ----------------------------------------------------------

// ListPermissions handles GET /api/v1/admin/permissions. Returns the
// canonical catalogue ordered by (resource, slug) so the UI can group
// without an in-app sort.
func (h *AdminRolesHandler) ListPermissions(c *gin.Context) {
	res, err := h.ops.ListPermissions.Do(c.Request.Context(), restCaller(c), &operations.ListPermissionsRequest{})
	if err != nil {
		writeOpJSONError(c, err)
		return
	}
	out := make([]permissionDTO, 0, len(res.Permissions))
	for _, p := range res.Permissions {
		out = append(out, permissionDTO{
			Slug: p.Slug, Resource: p.Resource, Description: p.Description,
		})
	}
	c.JSON(http.StatusOK, gin.H{"permissions": out})
}

// --- Roles ----------------------------------------------------------------

// boolQuery reads "true" / "false" from the query; anything else is
// no filter.
func boolQuery(c *gin.Context, key string) *bool {
	switch c.Query(key) {
	case "true":
		t := true
		return &t
	case "false":
		f := false
		return &f
	}
	return nil
}

func (h *AdminRolesHandler) ListRoles(c *gin.Context) {
	f := storage.RoleFilter{IsGlobal: boolQuery(c, "is_global"), IsProject: boolQuery(c, "is_project")}
	res, err := h.ops.ListRoles.Do(c.Request.Context(), restCaller(c), &operations.ListRolesRequest{Filter: f})
	if err != nil {
		writeOpJSONError(c, err)
		return
	}
	out := make([]roleDTO, 0, len(res.Roles))
	for _, r := range res.Roles {
		out = append(out, toRoleDTO(r))
	}
	c.JSON(http.StatusOK, gin.H{"roles": out})
}

func (h *AdminRolesHandler) GetRole(c *gin.Context) {
	res, err := h.ops.GetRole.Do(c.Request.Context(), restCaller(c), &operations.RoleRequest{Slug: c.Param("slug")})
	if err != nil {
		writeOpJSONError(c, err)
		return
	}
	c.JSON(http.StatusOK, toRoleDTO(res.Role))
}

func (h *AdminRolesHandler) CreateRole(c *gin.Context) {
	var req createRoleRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeUnparsed(c, h.ops.CreateRole.Check(c.Request.Context(), restCaller(c), nil),
			http.StatusBadRequest, gin.H{"error": "invalid body"})
		return
	}
	res, err := h.ops.CreateRole.Do(c.Request.Context(), restCaller(c), &operations.CreateRoleRequest{
		Slug: req.Slug, Name: req.Name, Description: req.Description,
		IsGlobal: req.IsGlobal, IsProject: req.IsProject, Permissions: req.Permissions,
	})
	if err != nil {
		writeOpJSONError(c, err)
		return
	}
	c.JSON(http.StatusCreated, toRoleDTO(res.Role))
}

func (h *AdminRolesHandler) UpdateRole(c *gin.Context) {
	var req updateRoleRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeUnparsed(c, h.ops.UpdateRole.Check(c.Request.Context(), restCaller(c), &operations.UpdateRoleRequest{Slug: c.Param("slug")}),
			http.StatusBadRequest, gin.H{"error": "invalid body"})
		return
	}
	res, err := h.ops.UpdateRole.Do(c.Request.Context(), restCaller(c), &operations.UpdateRoleRequest{
		Slug: c.Param("slug"), Name: req.Name, Description: req.Description,
		IsGlobal: req.IsGlobal, IsProject: req.IsProject, Permissions: req.Permissions,
	})
	if err != nil {
		writeOpJSONError(c, err)
		return
	}
	c.JSON(http.StatusOK, toRoleDTO(res.Role))
}

func (h *AdminRolesHandler) DeleteRole(c *gin.Context) {
	if _, err := h.ops.DeleteRole.Do(c.Request.Context(), restCaller(c), &operations.DeleteRoleRequest{Slug: c.Param("slug")}); err != nil {
		writeOpJSONError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// RegisterV1AdminRolesRoutes mounts the admin RBAC surface. The routes
// carry authentication only; managing roles needs admin:roles.
func RegisterV1AdminRolesRoutes(engine *gin.Engine, h *AdminRolesHandler, rbac *RBAC) {
	g := engine.Group("/api/v1/admin")
	g.Use(rbac.RequireAuth())
	{
		g.GET("/permissions", h.ListPermissions)
		g.GET("/roles", h.ListRoles)
		g.POST("/roles", h.CreateRole)
		g.GET("/roles/:slug", h.GetRole)
		g.PATCH("/roles/:slug", h.UpdateRole)
		g.DELETE("/roles/:slug", h.DeleteRole)
	}
}
