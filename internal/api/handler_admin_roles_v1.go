package api

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/accessdoc"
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

// WithPasswords sets the throttle for the password of the caller, the one that
// a change of it uses too, and what may take its place.
func (h *AdminRolesHandler) WithPasswords(t operations.LoginThrottle, p *operations.Passkeys) *AdminRolesHandler {
	h.deps.PasswordThrottle, h.deps.Passkeys = t, p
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
	// HostUser is the user of the hosts that people with the role work as;
	// absent for the agent's own, often root.
	HostUser string `json:"host_user,omitempty"`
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
		HostUser:    r.HostUser,
	}
}

// roleDetail is a role with its permissions, also as the document that PUT
// takes.
type roleDetail struct {
	roleDTO
	Document accessdoc.Document `json:"document" swaggertype:"object"`
}

// describeRole is the answer about one role. It sets its ETag.
func describeRole(c *gin.Context, r *storage.Role) roleDetail {
	doc := operations.RoleDocument(r)
	c.Header("ETag", doc.ETag())
	return roleDetail{roleDTO: toRoleDTO(r), Document: doc}
}

type createRoleRequest struct {
	Slug        string   `json:"slug" example:"deployer"`
	Name        string   `json:"name" example:"Deployer"`
	Description string   `json:"description,omitempty"`
	IsGlobal    bool     `json:"is_global,omitempty"`
	IsProject   bool     `json:"is_project,omitempty" example:"true"`
	Permissions []string `json:"permissions,omitempty" example:"hosts:read,files:write"`
	// HostUser is the user of the hosts that people with the role work as,
	// without it that of the agent; only for a role in projects. It needs
	// version 1 and kind role: a server before 2.2.0 then refuses it, where it
	// would leave a field out that it does not know.
	HostUser string `json:"host_user,omitempty"`
	// Version and Kind make the body a document.
	Version int    `json:"version,omitempty"`
	Kind    string `json:"kind,omitempty"`
}

// hostUserAsField is the answer to a host_user that is not in a document. An
// older server beside this one would leave it out, and the role would work with
// the rights of the agent; a document it refuses.
const hostUserAsField = "host_user is only taken in a document of kind role: send version 1 and kind role with it, and to change a role the whole document with PUT"

type updateRoleRequest struct {
	// Pointer-typed so a missing field stays unchanged. The
	// permissions slice is required if present (empty list = strip
	// everything, allowed for non-admin roles).
	Name        *string   `json:"name,omitempty" example:"Deployer"`
	Description *string   `json:"description,omitempty"`
	IsGlobal    *bool     `json:"is_global,omitempty"`
	IsProject   *bool     `json:"is_project,omitempty"`
	Permissions *[]string `json:"permissions,omitempty"`
	// HostUser is refused: hostUserAsField.
	HostUser *string `json:"host_user,omitempty" swaggerignore:"true"`
	proofBody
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
// @Description Its document is what a change starts from; the ETag says which state of it.
// @Description Needs admin:roles.
// @ID          get_role
// @Tags        roles
// @Produce     json
// @Param       slug path string true "Role slug" example(deployer)
// @Success     200 {object} roleDetail
// @Header      200 {string} ETag "for If-Match"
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
	c.JSON(http.StatusOK, describeRole(c, res.Role))
}

// CreateRole handles POST /admin/roles.
//
// @Summary     Create a role
// @Description The caller must hold every permission they put into it. The body can also be a
// @Description document of kind role: see /api/v1/access/schema.json. A mistake in it is
// @Description answered with problems. Needs admin:roles.
// @ID          create_role
// @Tags        roles
// @Accept      json
// @Produce     json
// @Param       body body createRoleRequest true "The role"
// @Success     201 {object} roleDetail
// @Failure     400 {object} problemsJSON "invalid body, unknown permission or problems in the document"
// @Failure     403 {object} deniedJSON "missing admin:roles"
// @Failure     409 {object} errorJSON "the slug is taken"
// @Security    BearerAuth
// @Router      /api/v1/admin/roles [post]
func (h *AdminRolesHandler) CreateRole(c *gin.Context) {
	var body createRoleRequest
	doc, err := readAccessBody(c, accessdoc.KindRole, &body)
	if err != nil {
		writeUnparsed(c, h.ops.CreateRole.Check(c.Request.Context(), restCaller(c), nil), "invalid body")
		return
	}
	if doc == nil && body.HostUser != "" {
		writeUnparsed(c, h.ops.CreateRole.Check(c.Request.Context(), restCaller(c), nil), "%s", hostUserAsField)
		return
	}
	req := &operations.CreateRoleRequest{
		Slug: body.Slug, Name: body.Name, Description: body.Description,
		IsGlobal: body.IsGlobal, IsProject: body.IsProject, Permissions: body.Permissions,
	}
	if doc != nil {
		req = operations.NewRoleFromDocument(doc)
		if doc.Err() != nil {
			writeProblems(c, h.ops.CreateRole.Check(c.Request.Context(), restCaller(c), nil), doc)
			return
		}
	}
	res, err := h.ops.CreateRole.Do(c.Request.Context(), restCaller(c), req)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, describeRole(c, res.Role))
}

