package api

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

// UsersHandler exposes CRUD for the users table. The routes carry
// authentication only; the operations decide (the server permission
// admin:users, and the permissions of the roles involved; #441).
type UsersHandler struct {
	deps operations.Deps
	ops  *operations.Service
}

func NewUsersHandler(db *storage.DB) *UsersHandler {
	deps := operations.Deps{DB: db}
	return &UsersHandler{deps: deps, ops: operations.New(deps)}
}

// WithUserChangeHook sets fn to run after a user's role or password
// changes or the user is deleted, before the response is written.
// Production wires it to TokenVerifier.InvalidateUser, which clears
// the user's cached tokens and re-checks their /notify sockets (#437,
// #439).
func (h *UsersHandler) WithUserChangeHook(fn func(userID string)) *UsersHandler {
	h.deps.Hooks.UserChanged = fn
	h.ops = operations.New(h.deps)
	return h
}

// WithPasswords sets the throttle for the password of the caller, the one that
// a change of it uses too, and what may take its place.
func (h *UsersHandler) WithPasswords(t operations.LoginThrottle, p *operations.Passkeys) *UsersHandler {
	h.deps.PasswordThrottle, h.deps.Passkeys = t, p
	h.ops = operations.New(h.deps)
	return h
}

type createUserRequest struct {
	Username string `json:"username" binding:"required" example:"alice"`
	Password string `json:"password" binding:"required" minLength:"8" example:"correct-horse-battery-staple"`
	Role     string `json:"role" binding:"required" example:"viewer"`
	// Projects are the user's roles in single projects. The user is
	// created with all of them or not at all.
	Projects []userProjectRole `json:"projects,omitempty"`
	proofBody
}

type userProjectRole struct {
	ProjectID string `json:"project_id" binding:"required"`
	Role      string `json:"role" binding:"required"`
	// EndsAt is when the access ends by itself. Without it, it has no end.
	EndsAt *time.Time `json:"ends_at,omitempty"`
	// HostTags let the user see only hosts that have all of these tags, each
	// "key" or "key=value". Without them, every host.
	HostTags []string `json:"host_tags,omitempty" example:"role=web"`
}

// userListing is a user in GET /users.
type userListing struct {
	userBody
	// Those the caller can see.
	Projects []userProject `json:"projects"`
	// OtherProjects counts the user's projects the caller cannot see.
	OtherProjects int `json:"other_projects"`
	// SecondFactor says whether signing in takes a code too.
	SecondFactor bool `json:"second_factor"`
	// Passkeys is how many the user has.
	Passkeys int `json:"passkeys"`
	// JoinedByLink is there for a user who joined with an invitation link.
	JoinedByLink *joinedByLink `json:"joined_by_link,omitempty"`
}

type joinedByLink struct {
	// MadeBy is empty when that user was deleted.
	MadeBy string `json:"made_by"`
}

type userProject struct {
	ID   string    `json:"id"`
	Name string    `json:"name"`
	Role user.Role `json:"role" swaggertype:"string"`
	// EndsAt is when the access ends by itself, if it does.
	EndsAt *time.Time `json:"ends_at,omitempty"`
	memberHosts
}

type updateUserRequest struct {
	Role     *string `json:"role,omitempty" example:"operator"`
	Password *string `json:"password,omitempty" minLength:"8"`
	// RemovePasskeys removes all passkeys of the user with the new password.
	RemovePasskeys bool `json:"remove_passkeys,omitempty"`
	proofBody
}

func toUserBody(u *user.User) userBody {
	return userBody{ID: u.ID, Username: u.Username, Role: u.Role}
}

