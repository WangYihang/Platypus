package api

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/operations"
)

// Protections tells how the server is set where there is a stricter choice.
//
// @Summary     Get the protections of the server
// @Description What protects the server and can be off: of whom a second factor is required, how
// @Description long a new password must be, and so on. Needs admin:settings.
// @ID          get_protections
// @Tags        settings
// @Produce     json
// @Success     200 {object} operations.Protections
// @Failure     403 {object} deniedJSON "missing admin:settings"
// @Failure     503 {object} errorJSON "not configured"
// @Security    BearerAuth
// @Router      /api/v1/admin/protections [get]
func (h *AdminSettingsHandler) Protections(c *gin.Context) {
	res, err := h.ops.GetProtections.Do(c.Request.Context(), restCaller(c), &operations.SettingsRequest{})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

// OldRecordings counts what recordings.retention_days would delete.
//
// @Summary     Count the recordings that are older than some days
// @Description Of all projects. As recordings.retention_days they are what it deletes within the hour.
// @Description Needs admin:settings.
// @ID          count_old_recordings
// @Tags        settings
// @Produce     json
// @Param       days query int true "Older than this many days" minimum(1) maximum(36500) example(90)
// @Success     200 {object} operations.OldRecordings
// @Failure     400 {object} errorJSON "no number of days, or out of the range"
// @Failure     403 {object} deniedJSON "missing admin:settings"
// @Security    BearerAuth
// @Router      /api/v1/admin/old-recordings [get]
func (h *AdminSettingsHandler) OldRecordings(c *gin.Context) {
	days, err := strconv.Atoi(c.Query("days"))
	if err != nil {
		writeError(c, operations.Errorf(apierror.CodeInvalidArgument, "days must be from 1 to 36500"))
		return
	}
	res, err := h.ops.CountOldRecordings.Do(c.Request.Context(), restCaller(c), &operations.OldRecordingsRequest{Days: days})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}
