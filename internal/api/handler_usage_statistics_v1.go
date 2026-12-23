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
		grp.PUT("", h.Set)
		grp.DELETE("", h.Delete)
	}
}

// Get handles GET /api/v1/admin/usage-statistics.
//
// @Summary     Show the usage statistics
// @Description Whether they are shared, the document as it would be sent now, what each of
// @Description its fields is for, and the last attempt to send one. If available is false, this build has no address to send to, and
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
	writeUsageStatistics(c, out, err)
}

func writeUsageStatistics(c *gin.Context, out *usage.Statistics, err error) {
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

// shareUsageRequest is the PUT body.
type shareUsageRequest struct {
	Share *bool `json:"share" binding:"required"`
}

// Set handles PUT /api/v1/admin/usage-statistics.
//
// @Summary     Share the usage statistics, or not
// @Description The answer for the whole server, now and after upgrades, until what is
// @Description sent changes: then nothing is sent before a new yes. share true makes
// @Description the random number, if there is none, and sends the first document a day
// @Description later. share false stops at once and deletes nothing that was sent. Needs
// @Description admin:settings; recorded as usage_statistics.set.
// @ID          set_usage_statistics
// @Tags        settings
// @Accept      json
// @Produce     json
// @Param       body body shareUsageRequest true "The answer"
// @Success     200 {object} usage.Statistics
// @Failure     400 {object} errorJSON "invalid body"
// @Failure     403 {object} deniedJSON "missing admin:settings"
// @Failure     503 {object} errorJSON "not configured, or switched off in the configuration"
// @Security    BearerAuth
// @Router      /api/v1/admin/usage-statistics [put]
func (h *UsageStatisticsHandler) Set(c *gin.Context) {
	req := &operations.SetUsageStatisticsRequest{}
	var body shareUsageRequest
	if err := c.ShouldBindJSON(&body); err != nil {
		writeUnparsed(c, h.ops.SetUsageStatistics.Check(c.Request.Context(), restCaller(c), req), "share must be true or false")
		return
	}
	req.Share = *body.Share
	out, err := h.ops.SetUsageStatistics.Do(c.Request.Context(), restCaller(c), req)
	writeUsageStatistics(c, out, err)
}

// Delete handles DELETE /api/v1/admin/usage-statistics.
//
// @Summary     Delete the usage statistics that were sent
// @Description Asks the receiver to delete every document with the random number of this
// @Description server. Totals of past weeks stay; they contain no number. Sharing stays
// @Description as it is: if it is on, it goes on with a new number. After an error
// @Description nothing has changed here, and one can try again. Needs admin:settings;
// @Description recorded as usage_statistics.delete.
// @ID          delete_usage_statistics
// @Tags        settings
// @Produce     json
// @Success     200 {object} usage.Statistics
// @Failure     403 {object} deniedJSON "missing admin:settings"
// @Failure     502 {object} errorJSON "the receiver did not confirm"
// @Failure     503 {object} errorJSON "not configured"
// @Security    BearerAuth
// @Router      /api/v1/admin/usage-statistics [delete]
func (h *UsageStatisticsHandler) Delete(c *gin.Context) {
	out, err := h.ops.DeleteUsageStatistics.Do(c.Request.Context(), restCaller(c), &operations.SettingsRequest{})
	writeUsageStatistics(c, out, err)
}