// List handles GET /users.
//
// @Summary     List users
// @Description With their roles in the projects the caller can see; other_projects counts
// @Description the others. Needs admin:users.
// @ID          list_users
// @Tags        users
// @Produce     json
// @Success     200 {object} object{users=[]userListing}
// @Failure     403 {object} deniedJSON "missing admin:users"
// @Security    BearerAuth
// @Router      /api/v1/users [get]
func (h *UsersHandler) List(c *gin.Context) {
	res, err := h.ops.ListUsers.Do(c.Request.Context(), restCaller(c), &operations.ListUsersRequest{})
	if err != nil {
		writeError(c, err)
		return
	}
	out := make([]userListing, 0, len(res.Users))
	for _, u := range res.Users {
		row := userListing{userBody: toUserBody(u.User), Projects: make([]userProject, 0, len(u.Projects)), OtherProjects: u.OtherProjects, SecondFactor: u.SecondFactor, Passkeys: u.Passkeys}
		if u.ByLink {
			row.JoinedByLink = &joinedByLink{MadeBy: u.InvitedBy}
		}
		for _, p := range u.Projects {
			row.Projects = append(row.Projects, userProject{ID: p.ProjectID, Name: p.ProjectName, Role: p.Role, EndsAt: endsAt(p.EndsAt), memberHosts: hostsOfMember(p.Hosts)})
		}
		out = append(out, row)
	}
	c.JSON(http.StatusOK, gin.H{"users": out})
}

// Create handles POST /users.
//
// @Summary     Create a user
// @Description role is the role on the server. projects gives roles in projects in the same
// @Description step, and needs projects:settings in each. The caller must hold every
// @Description permission of the roles. A signed-in session answers confirmation_required without the
// @Description header X-Platypus-Confirmation: see confirm_identity. An administrator is only made in a
// @Description signed-in session, with account_password (and code). Needs admin:users.
// @ID          create_user
// @Tags        users
// @Accept      json
// @Produce     json
// @Param       body body createUserRequest true "The user"
// @Success     201 {object} userBody
// @Failure     400 {object} errorJSON "invalid body, role or password"
// @Failure     403 {object} deniedJSON "confirmation_required, session_required, or missing admin:users"
// @Failure     409 {object} errorJSON "the user name is taken"
// @Security    BearerAuth
// @Router      /api/v1/users [post]
func (h *UsersHandler) Create(c *gin.Context) {
	var req createUserRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeUnparsed(c, h.ops.CreateUser.Check(c.Request.Context(), restCaller(c), nil), "%s", err)
		return
	}
	res, err := h.ops.CreateUser.Do(c.Request.Context(), restCaller(c), &operations.CreateUserRequest{
		Username: req.Username, Password: req.Password, Role: req.Role, Projects: toProjectRoles(req.Projects), Proof: req.proof(),
	})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, toUserBody(res.User))
}

// Get handles GET /users/{id}.
//
// @Summary     Get a user
// @Description Needs admin:users.
// @ID          get_user
// @Tags        users
// @Produce     json
// @Param       id path string true "User ID"
// @Success     200 {object} userBody
// @Failure     403 {object} deniedJSON "missing admin:users"
// @Failure     404 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/users/{id} [get]
func (h *UsersHandler) Get(c *gin.Context) {
	res, err := h.ops.GetUser.Do(c.Request.Context(), restCaller(c), &operations.UserRequest{UserID: c.Param("id")})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, toUserBody(res.User))
}

// Update changes a user's role, password or both. A password reset
// revokes every session of the user; the change hook runs before the
// response is written, so the user's cached tokens are refused at once.
//
// @Summary     Change the role or password of a user
// @Description A new password signs the user out everywhere and revokes their tokens. The
// @Description caller must hold every permission of the roles involved. Needs
// @Description admin:users. A personal access token cannot change its owner. To make somebody
// @Description an administrator, or change the role or password of one, it takes a signed-in
// @Description session, with account_password (and code). So does remove_passkeys, which
// @Description goes with a new password for somebody else. For anybody else, a password or a wider
// @Description role answers confirmation_required to a signed-in session without the header
// @Description X-Platypus-Confirmation: see confirm_identity.
// @ID          update_user
// @Tags        users
// @Accept      json
// @Produce     json
// @Param       id path string true "User ID"
// @Param       body body updateUserRequest true "What changes"
// @Success     200 {object} userBody
// @Failure     400 {object} errorJSON "invalid body, role or password"
// @Failure     403 {object} deniedJSON "confirmation_required, session_required, or missing admin:users"
// @Failure     404 {object} errorJSON
// @Failure     409 {object} errorJSON "the user is the last global admin"
// @Security    BearerAuth
// @Router      /api/v1/users/{id} [patch]
func (h *UsersHandler) Update(c *gin.Context) {
	var req updateUserRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeUnparsed(c, h.ops.UpdateUser.Check(c.Request.Context(), restCaller(c), &operations.UpdateUserRequest{UserID: c.Param("id")}), "%s", err)
		return
	}
	res, err := h.ops.UpdateUser.Do(c.Request.Context(), restCaller(c), &operations.UpdateUserRequest{
		UserID: c.Param("id"), Role: req.Role, Password: req.Password, RemovePasskeys: req.RemovePasskeys, Proof: req.proof(),
	})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, toUserBody(res.User))
}

