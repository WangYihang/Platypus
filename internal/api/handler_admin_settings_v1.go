package api

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/checks"
	"github.com/WangYihang/Platypus/internal/datadisk"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/settings"
	"github.com/WangYihang/Platypus/internal/usage"
)

// AdminSettingsHandler exposes the admin-settings registry over HTTP:
// a thin adapter over the settings operations, which require
// the server permission admin:settings.
type AdminSettingsHandler struct {
	disks  *datadisk.Disks
	checks *checks.List
	reg    *settings.Registry
	// keyWithData: see operations.Protections.
	keyWithData bool
	usage       *usage.Service
	ops         *operations.Service
}

// NewAdminSettingsHandler wraps reg so it can be mounted on a gin engine.
func NewAdminSettingsHandler(reg *settings.Registry) *AdminSettingsHandler {
	return &AdminSettingsHandler{reg: reg}
}

// WithDisks has the handler tell of the disks of the server.
func (h *AdminSettingsHandler) WithDisks(disks *datadisk.Disks) *AdminSettingsHandler {
	h.disks = disks
	return h
}

// WithChecks has the handler tell whether the server is well.
func (h *AdminSettingsHandler) WithChecks(list *checks.List) *AdminSettingsHandler {
	h.checks = list
	return h
}

// WithKeyWithData has the handler tell whether the key of the server is in the data
// directory.
func (h *AdminSettingsHandler) WithKeyWithData(is bool) *AdminSettingsHandler {
	h.keyWithData = is
	return h
}

// WithUsage has the handler serve the usage statistics.
func (h *AdminSettingsHandler) WithUsage(svc *usage.Service) *AdminSettingsHandler {
	h.usage = svc
	return h
}

// RegisterV1AdminSettingsRoutes mounts the admin-settings CRUD surface.
// Settings writes always go to the DB; reads are cached and
// invalidated on write, so successive calls return the newest value.
func RegisterV1AdminSettingsRoutes(engine *gin.Engine, h *AdminSettingsHandler, rbac *RBAC) {
	h.ops = operations.New(operations.Deps{DB: rbac.storage, Settings: h.reg, Disks: h.disks, Checks: h.checks, KeyWithData: h.keyWithData, Usage: h.usage, Passkeys: rbac.passkeys})
	engine.GET("/api/v1/admin/backup", rbac.RequireAuth(), h.ServerBackup)
	engine.GET("/api/v1/admin/checks", rbac.RequireAuth(), h.ServerChecks)
	engine.GET("/api/v1/admin/protections", rbac.RequireAuth(), h.Protections)
	engine.GET("/api/v1/admin/old-recordings", rbac.RequireAuth(), h.OldRecordings)
	engine.GET("/api/v1/admin/storage", rbac.RequireAuth(), h.ServerStorage)
	engine.GET("/api/v1/admin/new-version", rbac.RequireAuth(), h.NewVersion)
	engine.POST("/api/v1/admin/new-version/:version/hide", rbac.RequireAuth(), h.HideNewVersion)
	engine.GET("/api/v1/admin/usage-statistics", rbac.RequireAuth(), h.UsageStatistics)
	engine.PUT("/api/v1/admin/usage-statistics", rbac.RequireAuth(), h.SetUsageStatistics)
	grp := engine.Group("/api/v1/admin/settings")
	grp.Use(rbac.RequireAuth())
	{
		grp.GET("", h.List)
		grp.PUT("/:key", h.Update)
		engine.GET("/api/v1/admin/second-factor", rbac.RequireAuth(), h.SecondFactorCoverage)
		grp.DELETE("/:key", h.Reset)
	}
}

// List returns a descriptor for every registered setting, including
// its default / YAML / DB / effective value and the derived source.
//
// @Summary     List server settings
// @Description Each with its value, default and where the value comes from. Needs
// @Description admin:settings.
// @ID          list_settings
// @Tags        settings
// @Produce     json
// @Success     200 {object} object{settings=[]settings.SettingDescriptor}
// @Failure     403 {object} deniedJSON "missing admin:settings"
// @Failure     503 {object} errorJSON "not configured"
// @Security    BearerAuth
// @Router      /api/v1/admin/settings [get]
func (h *AdminSettingsHandler) List(c *gin.Context) {
	out, err := h.ops.ListSettings.Do(c.Request.Context(), restCaller(c), &operations.SettingsRequest{})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"settings": out.Settings})
}

