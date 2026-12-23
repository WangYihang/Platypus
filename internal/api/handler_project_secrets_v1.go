package api

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/storage"
)

// ProjectSecretsHandler is the project-scoped CRUD surface for the
// at-rest encrypted secret store. Secrets here are referenced by id
// from plugin configs (PluginSpec.config_overrides carries
// {"$secret":"sec_<id>"} placeholders); this handler is purely the
// admin-facing identity / management surface for those rows.
//
// Plaintext only flows through this surface inbound on Create. Once
// the value is sealed under the project KEK, no API path will ever
// surface it again — the resolver path uses storage.Reveal directly,
// inside the install pipeline, so there's no "fetch this secret's
// value" REST endpoint by design.
//
// The routes carry authentication only; the operations decide
// (projects:secrets, the secret in the project; #441).
type ProjectSecretsHandler struct {
	ops *operations.Service
}

func NewProjectSecretsHandler(db *storage.DB) *ProjectSecretsHandler {
	return &ProjectSecretsHandler{ops: operations.New(operations.Deps{DB: db})}
}

// --- Request / Response shapes -------------------------------------------

type createProjectSecretRequest struct {
	Name        string `json:"name" binding:"required"`
	Description string `json:"description,omitempty"`
	// Value is the plaintext, supplied once at create time. Echoed
	// back nowhere, never persisted in plaintext, and the field is
	// pointedly NOT included in any response shape.
	Value string `json:"value" binding:"required"`
}

// projectSecretItem is the redacted view returned by all GET / POST
// paths. Pointedly carries no nonce, ciphertext, or value field —
// the type system enforces redaction.
type projectSecretItem struct {
	SecretID      string     `json:"secret_id"`
	ProjectID     string     `json:"project_id"`
	Name          string     `json:"name"`
	Description   string     `json:"description,omitempty"`
	CreatedByUser string     `json:"created_by_user,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
	LastUsedAt    *time.Time `json:"last_used_at,omitempty"`
	Revoked       bool       `json:"revoked"`
	RevokedAt     *time.Time `json:"revoked_at,omitempty"`
}

func toProjectSecretItem(s storage.ProjectSecretRedacted) projectSecretItem {
	return projectSecretItem{
		SecretID:      s.SecretID,
		ProjectID:     s.ProjectID,
		Name:          s.Name,
		Description:   s.Description,
		CreatedByUser: s.CreatedByUser,
		CreatedAt:     s.CreatedAt,
		LastUsedAt:    s.LastUsedAt,
		Revoked:       s.Revoked,
		RevokedAt:     s.RevokedAt,
	}
}

// --- Handlers ------------------------------------------------------------

// Create handles POST /projects/:pid/secrets. Body carries plaintext;
// response carries the redacted shape only.
//
// @Summary     Save a secret
// @Description For the configuration of plugins. No route answers the value again. Needs
// @Description projects:secrets.
// @ID          create_project_secret
// @Tags        secrets
// @Accept      json
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       body body createProjectSecretRequest true "Name and value"
// @Success     201 {object} projectSecretItem
// @Failure     400 {object} errorJSON "invalid body, no name or no value"
// @Failure     403 {object} deniedJSON "missing projects:secrets"
// @Failure     404 {object} errorJSON "no such project"
// @Failure     409 {object} errorJSON "an active secret has the name; revoke it first"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/secrets [post]
func (h *ProjectSecretsHandler) Create(c *gin.Context) {
	var req createProjectSecretRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeUnparsed(c, h.ops.CreateSecret.Check(c.Request.Context(), restCaller(c), &operations.CreateSecretRequest{Project: c.Param("pid")}), "bad request: %s", err)
		return
	}
	opReq := &operations.CreateSecretRequest{
		Project: c.Param("pid"), Name: req.Name, Description: req.Description, Value: req.Value,
	}
	// Defense-in-depth: drop the plaintext from the request locals so
	// later error handlers or panic dumps do not see it.
	req.Value = ""
	res, err := h.ops.CreateSecret.Do(c.Request.Context(), restCaller(c), opReq)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, toProjectSecretItem(res.Secret))
}

// List handles GET /projects/:pid/secrets. Returns redacted rows
// newest-first, including revoked ones so the UI can render a
// rotation history.
//
// @Summary     List secrets
// @Description Newest first and with revoked ones, without the values. Needs
// @Description projects:secrets.
// @ID          list_project_secrets
// @Tags        secrets
// @Produce     json
// @Param       pid path string true "Project ID"
// @Success     200 {object} object{secrets=[]projectSecretItem}
// @Failure     403 {object} deniedJSON "missing projects:secrets"
// @Failure     404 {object} errorJSON "no such project"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/secrets [get]
func (h *ProjectSecretsHandler) List(c *gin.Context) {
	res, err := h.ops.ListSecrets.Do(c.Request.Context(), restCaller(c), &operations.ProjectRequest{Project: c.Param("pid")})
	if err != nil {
		writeError(c, err)
		return
	}
	out := make([]projectSecretItem, 0, len(res.Secrets))
	for _, r := range res.Secrets {
		out = append(out, toProjectSecretItem(r))
	}
	c.JSON(http.StatusOK, gin.H{"secrets": out})
}

// Delete handles DELETE /projects/:pid/secrets/:sid. Idempotent:
// revoking an already-revoked secret returns 204 so operator scripts
// that retry don't blow up. A secret that does not exist or is in
// another project is a 404.
//
// @Summary     Revoke a secret
// @Description Revoking it again changes nothing. Needs projects:secrets.
// @ID          revoke_project_secret
// @Tags        secrets
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       sid path string true "Secret ID"
// @Param       reason query string false "Why, for the activity log"
// @Success     204
// @Failure     403 {object} deniedJSON "missing projects:secrets"
// @Failure     404 {object} errorJSON "no such project or secret"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/secrets/{sid} [delete]
func (h *ProjectSecretsHandler) Delete(c *gin.Context) {
	_, err := h.ops.RevokeSecret.Do(c.Request.Context(), restCaller(c), &operations.RevokeSecretRequest{
		Project: c.Param("pid"), SecretID: c.Param("sid"), Reason: c.Query("reason"),
	})
	writeDone(c, err)
}

// RegisterV1ProjectSecretRoutes mounts the secret CRUD. The routes
// carry authentication only; managing secrets needs projects:secrets.
// The install / preset paths consume secrets via the resolver, never
// via this REST surface — there is deliberately no "reveal" endpoint
// because surfacing plaintext over HTTP defeats the at-rest sealing.
func RegisterV1ProjectSecretRoutes(engine *gin.Engine, h *ProjectSecretsHandler, rbac *RBAC) {
	grp := engine.Group("/api/v1/projects/:pid/secrets")
	grp.Use(rbac.RequireAuth())
	{
		grp.POST("", h.Create)
		grp.GET("", h.List)
		grp.DELETE("/:sid", h.Delete)
	}
}
