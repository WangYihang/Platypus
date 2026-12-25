package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/operations"
)

// DisplayHandler serves the big screen of a project (docs/design/wall-display.md).
type DisplayHandler struct{ ops *operations.Service }

// NewDisplayHandler wires the handler.
func NewDisplayHandler(rbac *RBAC) *DisplayHandler {
	return &DisplayHandler{ops: operations.New(rbac.deps(nil))}
}

// RegisterV1DisplayRoutes mounts the big screen.
func RegisterV1DisplayRoutes(engine *gin.Engine, h *DisplayHandler, rbac *RBAC) {
	engine.GET("/api/v1/projects/:pid/display", rbac.RequireAuth(), h.OfProject)
}

// OfProject handles GET /projects/:pid/display.
//
// @Summary     Read what a big screen shows of a project
// @Description Its hosts by place, the open alerts and what the hosts use, in one small answer:
// @Description no addresses, no titles of alerts and no people. It counts the hosts and alerts
// @Description that the caller may see, and is up to 10 seconds old. Needs hosts:read.
// @ID          project_display
// @Tags        projects
// @Produce     json
// @Param       pid path string true "Project ID"
// @Success     200 {object} operations.Display
// @Failure     403 {object} deniedJSON
// @Failure     404 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/display [get]
func (h *DisplayHandler) OfProject(c *gin.Context) {
	res, err := h.ops.ProjectDisplay.Do(c.Request.Context(), restCaller(c), &operations.ProjectRequest{Project: c.Param("pid")})
	writeDisplay(c, res, err)
}

func writeDisplay(c *gin.Context, d *operations.Display, err error) {
	c.Header("Cache-Control", "no-store")
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, d)
}