// Update accepts a JSON body of shape {"value": <raw-json>} where the
// inner value is already JSON-encoded to match the registered type.
// On success the DB row is upserted, the cache is invalidated, and an
// audit row is emitted; callers see 204 No Content.
//
// @Summary     Change a server setting
// @Description Needs admin:settings, and for auth.require_second_factor a signed-in session.
// @ID          set_setting
// @Tags        settings
// @Accept      json
// @Produce     json
// @Param       key path string true "Setting key" example(recordings.retention_days)
// @Param       body body object{value=any} true "The new value, of the type of the setting"
// @Success     204
// @Failure     400 {object} errorJSON "invalid body or value"
// @Failure     403 {object} deniedJSON "missing admin:settings, or not a session"
// @Failure     404 {object} errorJSON "no such setting"
// @Failure     409 {object} errorJSON "auth.require_second_factor: the caller has no second factor"
// @Failure     503 {object} errorJSON "not configured"
// @Security    BearerAuth
// @x-example   {"value": 30}
// @Router      /api/v1/admin/settings/{key} [put]
func (h *AdminSettingsHandler) Update(c *gin.Context) {
	req := &operations.SetSettingRequest{Key: c.Param("key")}
	unparsed := func(msg string) {
		writeUnparsed(c, h.ops.SetSetting.Check(c.Request.Context(), restCaller(c), req), "%s", msg)
	}
	body, err := io.ReadAll(c.Request.Body)
	if err != nil {
		unparsed("read body")
		return
	}
	var in struct {
		Value json.RawMessage `json:"value"`
	}
	if len(body) > 0 {
		if err := json.Unmarshal(body, &in); err != nil {
			unparsed("invalid JSON body")
			return
		}
	}
	if len(in.Value) == 0 {
		unparsed("missing value")
		return
	}
	req.Value = string(in.Value)
	h.done(c, h.ops.SetSetting, req)
}

// Reset drops the DB override for key so subsequent reads fall back
// to YAML / hardcoded default.
//
// @Summary     Reset a server setting
// @Description The value of the configuration file or the default applies again. Needs
// @Description admin:settings, and for auth.require_second_factor a signed-in session.
// @ID          reset_setting
// @Tags        settings
// @Produce     json
// @Param       key path string true "Setting key" example(recordings.retention_days)
// @Success     204
// @Failure     403 {object} deniedJSON "missing admin:settings, or not a session"
// @Failure     404 {object} errorJSON "no such setting"
// @Failure     503 {object} errorJSON "not configured"
// @Security    BearerAuth
// @Router      /api/v1/admin/settings/{key} [delete]
func (h *AdminSettingsHandler) Reset(c *gin.Context) {
	h.done(c, h.ops.ResetSetting, &operations.SetSettingRequest{Key: c.Param("key")})
}

// SecondFactorCoverage tells how many people requiring a second factor would
// send to the setup page.
//
// @Summary     Count the users without a second factor
// @Description Of all users and of the administrators, as auth.require_second_factor means
// @Description them. Needs admin:settings.
// @ID          second_factor_coverage
// @Tags        settings
// @Produce     json
// @Success     200 {object} operations.SecondFactorCoverage
// @Failure     403 {object} deniedJSON "missing admin:settings"
// @Security    BearerAuth
// @Router      /api/v1/admin/second-factor [get]
func (h *AdminSettingsHandler) SecondFactorCoverage(c *gin.Context) {
	res, err := h.ops.SecondFactorCoverage.Do(c.Request.Context(), restCaller(c), &operations.SettingsRequest{})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

// done runs a settings write: 204, or the error as {"error": msg}.
func (h *AdminSettingsHandler) done(c *gin.Context, op *operations.Op[operations.SetSettingRequest, operations.Done], req *operations.SetSettingRequest) {
	if _, err := op.Do(c.Request.Context(), restCaller(c), req); err != nil {
		writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}
