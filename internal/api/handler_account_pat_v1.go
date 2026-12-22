package api

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/storage"
)

// AccountPATHandler serves the caller's own personal access tokens at
// /api/v1/account/pat: thin adapters over the token operations
// (internal/operations/ops_account_tokens.go). A token's scopes are
// intersected, on every use, with its owner's live role where it acts.
//
// The plaintext `pat_<id>.<secret>` only ever leaves the server in the
// POST response. List / Get strip it.
type AccountPATHandler struct {
	ops *operations.Service
}

// NewAccountPATHandler builds the handler; verifier is told about
// every revoked token.
func NewAccountPATHandler(db *storage.DB, verifier *TokenVerifier) *AccountPATHandler {
	return &AccountPATHandler{ops: operations.New(operations.Deps{
		DB: db, Hooks: operations.Hooks{TokenRevoked: tokenRevokedHook(verifier)},
	})}
}

// PAT lifetime bounds (operations.DefaultPATTTL and friends).
const (
	DefaultPATTTL = operations.DefaultPATTTL
	MinPATTTL     = operations.MinPATTTL
	MaxPATTTL     = operations.MaxPATTTL
)

// --- Wire shapes ----------------------------------------------------------

type issueAccountPATRequest struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Scopes      []string `json:"scopes"`
	TTLSeconds  int      `json:"ttl_seconds"`
	// MCP marks a token made for an AI agent.
	MCP bool `json:"mcp"`
}

// issueAccountPATResponse is the only place the PAT plaintext leaves
// the server. Returned ONCE on issue; clients must persist it
// immediately (mirrors the `git remote add ... https://ghp_...`
// experience).
type issueAccountPATResponse struct {
	TokenID   string    `json:"token_id"`
	Token     string    `json:"token"` // pat_<id>.<secret>
	Name      string    `json:"name"`
	Scopes    []string  `json:"scopes"`
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
}

// accountPATListItem is the redacted shape returned by List / Get.
// SecretHash never leaves the storage layer; this struct couldn't
// surface it even by accident.
type accountPATListItem struct {
	TokenID     string     `json:"token_id"`
	Name        string     `json:"name"`
	Description string     `json:"description,omitempty"`
	Scopes      []string   `json:"scopes"`
	CreatedAt   time.Time  `json:"created_at"`
	ExpiresAt   time.Time  `json:"expires_at"`
	LastUsedAt  *time.Time `json:"last_used_at,omitempty"`
	LastUsedIP  string     `json:"last_used_ip,omitempty"`
	Revoked     bool       `json:"revoked"`
	RevokedAt   *time.Time `json:"revoked_at,omitempty"`
	// MCPClient is the AI client that last connected with the token over
	// MCP: absent for an ordinary token, "" for one made for an AI agent
	// that has not connected yet.
	MCPClient *string `json:"mcp_client,omitempty"`
}

func toAccountPATListItem(p *storage.PAT) accountPATListItem {
	return accountPATListItem{
		TokenID:     p.TokenID,
		Name:        p.Name,
		Description: p.Description,
		Scopes:      p.Scopes,
		CreatedAt:   p.CreatedAt,
		ExpiresAt:   p.ExpiresAt,
		LastUsedAt:  p.LastUsedAt,
		LastUsedIP:  p.LastUsedIP,
		Revoked:     p.Revoked,
		RevokedAt:   p.RevokedAt,
		MCPClient:   p.MCPClient,
	}
}

// --- Handlers --------------------------------------------------------------

// Issue handles POST /api/v1/account/pat. Only a browser session may
// issue a token: a token cannot mint further tokens.
func (h *AccountPATHandler) Issue(c *gin.Context) {
	caller := restCaller(c)
	var req issueAccountPATRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeUnparsed(c, h.ops.IssuePAT.Check(c.Request.Context(), caller, nil), http.StatusBadRequest, gin.H{"error": "invalid body"})
		return
	}
	res, err := h.ops.IssuePAT.Do(c.Request.Context(), caller, &operations.IssuePATRequest{
		Name: req.Name, Description: req.Description, Scopes: req.Scopes, TTLSeconds: req.TTLSeconds, MCP: req.MCP,
	})
	if err != nil {
		writeOpJSONError(c, err)
		return
	}
	c.JSON(http.StatusCreated, issueAccountPATResponse{
		TokenID:   res.PAT.TokenID,
		Token:     res.Token,
		Name:      res.PAT.Name,
		Scopes:    res.PAT.Scopes,
		CreatedAt: res.PAT.CreatedAt,
		ExpiresAt: res.PAT.ExpiresAt,
	})
}

