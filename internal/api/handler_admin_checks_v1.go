package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/operations"
)

// ServerChecks tells whether the server is well.
//
// @Summary     Check whether the server is well
// @Description Database, file storage, disks, backup, alert channels, certificate, security updates and, with
// @Description --cluster, replicas: each is ok, a warning, a problem or unknown, with a reason and since when.
// @Description The results are at most 10 seconds old, those of other replicas 3 minutes. Of alert channels in projects
// @Description without alerts:manage only the state is told. Needs admin:settings.
// @ID          get_server_checks
// @Tags        settings
// @Produce     json
// @Success     200 {object} operations.ServerChecks
// @Failure     403 {object} deniedJSON "missing admin:settings"
// @Failure     503 {object} errorJSON "not configured"
// @Security    BearerAuth
// @Router      /api/v1/admin/checks [get]
func (h *AdminSettingsHandler) ServerChecks(c *gin.Context) {
	res, err := h.ops.GetServerChecks.Do(c.Request.Context(), restCaller(c), &operations.SettingsRequest{})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}
