package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/operations"
)

// newVersionJSON is the shape of GET /api/v1/admin/new-version.
type newVersionJSON struct {
	// Version is empty when there is nothing to tell.
	Version string `json:"version"`
	// Security: this server has a known security problem that is fixed.
	Security bool `json:"security"`
}

// NewVersion tells whether a newer version is out.
//
// @Summary     Get the newer version of the server, if one is out
// @Description The server asks GitHub once a day, unless the setting updates.notice is off.
// @Description The version is empty when there is none or it was hidden. security says that this
// @Description server has a known security problem that is fixed. Needs admin:settings.
// @ID          get_new_version
// @Tags        settings
// @Produce     json
// @Success     200 {object} newVersionJSON
// @Failure     403 {object} deniedJSON "missing admin:settings"
// @Failure     503 {object} errorJSON "not configured"
// @Security    BearerAuth
// @Router      /api/v1/admin/new-version [get]
func (h *AdminSettingsHandler) NewVersion(c *gin.Context) {
	n, err := h.ops.GetNewVersion.Do(c.Request.Context(), restCaller(c), &operations.SettingsRequest{})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, newVersionJSON{Version: n.Version, Security: n.Security})
}

// HideNewVersion hides the notice of one version.
//
// @Summary     Hide the notice of a new version
// @Description For all administrators, until the version after it is out. Needs admin:settings.
// @ID          hide_new_version
// @Tags        settings
// @Produce     json
// @Param       version path string true "The version to hide, as v2.1.0" example(v2.1.0)
// @Success     204
// @Failure     400 {object} errorJSON "not a version"
// @Failure     403 {object} deniedJSON "missing admin:settings"
// @Security    BearerAuth
// @Router      /api/v1/admin/new-version/{version}/hide [post]
func (h *AdminSettingsHandler) HideNewVersion(c *gin.Context) {
	req := &operations.HideNewVersionRequest{Version: c.Param("version")}
	if _, err := h.ops.HideNewVersion.Do(c.Request.Context(), restCaller(c), req); err != nil {
		writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}