// List handles GET /api/v1/account/pat?include_revoked=bool: the
// caller's own tokens.
func (h *AccountPATHandler) List(c *gin.Context) {
	res, err := h.ops.ListPATs.Do(c.Request.Context(), restCaller(c),
		&operations.ListPATsRequest{IncludeRevoked: c.Query("include_revoked") == "true"})
	if err != nil {
		writeOpJSONError(c, err)
		return
	}
	out := make([]accountPATListItem, 0, len(res.Tokens))
	for _, pt := range res.Tokens {
		out = append(out, toAccountPATListItem(pt))
	}
	c.JSON(http.StatusOK, gin.H{"tokens": out})
}

// Get handles GET /api/v1/account/pat/:tid: one of the caller's
// tokens; anyone else's is "not found".
func (h *AccountPATHandler) Get(c *gin.Context) {
	pat, err := h.ops.GetPAT.Do(c.Request.Context(), restCaller(c), &operations.PATRequest{TokenID: c.Param("tid")})
	if err != nil {
		writeOpJSONError(c, err)
		return
	}
	c.JSON(http.StatusOK, toAccountPATListItem(pat))
}

// ListMyPermissions handles GET /api/v1/account/permissions: every
// permission the caller holds somewhere (global role and project
// roles), which is what a token they issue may carry. The issue dialog
// offers exactly these scopes.
func (h *AccountPATHandler) ListMyPermissions(c *gin.Context) {
	res, err := h.ops.ListMyPermissions.Do(c.Request.Context(), restCaller(c), nil)
	if err != nil {
		writeOpJSONError(c, err)
		return
	}
	perms := res.Permissions
	if perms == nil {
		perms = []string{}
	}
	c.JSON(http.StatusOK, gin.H{"permissions": perms})
}

type permissionAccess struct {
	Slug        string `json:"slug"`
	Description string `json:"description"`
	Held        bool   `json:"held"`
}

// Access handles GET /api/v1/account/access?project=<id>: every
// permission and whether the caller may use it, on the server and in the
// project. A UI offers what is held; each request is checked again.
func (h *AccountPATHandler) Access(c *gin.Context) {
	res, err := h.ops.GetAccess.Do(c.Request.Context(), restCaller(c), &operations.AccessRequest{Project: c.Query("project")})
	if err != nil {
		writeOpJSONError(c, err)
		return
	}
	out := make([]permissionAccess, len(res.Permissions))
	for i, p := range res.Permissions {
		out[i] = permissionAccess(p)
	}
	c.JSON(http.StatusOK, gin.H{"permissions": out})
}

// Revoke handles DELETE /api/v1/account/pat/:tid. Idempotent, and 204
// for a token that is missing or someone else's too, so existence does
// not leak.
func (h *AccountPATHandler) Revoke(c *gin.Context) {
	_, err := h.ops.RevokePAT.Do(c.Request.Context(), restCaller(c), &operations.PATRequest{TokenID: c.Param("tid")})
	if err != nil && !operations.ObjectMissing(err, operations.PersonalPAT) {
		writeOpJSONError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// RegisterV1AccountPATRoutes mounts the user-self PAT routes and the
// /api/v1/account/permissions and /access reflectors behind RequireAuth. The
// operations enforce "browser session only" on POST and ownership on
// GET / DELETE.
func RegisterV1AccountPATRoutes(engine *gin.Engine, h *AccountPATHandler, rbac *RBAC) {
	auth := engine.Group("/api/v1/account").Use(rbac.RequireAuth())
	auth.GET("/permissions", h.ListMyPermissions)
	auth.GET("/access", h.Access)
	g := engine.Group("/api/v1/account/pat")
	g.Use(rbac.RequireAuth())
	{
		g.POST("", h.Issue)
		g.GET("", h.List)
		g.GET("/:tid", h.Get)
		g.DELETE("/:tid", h.Revoke)
	}
}
