package api

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/settings"
)

// AdminSettingsHandler exposes the admin-settings registry over HTTP:
// a thin adapter over the settings operations (#441), which require
// the server permission admin:settings.
type AdminSettingsHandler struct {
	reg *settings.Registry
	ops *operations.Service
}

// NewAdminSettingsHandler wraps reg so it can be mounted on a gin engine.
func NewAdminSettingsHandler(reg *settings.Registry) *AdminSettingsHandler {
	return &AdminSettingsHandler{reg: reg}
}

// RegisterV1AdminSettingsRoutes mounts the admin-settings CRUD surface.
// Settings writes always go to the DB; reads are cached and
// invalidated on write, so successive calls return the newest value.
func RegisterV1AdminSettingsRoutes(engine *gin.Engine, h *AdminSettingsHandler, rbac *RBAC) {
	h.ops = operations.New(operations.Deps{DB: rbac.storage, Settings: h.reg})
	grp := engine.Group("/api/v1/admin/settings")
	grp.Use(rbac.RequireAuth())
	{
		grp.GET("", h.List)
		grp.PUT("/:key", h.Update)
		grp.DELETE("/:key", h.Reset)
	}
}

// List returns a descriptor for every registered setting, including
// its default / YAML / DB / effective value and the derived source.
func (h *AdminSettingsHandler) List(c *gin.Context) {
	out, err := h.ops.ListSettings.Do(c.Request.Context(), restCaller(c), &operations.SettingsRequest{})
	if err != nil {
		if !writeOpRefusal(c, err) {
			writeOpJSONError(c, err)
		}
		return
	}
	c.JSON(http.StatusOK, gin.H{"settings": out.Settings})
}

// Update accepts a JSON body of shape {"value": <raw-json>} where the
// inner value is already JSON-encoded to match the registered type.
// On success the DB row is upserted, the cache is invalidated, and an
// audit row is emitted; callers see 204 No Content.
func (h *AdminSettingsHandler) Update(c *gin.Context) {
	req := &operations.SetSettingRequest{Key: c.Param("key")}
	unparsed := func(msg string) {
		writeUnparsed(c, h.ops.SetSetting.Check(c.Request.Context(), restCaller(c), req), http.StatusBadRequest, gin.H{"error": msg})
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
func (h *AdminSettingsHandler) Reset(c *gin.Context) {
	h.done(c, h.ops.ResetSetting, &operations.SetSettingRequest{Key: c.Param("key")})
}

// done runs a settings write: 204, or the error as {"error": msg}.
func (h *AdminSettingsHandler) done(c *gin.Context, op *operations.Op[operations.SetSettingRequest, operations.Done], req *operations.SetSettingRequest) {
	if _, err := op.Do(c.Request.Context(), restCaller(c), req); err != nil {
		if !writeOpRefusal(c, err) {
			writeOpJSONError(c, err)
		}
		return
	}
	c.Status(http.StatusNoContent)
}
