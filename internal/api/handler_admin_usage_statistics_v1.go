package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/usage"
)

// UsageStatistics shows the usage statistics that an administrator can share.
//
// @Summary     Show the usage statistics
// @Description Whether they are shared, the message as it would be sent now, what each of its fields
// @Description is for, and the last attempt to send one. If available is false, this build has nobody to send
// @Description them to, and nothing is asked or sent. Needs admin:settings.
// @ID          get_usage_statistics
// @Tags        settings
// @Produce     json
// @Success     200 {object} usage.Statistics
// @Failure     403 {object} deniedJSON "missing admin:settings"
// @Failure     503 {object} errorJSON "not configured"
// @Security    BearerAuth
// @Router      /api/v1/admin/usage-statistics [get]
func (h *AdminSettingsHandler) UsageStatistics(c *gin.Context) {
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

// shareUsageRequest is the body of SetUsageStatistics.
type shareUsageRequest struct {
	Share *bool `json:"share" binding:"required"`
}

// SetUsageStatistics stores the answer of an administrator.
//
// @Summary     Share the usage statistics, or not
// @Description The answer for the whole server, now and after upgrades, until what is sent changes: then
// @Description nothing is sent before a new yes. After a yes the first message is sent a day later. A no
// @Description applies at once. Needs admin:settings and a signed-in session.
// @ID          set_usage_statistics
// @Tags        settings
// @Accept      json
// @Produce     json
// @Param       body body shareUsageRequest true "The answer"
// @Success     200 {object} usage.Statistics
// @Failure     400 {object} errorJSON "invalid body"
// @Failure     403 {object} deniedJSON "missing admin:settings, or not a session"
// @Failure     503 {object} errorJSON "not configured, switched off in the configuration, or a build without a receiver"
// @Security    BearerAuth
// @x-example   {"share": false}
// @Router      /api/v1/admin/usage-statistics [put]
func (h *AdminSettingsHandler) SetUsageStatistics(c *gin.Context) {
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
