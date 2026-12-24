package api

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/operations"
)

// serverBackupJSON is the shape of GET /api/v1/admin/backup.
type serverBackupJSON struct {
	LastAt   *time.Time `json:"last_at" extensions:"x-nullable"`
	Bytes    int64      `json:"bytes"`
	Overdue  bool       `json:"overdue"`
	WarnDays int        `json:"warn_days"`
}

// ServerBackup tells when the server was last backed up.
//
// @Summary     Get the last backup of the server
// @Description When platypus-server backup last wrote an encrypted backup, and whether
// @Description that is longer ago than the setting backup.warn_days. Needs admin:settings.
// @ID          get_server_backup
// @Tags        settings
// @Produce     json
// @Success     200 {object} serverBackupJSON
// @Failure     403 {object} deniedJSON "missing admin:settings"
// @Failure     503 {object} errorJSON "not configured"
// @Security    BearerAuth
// @Router      /api/v1/admin/backup [get]
func (h *AdminSettingsHandler) ServerBackup(c *gin.Context) {
	b, err := h.ops.GetServerBackup.Do(c.Request.Context(), restCaller(c), &operations.SettingsRequest{})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, serverBackupJSON{LastAt: b.LastAt, Bytes: b.Bytes, Overdue: b.Overdue, WarnDays: b.WarnDays})
}
