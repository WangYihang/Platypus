package api

import (
	"context"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/storage"
)

// EnrollmentPresetsHandler serves the project-scoped CRUD for saved
// enrollment configurations: thin adapters over the preset operations
// (hosts:enroll). Presets are operator inputs only — every preset use
// still mints a fresh install token via the install-artifact flow.
type EnrollmentPresetsHandler struct {
	ops *operations.Service
}

func NewEnrollmentPresetsHandler(db *storage.DB) *EnrollmentPresetsHandler {
	return &EnrollmentPresetsHandler{ops: operations.New(operations.Deps{DB: db})}
}

// --- Request / Response shapes -------------------------------------------

type upsertEnrollmentPresetRequest struct {
	Name                string               `json:"name" binding:"required"`
	Description         string               `json:"description,omitempty"`
	ServerEndpoint      string               `json:"server_endpoint,omitempty"`
	TargetOS            string               `json:"target_os,omitempty"`
	TargetArch          string               `json:"target_arch,omitempty"`
	TTLSeconds          *int                 `json:"ttl_seconds,omitempty"`
	MaxUses             *int                 `json:"max_uses,omitempty"`
	PATMaxUses          *int                 `json:"pat_max_uses,omitempty"`
	AutoApprove         bool                 `json:"auto_approve,omitempty"`
	SkipTLSVerification bool                 `json:"skip_tls_verification,omitempty"`
	PluginSpecs         []storage.PluginSpec `json:"plugin_specs,omitempty"`
	PATDescription      string               `json:"pat_description,omitempty"`
}