// Delete handles DELETE /users/{id}.
//
// @Summary     Delete a user
// @Description The caller must hold every permission of the roles the user has. Needs
// @Description admin:users. A personal access token cannot delete its owner. For an administrator
// @Description it takes a signed-in session, with account_password (and code).
// @Description All access of the user ends at once and for good. The name is free for
// @Description another user; the history shows it as "ada (deleted 1f3a9c2b)".
// @ID          delete_user
// @Tags        users
// @Accept      json
// @Produce     json
// @Param       id path string true "User ID"
// @Param       body body proofBody false "For an administrator"
// @Success     204
// @Failure     403 {object} deniedJSON "confirmation_required, session_required, or missing admin:users"
// @Failure     404 {object} errorJSON
// @Failure     409 {object} errorJSON "the user is the last global admin, or the last admin of a project"
// @Security    BearerAuth
// @Router      /api/v1/users/{id} [delete]
func (h *UsersHandler) Delete(c *gin.Context) {
	var body proofBody
	_ = c.ShouldBindJSON(&body) // empty for most
	if _, err := h.ops.DeleteUser.Do(c.Request.Context(), restCaller(c), &operations.DeleteUserRequest{UserID: c.Param("id"), Proof: body.proof()}); err != nil {
		writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// ListRoles handles GET /users/roles: the global roles, each with
// whether the caller may give it. admin:users.
//
// @Summary     List the roles a user can have on the server
// @Description assignable says whether the caller may give the role. Needs admin:users.
// @ID          list_global_roles
// @Tags        users
// @Produce     json
// @Success     200 {object} object{roles=[]roleChoice}
// @Failure     403 {object} deniedJSON "missing admin:users"
// @Security    BearerAuth
// @Router      /api/v1/users/roles [get]
func (h *UsersHandler) ListRoles(c *gin.Context) {
	res, err := h.ops.ListGlobalRoles.Do(c.Request.Context(), restCaller(c), &operations.ListUsersRequest{})
	writeRoleChoices(c, res, err)
}

// RegisterV1UsersRoutes mounts /api/v1/users and
// /api/v1/account-links. The routes carry
// authentication only.
func RegisterV1UsersRoutes(engine *gin.Engine, h *UsersHandler, rbac *RBAC) {
	g := engine.Group("/api/v1/users")
	g.Use(rbac.RequireAuth())
	{
		g.GET("", h.List)
		g.POST("", h.Create)
		g.GET("/roles", h.ListRoles)
		g.GET("/:id", h.Get)
		g.PATCH("/:id", h.Update)
		g.DELETE("/:id", h.Delete)
		g.POST("/:id/second-factor/remove", h.RemoveSecondFactor)
		g.POST("/:id/passkeys/remove", h.RemovePasskeys)
		g.POST("/:id/password-link", h.PasswordLink)
	}
	links := engine.Group("/api/v1/account-links")
	links.Use(rbac.RequireAuth())
	links.GET("", h.ListLinks)
	links.POST("", h.Invite)
	links.DELETE("/:id", h.DeleteLink)
}
