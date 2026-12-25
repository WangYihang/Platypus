package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/settings"
)

type directPolicyHandler struct{ ops *operations.Service }

type directPolicyRequest struct {
	Enabled *bool `json:"enabled"`
}

// get handles GET /projects/:pid/direct_policy.
//
// @Summary     Whether files of a project go directly between hosts and computers
// @Description Needs projects:read. It works only while the server's switch is on too.
// @ID          get_direct_policy
// @Tags        projects
// @Produce     json
// @Param       pid path string true "Project id"
// @Success     200 {object} operations.DirectPolicy
// @Failure     404 {object} errorJSON "no such project"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/direct_policy [get]
func (h *directPolicyHandler) get(c *gin.Context) {
	res, err := h.ops.GetDirectPolicy.Do(c.Request.Context(), restCaller(c), &operations.ProjectRequest{Project: c.Param("pid")})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

// set handles PUT /projects/:pid/direct_policy.
//
// @Summary     Let files of a project go directly between hosts and computers
// @Description Switched off, copies go on through the server. Needs projects:settings.
// @ID          set_direct_policy
// @Tags        projects
// @Accept      json
// @Produce     json
// @Param       pid  path string              true "Project id"
// @Param       body body directPolicyRequest true "The switch"
// @Success     200 {object} operations.DirectPolicy
// @Failure     400 {object} errorJSON "no switch in the body"
// @Failure     403 {object} deniedJSON "missing projects:settings"
// @Failure     404 {object} errorJSON "no such project"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/direct_policy [put]
func (h *directPolicyHandler) set(c *gin.Context) {
	req := directPolicyRequest{}
	op := &operations.SetDirectPolicyRequest{Project: c.Param("pid")}
	if err := c.ShouldBindJSON(&req); err != nil {
		writeUnparsed(c, h.ops.SetDirectPolicy.Check(c.Request.Context(), restCaller(c), op), "%s", err)
		return
	}
	op.Enabled = req.Enabled
	res, err := h.ops.SetDirectPolicy.Do(c.Request.Context(), restCaller(c), op)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

// RegisterV1DirectPolicyRoutes mounts the project's switch for direct
// connections (#646).
func RegisterV1DirectPolicyRoutes(engine *gin.Engine, rbac *RBAC, reg *settings.Registry) {
	deps := rbac.deps(nil)
	deps.Settings = reg
	h := &directPolicyHandler{ops: operations.New(deps)}
	grp := engine.Group("/api/v1/projects/:pid", rbac.RequireAuth())
	grp.GET("/direct_policy", h.get)
	grp.PUT("/direct_policy", h.set)
}
