package api

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/enrollment"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/storage"
)

// EnrollmentTokensHandler owns the /projects/:pid/pat-tokens surface.
// The on-the-wire URL still says "pat-tokens" so already shipped
// operator scripts and the agent install bootstrap keep working; the
// rows are one-shot agent-enrollment credentials. Thin adapters over
// the enrollment operations (hosts:enroll).
type EnrollmentTokensHandler struct {
	ops *operations.Service
}

func NewEnrollmentTokensHandler(db *storage.DB, enroll *enrollment.Service) *EnrollmentTokensHandler {
	return &EnrollmentTokensHandler{ops: operations.New(operations.Deps{DB: db, Enrollment: enroll})}
}

// --- Request / Response shapes ---------------------------------------------

// issueEnrollmentTokenResponse is the ONLY response that carries the
// plaintext token. Clients must persist it immediately — no other
// endpoint will return it.
type issueEnrollmentTokenResponse struct {
	TokenID     string     `json:"token_id"`
	Token       string     `json:"token"` // plt_<id>.<secret>
	ExpiresAt   *time.Time `json:"expires_at" extensions:"x-nullable"`
	IssuedAt    time.Time  `json:"issued_at"`
	MaxUses     *int       `json:"max_uses" extensions:"x-nullable"`
	Description string     `json:"description,omitempty"`
}

// enrollmentTokenListItem is the redacted view surfaced to anyone
// listing tokens. Never contains the secret or its hash.
type enrollmentTokenListItem struct {
	TokenID          string     `json:"token_id"`
	Description      string     `json:"description,omitempty"`
	IssuedByUser     string     `json:"issued_by_user"`
	IssuedAt         time.Time  `json:"issued_at"`
	ExpiresAt        *time.Time `json:"expires_at" extensions:"x-nullable"`
	MaxUses          *int       `json:"max_uses" extensions:"x-nullable"`
	Uses             int        `json:"uses"`
	BindingMachineID string     `json:"binding_machine_id,omitempty"`
	BindingHostAlias string     `json:"binding_host_alias,omitempty"`
	Revoked          bool       `json:"revoked"`
	RevokedAt        *time.Time `json:"revoked_at,omitempty"`
	RevokedReason    string     `json:"revoked_reason,omitempty"`
	Status           string     `json:"status" enums:"pending,consumed,expired,revoked"` // derived
}

func toEnrollmentListItem(p *storage.EnrollmentToken, now time.Time) enrollmentTokenListItem {
	return enrollmentTokenListItem{
		TokenID:          p.TokenID,
		Description:      p.Description,
		IssuedByUser:     p.IssuedByUser,
		IssuedAt:         p.IssuedAt,
		ExpiresAt:        p.ExpiresAt,
		MaxUses:          p.MaxUses,
		Uses:             p.Uses,
		BindingMachineID: p.BindingMachineID,
		BindingHostAlias: p.BindingHostAlias,
		Revoked:          p.Revoked,
		RevokedAt:        p.RevokedAt,
		RevokedReason:    p.RevokedReason,
		Status:           string(p.Status(now)),
	}
}

// --- Handlers --------------------------------------------------------------

// Issue handles POST /projects/:pid/pat-tokens. Returns the plaintext
// enrollment token exactly once. The body is optional: bad JSON falls
// back to the defaults.
//
// @Summary     Create an enrollment token
// @Description An agent enrolls in the project with it. The token is in the answer and is
// @Description shown only this once. ttl_seconds and max_uses of 0 mean the defaults of
// @Description the server; a body that is not valid counts as none. Needs hosts:enroll.
// @ID          issue_enrollment_token
// @Tags        enrollment
// @Accept      json
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       body body operations.IssueEnrollmentTokenRequest false "What the token allows"
// @Success     201 {object} issueEnrollmentTokenResponse
// @Failure     403 {object} deniedJSON "missing hosts:enroll"
// @Failure     404 {object} errorJSON "no such project"
// @Failure     503 {object} errorJSON "not configured"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/pat-tokens [post]
func (h *EnrollmentTokensHandler) Issue(c *gin.Context) {
	var req operations.IssueEnrollmentTokenRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		req = operations.IssueEnrollmentTokenRequest{}
	}
	req.Project = c.Param("pid")
	res, err := h.ops.IssueEnrollmentToken.Do(c.Request.Context(), restCaller(c), &req)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, issueEnrollmentTokenResponse{
		TokenID:     res.TokenID,
		Token:       res.PlaintextToken,
		ExpiresAt:   res.ExpiresAt,
		IssuedAt:    res.Token.IssuedAt,
		MaxUses:     res.Token.MaxUses,
		Description: res.Token.Description,
	})
}

