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
	out := make([]userBody, 0, len(res.Users))
	for _, u := range res.Users {
		out = append(out, toUserBody(u))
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
	res, err := h.ops.CreateUser.Do(c.Request.Context(), restCaller(c), &operations.CreateUserRequest{
		Username: req.Username, Password: req.Password, Role: req.Role,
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

// RegisterV1UsersRoutes mounts /api/v1/users. The routes carry
// authentication only.
func RegisterV1UsersRoutes(engine *gin.Engine, h *UsersHandler, rbac *RBAC) {
	g := engine.Group("/api/v1/users")
	g.Use(rbac.RequireAuth())
	{
		g.GET("", h.List)
		g.POST("", h.Create)
		g.GET("/:id", h.Get)
		g.PATCH("/:id", h.Update)
		g.DELETE("/:id", h.Delete)
	}
}
