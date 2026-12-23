package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/usage"
)

// UsageStatisticsHandler serves the usage statistics an administrator can
// choose to share (#576): thin adapters over operations that need the server
// permission admin:settings.
type UsageStatisticsHandler struct {
	ops *operations.Service
}

// RegisterV1UsageStatisticsRoutes mounts the usage statistics.
// Authentication only: the operations authorize.
func RegisterV1UsageStatisticsRoutes(engine *gin.Engine, svc *usage.Service, rbac *RBAC) {
	h := &UsageStatisticsHandler{ops: operations.New(operations.Deps{DB: rbac.storage, Usage: svc})}
	grp := engine.Group("/api/v1/admin/usage-statistics")
	grp.Use(rbac.RequireAuth())
	{
		grp.GET("", h.Get)
	}
}

// Get handles GET /api/v1/admin/usage-statistics.
//
// @Summary     Show the usage statistics
// @Description The document as it would be sent now, and what each of its fields is
// @Description for. If available is false, this build has no address to send to, and
// @Description nothing is offered or sent. Needs admin:settings.
// @ID          get_usage_statistics
// @Tags        settings
// @Produce     json
// @Success     200 {object} usage.Statistics
// @Failure     403 {object} deniedJSON "missing admin:settings"
// @Failure     503 {object} errorJSON "not configured"
// @Security    BearerAuth
// @Router      /api/v1/admin/usage-statistics [get]
func (h *UsageStatisticsHandler) Get(c *gin.Context) {
	out, err := h.ops.GetUsageStatistics.Do(c.Request.Context(), restCaller(c), &operations.SettingsRequest{})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}
