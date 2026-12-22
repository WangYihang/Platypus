package api

import (
	"net/http"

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

type createUserRequest struct {
	Username string `json:"username" binding:"required"`
	Password string `json:"password" binding:"required"`
	Role     string `json:"role" binding:"required"`
	// Projects are the user's roles in single projects. The user is
	// created with all of them or not at all.
	Projects []userProjectRole `json:"projects"`
}

type userProjectRole struct {
	ProjectID string `json:"project_id" binding:"required"`
	Role      string `json:"role" binding:"required"`
}

// userListing is a user in GET /users.
type userListing struct {
	userBody
	Projects []userProject `json:"projects"`
	// OtherProjects counts the user's projects the caller cannot see.
	OtherProjects int `json:"other_projects"`
}

type userProject struct {
	ID   string    `json:"id"`
	Name string    `json:"name"`
	Role user.Role `json:"role"`
}

type updateUserRequest struct {
	Role     *string `json:"role,omitempty"`
	Password *string `json:"password,omitempty"`
}

func toUserBody(u *user.User) userBody {
	return userBody{ID: u.ID, Username: u.Username, Role: u.Role}
}

func (h *UsersHandler) List(c *gin.Context) {
	res, err := h.ops.ListUsers.Do(c.Request.Context(), restCaller(c), &operations.ListUsersRequest{})
	if err != nil {
		writeOpJSONError(c, err)
		return
	}
	out := make([]userListing, 0, len(res.Users))
	for _, u := range res.Users {
		row := userListing{userBody: toUserBody(u.User), Projects: make([]userProject, 0, len(u.Projects)), OtherProjects: u.OtherProjects}
		for _, p := range u.Projects {
			row.Projects = append(row.Projects, userProject{ID: p.ProjectID, Name: p.ProjectName, Role: p.Role})
		}
		out = append(out, row)
	}
	c.JSON(http.StatusOK, gin.H{"users": out})
}

func (h *UsersHandler) Create(c *gin.Context) {
	var req createUserRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeUnparsed(c, h.ops.CreateUser.Check(c.Request.Context(), restCaller(c), nil),
			http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	projects := make([]operations.ProjectRole, 0, len(req.Projects))
	for _, p := range req.Projects {
		projects = append(projects, operations.ProjectRole{Project: p.ProjectID, Role: p.Role})
	}
	res, err := h.ops.CreateUser.Do(c.Request.Context(), restCaller(c), &operations.CreateUserRequest{
		Username: req.Username, Password: req.Password, Role: req.Role, Projects: projects,
	})
	if err != nil {
		writeOpJSONError(c, err)
		return
	}
	c.JSON(http.StatusCreated, toUserBody(res.User))
}

func (h *UsersHandler) Get(c *gin.Context) {
	res, err := h.ops.GetUser.Do(c.Request.Context(), restCaller(c), &operations.UserRequest{UserID: c.Param("id")})
	if err != nil {
		writeOpJSONError(c, err)
		return
	}
	c.JSON(http.StatusOK, toUserBody(res.User))
}

// Update changes a user's role, password or both. A password reset
// revokes every session of the user; the change hook runs before the
// response is written, so the user's cached tokens are refused at once
// (#439).
func (h *UsersHandler) Update(c *gin.Context) {
	var req updateUserRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeUnparsed(c, h.ops.UpdateUser.Check(c.Request.Context(), restCaller(c), &operations.UpdateUserRequest{UserID: c.Param("id")}),
			http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	res, err := h.ops.UpdateUser.Do(c.Request.Context(), restCaller(c), &operations.UpdateUserRequest{
		UserID: c.Param("id"), Role: req.Role, Password: req.Password,
	})
	if err != nil {
		writeOpJSONError(c, err)
		return
	}
	c.JSON(http.StatusOK, toUserBody(res.User))
}

func (h *UsersHandler) Delete(c *gin.Context) {
	if _, err := h.ops.DeleteUser.Do(c.Request.Context(), restCaller(c), &operations.DeleteUserRequest{UserID: c.Param("id")}); err != nil {
		writeOpJSONError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// ListRoles handles GET /users/roles: the global roles, each with
// whether the caller may give it. admin:users.
func (h *UsersHandler) ListRoles(c *gin.Context) {
	res, err := h.ops.ListGlobalRoles.Do(c.Request.Context(), restCaller(c), &operations.ListUsersRequest{})
	writeRoleChoices(c, res, err)
}

// RegisterV1UsersRoutes mounts /api/v1/users. The routes carry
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
	}
}