// List handles GET /projects/:pid/pat-tokens.
// Query: ?include_inactive=true to include revoked / consumed / expired.
// Paged (#518), newest first: ?limit= (default 50, at most 200) and
// ?cursor= (next_cursor of the previous page).
//
// @Summary     List enrollment tokens
// @Description Newest first, without the tokens themselves. Needs hosts:enroll.
// @ID          list_enrollment_tokens
// @Tags        enrollment
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       include_inactive query bool false "Also revoked, used up and expired ones"
// @Param       limit query int false "Page size (default 50, max 200)"
// @Param       cursor query string false "next_cursor of the previous page"
// @Success     200 {object} object{tokens=[]enrollmentTokenListItem,next_cursor=string}
// @Failure     400 {object} errorJSON "invalid limit or cursor"
// @Failure     403 {object} deniedJSON "missing hosts:enroll"
// @Failure     404 {object} errorJSON "no such project"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/pat-tokens [get]
func (h *EnrollmentTokensHandler) List(c *gin.Context) {
	res, err := h.ops.ListEnrollmentTokens.Do(c.Request.Context(), restCaller(c), &operations.ListIssuedRequest{
		Project: c.Param("pid"), IncludeInactive: c.Query("include_inactive") == "true", ListPage: listPage(c),
	})
	if err != nil {
		writeError(c, err)
		return
	}
	now := time.Now().UTC()
	out := make([]enrollmentTokenListItem, 0, len(res.Tokens))
	for _, p := range res.Tokens {
		out = append(out, toEnrollmentListItem(p, now))
	}
	c.JSON(http.StatusOK, paged(gin.H{"tokens": out}, res.NextCursor))
}

// Get handles GET /projects/:pid/pat-tokens/:tid, with the token's
// redemption history.
//
// @Summary     Get an enrollment token and its use
// @Description events are the attempts to enroll with it. Needs hosts:enroll.
// @ID          get_enrollment_token
// @Tags        enrollment
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       tid path string true "Token ID"
// @Success     200 {object} object{token=enrollmentTokenListItem,events=[]operations.ActivityView}
// @Failure     403 {object} deniedJSON "missing hosts:enroll"
// @Failure     404 {object} errorJSON "no such project or token"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/pat-tokens/{tid} [get]
func (h *EnrollmentTokensHandler) Get(c *gin.Context) {
	res, err := h.ops.GetEnrollmentToken.Do(c.Request.Context(), restCaller(c), &operations.EnrollmentTokenRequest{
		Project: c.Param("pid"), TokenID: c.Param("tid"),
	})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"token":  toEnrollmentListItem(res.Token, time.Now().UTC()),
		"events": operations.ActivityViews(res.Events),
	})
}

// Revoke handles DELETE /projects/:pid/pat-tokens/:tid. Idempotent:
// revoking an already-revoked token is a 204; an unknown one (or
// another project's) is a bare 404.
//
// @Summary     Revoke an enrollment token
// @Description Revoking it again changes nothing. Needs hosts:enroll.
// @ID          revoke_enrollment_token
// @Tags        enrollment
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       tid path string true "Token ID"
// @Param       reason query string false "Why, for the activity log"
// @Success     204
// @Failure     403 {object} deniedJSON "missing hosts:enroll"
// @Failure     404 {object} errorJSON "no such project or token"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/pat-tokens/{tid} [delete]
func (h *EnrollmentTokensHandler) Revoke(c *gin.Context) {
	_, err := h.ops.RevokeEnrollmentToken.Do(c.Request.Context(), restCaller(c), &operations.EnrollmentTokenRequest{
		Project: c.Param("pid"), TokenID: c.Param("tid"), Reason: c.Query("reason"),
	})
	writeDone(c, err)
}

// RegisterV1EnrollmentTokenRoutes mounts the enrollment-token admin
// surface. Wire URL keeps the historical "pat-tokens" segment so
// existing operator scripts and CI flows don't break. The operations
// require hosts:enroll in the project.
func RegisterV1EnrollmentTokenRoutes(engine *gin.Engine, h *EnrollmentTokensHandler, rbac *RBAC) {
	grp := engine.Group("/api/v1/projects/:pid/pat-tokens")
	grp.Use(rbac.RequireAuth())
	{
		grp.POST("", h.Issue)
		grp.GET("", h.List)
		grp.GET("/:tid", h.Get)
		grp.DELETE("/:tid", h.Revoke)
	}
}