// UpdateRole handles PATCH /admin/roles/{slug}.
//
// @Summary     Change a role
// @Description permissions, if given, replaces all of them. A built-in role keeps its
// @Description name and where it can be given. To add an admin permission to a role that
// @Description somebody has on the server, or take one out, it takes a signed-in session, with account_password
// @Description (and code). A permission more in another role answers confirmation_required to a signed-in
// @Description session without the header X-Platypus-Confirmation: see confirm_identity. Needs admin:roles.
// @ID          update_role
// @Tags        roles
// @Accept      json
// @Produce     json
// @Param       slug path string true "Role slug" example(deployer)
// @Param       body body updateRoleRequest true "What changes"
// @Success     200 {object} roleDetail
// @Failure     400 {object} errorJSON "invalid body, unknown permission or not allowed for a built-in role"
// @Failure     403 {object} deniedJSON "confirmation_required, session_required, or missing admin:roles"
// @Failure     404 {object} errorJSON
// @Failure     409 {object} errorJSON "a project would be left without an admin"
// @Security    BearerAuth
// @Router      /api/v1/admin/roles/{slug} [patch]
func (h *AdminRolesHandler) UpdateRole(c *gin.Context) {
	var req updateRoleRequest
	doc, err := readAccessBody(c, accessdoc.KindRole, &req)
	if err != nil || doc != nil || req.HostUser != nil {
		msg := "invalid body"
		if err == nil && doc == nil {
			msg = hostUserAsField
		} else if doc != nil { // read as fields, its limits would be ignored
			msg = "a document replaces the role: send it with PUT"
		}
		writeUnparsed(c, h.ops.UpdateRole.Check(c.Request.Context(), restCaller(c), &operations.UpdateRoleRequest{Slug: c.Param("slug")}), "%s", msg)
		return
	}
	res, err := h.ops.UpdateRole.Do(c.Request.Context(), restCaller(c), &operations.UpdateRoleRequest{
		Slug: c.Param("slug"), Name: req.Name, Description: req.Description,
		IsGlobal: req.IsGlobal, IsProject: req.IsProject, Permissions: req.Permissions, Proof: req.proof(),
	})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, describeRole(c, res.Role))
}

// ReplaceRole handles PUT /admin/roles/{slug}.
//
// @Summary     Replace a role
// @Description The body is a document of kind role (/api/v1/access/schema.json) with the slug
// @Description of this role. A built-in role keeps its name and where it can be given. Needs
// @Description admin:roles. To add an admin permission to a role that somebody has on the
// @Description server, or take one out, sign in and send {"document": the document, "account_password": …, "code": …}.
// @Description For a permission more in another role, or another host_user, a signed-in session sends the
// @Description header X-Platypus-Confirmation: see confirm_identity.
// @ID          replace_role
// @Tags        roles
// @Accept      json
// @Produce     json
// @Param       slug path string true "Role slug" example(deployer)
// @Param       If-Match header string false "ETag of the role the change was made from"
// @Param       body body object true "The document"
// @Success     200 {object} roleDetail
// @Header      200 {string} ETag "for If-Match"
// @Failure     400 {object} problemsJSON "problems in the document, or not allowed for a built-in role"
// @Failure     403 {object} deniedJSON "confirmation_required, session_required, missing admin:roles, or a permission the caller does not hold"
// @Failure     404 {object} errorJSON
// @Failure     409 {object} errorJSON "changed_meanwhile, or a project would be left without an admin"
// @Security    BearerAuth
// @x-example   {"version": 1, "kind": "role", "slug": "deployer", "name": "Deployer", "is_project": true, "permissions": ["hosts:read", "files:write"]}
// @Router      /api/v1/admin/roles/{slug} [put]
func (h *AdminRolesHandler) ReplaceRole(c *gin.Context) {
	slug := c.Param("slug")
	check := func() error {
		return h.ops.UpdateRole.Check(c.Request.Context(), restCaller(c), &operations.UpdateRoleRequest{Slug: slug})
	}
	body, err := c.GetRawData()
	if err != nil {
		writeUnparsed(c, check(), "invalid body")
		return
	}
	body, proof := unwrapDocument(body)
	doc := operations.ParseAccessDocument(body, accessdoc.KindRole)
	req := operations.EditRoleFromDocument(slug, doc)
	if doc.Err() != nil {
		writeProblems(c, check(), doc)
		return
	}
	req.IfMatch, req.Proof = ifMatch(c), proof
	res, err := h.ops.UpdateRole.Do(c.Request.Context(), restCaller(c), req)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, describeRole(c, res.Role))
}

// DeleteRole handles DELETE /admin/roles/{slug}.
//
// @Summary     Delete a role
// @Description Needs admin:roles.
// @ID          delete_role
// @Tags        roles
// @Produce     json
// @Param       slug path string true "Role slug" example(deployer)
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
		g.PUT("/roles/:slug", h.ReplaceRole)
		g.PATCH("/roles/:slug", h.UpdateRole)
		g.DELETE("/roles/:slug", h.DeleteRole)
	}
}
