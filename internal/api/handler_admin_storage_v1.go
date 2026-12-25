package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/operations"
)

// ServerStorage tells how full the disks of the server are.
//
// @Summary     Get the disks of the server and what takes the space
// @Description The disks that the server writes to, with their free space, and the sizes of what is in
// @Description its data directory, which can be a minute old. With several servers they are of the one that
// @Description answers. Needs admin:settings.
// @ID          get_server_storage
// @Tags        settings
// @Produce     json
// @Success     200 {object} operations.ServerStorage
// @Failure     403 {object} deniedJSON "missing admin:settings"
// @Failure     503 {object} errorJSON "not configured"
// @Security    BearerAuth
// @Router      /api/v1/admin/storage [get]
func (h *AdminSettingsHandler) ServerStorage(c *gin.Context) {
	res, err := h.ops.GetServerStorage.Do(c.Request.Context(), restCaller(c), &operations.SettingsRequest{})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}