type enrollmentPresetItem struct {
	PresetID            string               `json:"preset_id"`
	ProjectID           string               `json:"project_id"`
	Name                string               `json:"name"`
	Description         string               `json:"description,omitempty"`
	ServerEndpoint      string               `json:"server_endpoint,omitempty"`
	TargetOS            string               `json:"target_os,omitempty"`
	TargetArch          string               `json:"target_arch,omitempty"`
	TTLSeconds          *int                 `json:"ttl_seconds,omitempty"`
	MaxUses             *int                 `json:"max_uses,omitempty"`
	PATMaxUses          *int                 `json:"pat_max_uses,omitempty"`
	AutoApprove         bool                 `json:"auto_approve"`
	SkipTLSVerification bool                 `json:"skip_tls_verification"`
	PluginSpecs         []storage.PluginSpec `json:"plugin_specs,omitempty"`
	PATDescription      string               `json:"pat_description,omitempty"`
	// One of the presets that a new project starts with.
	IsSeed        bool      `json:"is_seed"`
	CreatedByUser string    `json:"created_by_user,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

func toEnrollmentPresetItem(p *storage.EnrollmentPreset) enrollmentPresetItem {
	return enrollmentPresetItem{
		PresetID:            p.PresetID,
		ProjectID:           p.ProjectID,
		Name:                p.Name,
		Description:         p.Description,
		ServerEndpoint:      p.ServerEndpoint,
		TargetOS:            p.TargetOS,
		TargetArch:          p.TargetArch,
		TTLSeconds:          p.TTLSeconds,
		MaxUses:             p.MaxUses,
		PATMaxUses:          p.PATMaxUses,
		AutoApprove:         p.AutoApprove,
		SkipTLSVerification: p.SkipTLSVerification,
		PluginSpecs:         p.PluginSpecs,
		PATDescription:      p.PATDescription,
		IsSeed:              p.IsSeed,
		CreatedByUser:       p.CreatedByUser,
		CreatedAt:           p.CreatedAt,
		UpdatedAt:           p.UpdatedAt,
	}
}

// --- Handlers ------------------------------------------------------------

func (r *upsertEnrollmentPresetRequest) fields() operations.PresetFields {
	return operations.PresetFields{
		Name: r.Name, Description: r.Description, ServerEndpoint: r.ServerEndpoint,
		TargetOS: r.TargetOS, TargetArch: r.TargetArch,
		TTLSeconds: r.TTLSeconds, MaxUses: r.MaxUses, PATMaxUses: r.PATMaxUses,
		AutoApprove: r.AutoApprove, SkipTLSVerification: r.SkipTLSVerification,
		PluginSpecs: r.PluginSpecs, PATDescription: r.PATDescription,
	}
}

// writePreset answers with one preset, or the error.
func writePreset(c *gin.Context, status int, p *storage.EnrollmentPreset, err error) {
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(status, toEnrollmentPresetItem(p))
}

// writePresets answers with a preset list, or the error.
func writePresets(c *gin.Context, res *operations.Presets, err error) {
	if err != nil {
		writeError(c, err)
		return
	}
	out := make([]enrollmentPresetItem, 0, len(res.Presets))
	for _, p := range res.Presets {
		out = append(out, toEnrollmentPresetItem(p))
	}
	c.JSON(http.StatusOK, gin.H{"presets": out})
}

// Create handles POST /projects/:pid/enrollment-presets.
//
// @Summary     Create an enrollment preset
// @Description Saved choices for the install links of the web UI. Needs hosts:enroll.
// @ID          create_enrollment_preset
// @Tags        enrollment
// @Accept      json
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       body body upsertEnrollmentPresetRequest true "The preset"
// @Success     201 {object} enrollmentPresetItem
// @Failure     400 {object} errorJSON "invalid body or no name"
// @Failure     403 {object} deniedJSON "missing hosts:enroll"
// @Failure     404 {object} errorJSON "no such project"
// @Failure     409 {object} errorJSON "the name is taken"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/enrollment-presets [post]
func (h *EnrollmentPresetsHandler) Create(c *gin.Context) {
	caller := restCaller(c)
	pid := c.Param("pid")
	var req upsertEnrollmentPresetRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		check := h.ops.CreatePreset.Check(c.Request.Context(), caller, &operations.CreatePresetRequest{Project: pid})
		writeUnparsed(c, check, "bad request: %s", err)
		return
	}
	p, err := h.ops.CreatePreset.Do(c.Request.Context(), caller, &operations.CreatePresetRequest{Project: pid, PresetFields: req.fields()})
	writePreset(c, http.StatusCreated, p, err)
}

// List handles GET /projects/:pid/enrollment-presets.
//
// @Summary     List enrollment presets
// @Description Needs hosts:enroll.
// @ID          list_enrollment_presets
// @Tags        enrollment
// @Produce     json
// @Param       pid path string true "Project ID"
// @Success     200 {object} object{presets=[]enrollmentPresetItem}
// @Failure     403 {object} deniedJSON "missing hosts:enroll"
// @Failure     404 {object} errorJSON "no such project"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/enrollment-presets [get]
func (h *EnrollmentPresetsHandler) List(c *gin.Context) {
	res, err := h.ops.ListPresets.Do(c.Request.Context(), restCaller(c), &operations.ProjectRequest{Project: c.Param("pid")})
	writePresets(c, res, err)
}

// Get handles GET /projects/:pid/enrollment-presets/:rid. Another
// project's preset is "not found".
//
// @Summary     Get an enrollment preset
// @Description Needs hosts:enroll.
// @ID          get_enrollment_preset
// @Tags        enrollment
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       rid path string true "Preset ID"
// @Success     200 {object} enrollmentPresetItem
// @Failure     403 {object} deniedJSON "missing hosts:enroll"
// @Failure     404 {object} errorJSON "no such project or preset"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/enrollment-presets/{rid} [get]
func (h *EnrollmentPresetsHandler) Get(c *gin.Context) {
	p, err := h.ops.GetPreset.Do(c.Request.Context(), restCaller(c), &operations.PresetRequest{Project: c.Param("pid"), PresetID: c.Param("rid")})
	writePreset(c, http.StatusOK, p, err)
}

// Update handles PUT /projects/:pid/enrollment-presets/:rid. Full-PUT
// semantics: every mutable field on the body replaces what's stored.
//
// @Summary     Replace an enrollment preset
// @Description A field that is not in the body is cleared. Needs hosts:enroll.
// @ID          update_enrollment_preset
// @Tags        enrollment
// @Accept      json
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       rid path string true "Preset ID"
// @Param       body body upsertEnrollmentPresetRequest true "The preset"
// @Success     200 {object} enrollmentPresetItem
// @Failure     400 {object} errorJSON "invalid body or no name"
// @Failure     403 {object} deniedJSON "missing hosts:enroll"
// @Failure     404 {object} errorJSON "no such project or preset"
// @Failure     409 {object} errorJSON "the name is taken"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/enrollment-presets/{rid} [put]
func (h *EnrollmentPresetsHandler) Update(c *gin.Context) {
	caller := restCaller(c)
	req := &operations.UpdatePresetRequest{Project: c.Param("pid"), PresetID: c.Param("rid")}
	var body upsertEnrollmentPresetRequest
	if err := c.ShouldBindJSON(&body); err != nil {
		writeUnparsed(c, h.ops.UpdatePreset.Check(c.Request.Context(), caller, req), "bad request: %s", err)
		return
	}
	req.PresetFields = body.fields()
	p, err := h.ops.UpdatePreset.Do(c.Request.Context(), caller, req)
	writePreset(c, http.StatusOK, p, err)
}

// Delete handles DELETE /projects/:pid/enrollment-presets/:rid.
//
// @Summary     Delete an enrollment preset
// @Description Needs hosts:enroll.
// @ID          delete_enrollment_preset
// @Tags        enrollment
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       rid path string true "Preset ID"
// @Success     204
// @Failure     403 {object} deniedJSON "missing hosts:enroll"
// @Failure     404 {object} errorJSON "no such project or preset"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/enrollment-presets/{rid} [delete]
func (h *EnrollmentPresetsHandler) Delete(c *gin.Context) {
	_, err := h.ops.DeletePreset.Do(c.Request.Context(), restCaller(c), &operations.PresetRequest{Project: c.Param("pid"), PresetID: c.Param("rid")})
	writeDone(c, err)
}

// Seed handles POST /projects/:pid/enrollment-presets/seed. Idempotent:
// inserts the system-default presets that don't already exist (filtered
// against the live install manifest) and returns the resulting list.
//
// @Summary     Add the default enrollment presets
// @Description Adds those that are missing and answers all presets. Needs hosts:enroll.
// @ID          seed_enrollment_presets
// @Tags        enrollment
// @Produce     json
// @Param       pid path string true "Project ID"
// @Success     200 {object} object{presets=[]enrollmentPresetItem}
// @Failure     403 {object} deniedJSON "missing hosts:enroll"
// @Failure     404 {object} errorJSON "no such project"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/enrollment-presets/seed [post]
func (h *EnrollmentPresetsHandler) Seed(c *gin.Context) {
	res, err := h.ops.SeedPresets.Do(c.Request.Context(), restCaller(c), &operations.SeedPresetsRequest{
		Project: c.Param("pid"), Platforms: livePlatforms,
	})
	writePresets(c, res, err)
}

// livePlatforms reads the active install manifest. Mirrors the
// install-tokens handler's Platforms() — same five-second timeout, same
// "no distributor configured == empty list" fallback. Lifting the exact
// shape here avoids a cross-handler dependency for this one call.
func livePlatforms(ctx context.Context) []storage.SeedPlatform {
	d, ok := core.Ctx.Distributor.(*core.Distributor)
	if !ok || d == nil {
		return nil
	}
	timeoutCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	artifacts := d.LivePlatforms(timeoutCtx).Artifacts
	out := make([]storage.SeedPlatform, 0, len(artifacts))
	for _, a := range artifacts {
		out = append(out, storage.SeedPlatform{OS: a.OS, Arch: a.Arch})
	}
	return out
}

// RegisterV1EnrollmentPresetRoutes mounts the preset CRUD surface at
// behind authentication; the operations require hosts:enroll in the
// project, as for the rest of enrollment.
func RegisterV1EnrollmentPresetRoutes(engine *gin.Engine, h *EnrollmentPresetsHandler, rbac *RBAC) {
	grp := engine.Group("/api/v1/projects/:pid/enrollment-presets")
	grp.Use(rbac.RequireAuth())
	{
		grp.POST("", h.Create)
		grp.GET("", h.List)
		// /seed is a sub-path rather than a colon-segment so it doesn't
		// collide with /:rid for the GET shape — Gin disallows that
		// kind of overlap inside the same group.
		grp.POST("/seed", h.Seed)
		grp.GET("/:rid", h.Get)
		grp.PUT("/:rid", h.Update)
		grp.DELETE("/:rid", h.Delete)
	}
}
