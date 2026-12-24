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
// pick up the new permission set at once.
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
	Description string   `json:"description,omitempty"`
	IsGlobal    bool     `json:"is_global,omitempty"`
	IsProject   bool     `json:"is_project,omitempty"`
	Permissions []string `json:"permissions,omitempty"`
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
//
// @Summary     List all permissions
// @Description Every permission a role can have. Needs admin:roles.
// @ID          list_permissions
// @Tags        roles
// @Produce     json
// @Success     200 {object} object{permissions=[]permissionDTO}
// @Failure     403 {object} deniedJSON "missing admin:roles"
// @Security    BearerAuth
// @Router      /api/v1/admin/permissions [get]
func (h *AdminRolesHandler) ListPermissions(c *gin.Context) {
	res, err := h.ops.ListPermissions.Do(c.Request.Context(), restCaller(c), &operations.ListPermissionsRequest{})
	if err != nil {
		writeError(c, err)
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

// ListRoles handles GET /admin/roles.
//
// @Summary     List roles
// @Description Without their permissions; get one role for those. Needs admin:roles.
// @ID          list_roles
// @Tags        roles
// @Produce     json
// @Param       is_global query bool false "Only roles that can (true) or cannot (false) be given on the server"
// @Param       is_project query bool false "Only roles that can (true) or cannot (false) be given in a project"
// @Success     200 {object} object{roles=[]roleDTO}
// @Failure     403 {object} deniedJSON "missing admin:roles"
// @Security    BearerAuth
// @Router      /api/v1/admin/roles [get]
func (h *AdminRolesHandler) ListRoles(c *gin.Context) {
	f := storage.RoleFilter{IsGlobal: boolQuery(c, "is_global"), IsProject: boolQuery(c, "is_project")}
	res, err := h.ops.ListRoles.Do(c.Request.Context(), restCaller(c), &operations.ListRolesRequest{Filter: f})
	if err != nil {
		writeError(c, err)
		return
	}
	out := make([]roleDTO, 0, len(res.Roles))
	for _, r := range res.Roles {
		out = append(out, toRoleDTO(r))
	}
	c.JSON(http.StatusOK, gin.H{"roles": out})
}

// GetRole handles GET /admin/roles/{slug}.
//
// @Summary     Get a role with its permissions
// @Description Needs admin:roles.
// @ID          get_role
// @Tags        roles
// @Produce     json
// @Param       slug path string true "Role slug"
// @Success     200 {object} roleDTO
// @Failure     403 {object} deniedJSON "missing admin:roles"
// @Failure     404 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/admin/roles/{slug} [get]
func (h *AdminRolesHandler) GetRole(c *gin.Context) {
	res, err := h.ops.GetRole.Do(c.Request.Context(), restCaller(c), &operations.RoleRequest{Slug: c.Param("slug")})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, toRoleDTO(res.Role))
}

// CreateRole handles POST /admin/roles.
//
// @Summary     Create a role
// @Description The caller must hold every permission they put into it. Needs admin:roles.
// @ID          create_role
// @Tags        roles
// @Accept      json
// @Produce     json
// @Param       body body createRoleRequest true "The role"
// @Success     201 {object} roleDTO
// @Failure     400 {object} errorJSON "invalid body or unknown permission"
// @Failure     403 {object} deniedJSON "missing admin:roles"
// @Failure     409 {object} errorJSON "the slug is taken"
// @Security    BearerAuth
// @Router      /api/v1/admin/roles [post]
func (h *AdminRolesHandler) CreateRole(c *gin.Context) {
	var req createRoleRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeUnparsed(c, h.ops.CreateRole.Check(c.Request.Context(), restCaller(c), nil), "invalid body")
		return
	}
	res, err := h.ops.CreateRole.Do(c.Request.Context(), restCaller(c), &operations.CreateRoleRequest{
		Slug: req.Slug, Name: req.Name, Description: req.Description,
		IsGlobal: req.IsGlobal, IsProject: req.IsProject, Permissions: req.Permissions,
	})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, toRoleDTO(res.Role))
}

// UpdateRole handles PATCH /admin/roles/{slug}.
//
// @Summary     Change a role
// @Description permissions, if given, replaces all of them. A built-in role keeps its
// @Description name and where it can be given. Needs admin:roles.
// @ID          update_role
// @Tags        roles
// @Accept      json
// @Produce     json
// @Param       slug path string true "Role slug"
// @Param       body body updateRoleRequest true "What changes"
// @Success     200 {object} roleDTO
// @Failure     400 {object} errorJSON "invalid body, unknown permission or not allowed for a built-in role"
// @Failure     403 {object} deniedJSON "missing admin:roles"
// @Failure     404 {object} errorJSON
// @Failure     409 {object} errorJSON "a project would be left without an admin"
// @Security    BearerAuth
// @Router      /api/v1/admin/roles/{slug} [patch]
func (h *AdminRolesHandler) UpdateRole(c *gin.Context) {
	var req updateRoleRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeUnparsed(c, h.ops.UpdateRole.Check(c.Request.Context(), restCaller(c), &operations.UpdateRoleRequest{Slug: c.Param("slug")}), "invalid body")
		return
	}
	res, err := h.ops.UpdateRole.Do(c.Request.Context(), restCaller(c), &operations.UpdateRoleRequest{
		Slug: c.Param("slug"), Name: req.Name, Description: req.Description,
		IsGlobal: req.IsGlobal, IsProject: req.IsProject, Permissions: req.Permissions,
	})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, toRoleDTO(res.Role))
}

// DeleteRole handles DELETE /admin/roles/{slug}.
//
// @Summary     Delete a role
// @Description Needs admin:roles.
// @ID          delete_role
// @Tags        roles
// @Produce     json
// @Param       slug path string true "Role slug"
// @Success     204
// @Failure     403 {object} deniedJSON "missing admin:roles"
// @Failure     404 {object} errorJSON
// @Failure     409 {object} errorJSON "a built-in role, or one that somebody still has"
// @Security    BearerAuth
// @Router      /api/v1/admin/roles/{slug} [delete]
func (h *AdminRolesHandler) DeleteRole(c *gin.Context) {
	if _, err := h.ops.DeleteRole.Do(c.Request.Context(), restCaller(c), &operations.DeleteRoleRequest{Slug: c.Param("slug")}); err != nil {
		writeError(c, err)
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
