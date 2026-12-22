package api

import (
	"context"
	"net/http"
	"slices"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/mcpserver"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/storage"
)

// MCPPath is where the MCP server answers.
const MCPPath = "/api/v1/mcp"

// RegisterMCPRoutes mounts the MCP server (Streamable HTTP,
// stateless) at /api/v1/mcp. The route only authenticates — the same
// bearer check as every other API route, so personal access tokens
// work — and hands the caller to the MCP adapter; authorization, rate
// limits and the activity log are the operation layer's, as for the
// HTTP routes.
func RegisterMCPRoutes(engine *gin.Engine, links *core.AgentLinkService, rbac *RBAC, opts mcpserver.Options) {
	ops := operations.New(operations.Deps{DB: rbac.storage, Links: links, Limiter: rbac.RPCThrottle(), Marketplace: marketplaceCache(rbac.storage)})
	opts.Connected = func(ctx context.Context, tokenID, client string, sure bool) {
		if err := rbac.storage.AuthTokens().SetMCPClient(ctx, tokenID, client, !sure); err != nil {
			log.L.Warn("mcp_client_not_recorded", "token_id", tokenID, "error", err.Error())
		}
	}
	h := mcpserver.NewHandler(ops, opts)
	serve := func(c *gin.Context) {
		caller := restCaller(c)
		if caller == nil {
			abortUnauthorized(c, "no principal on context")
			return
		}
		caller.Origin = operations.OriginMCP
		c.Request = c.Request.WithContext(mcpserver.WithCaller(c.Request.Context(), caller))
		h.ServeHTTP(c.Writer, c.Request)
	}
	for _, m := range []string{"GET", "POST", "DELETE"} {
		engine.Handle(m, MCPPath, rbac.RequireAuth(), serve)
	}
}

// MCPOffer is how the server is set up for AI agents.
type MCPOffer struct {
	Enabled bool
	Options mcpserver.Options
	// URL is the server's address for clients when the operator set one
	// (--web-url), else "".
	URL string
	// CAPEM is the certificate clients have to trust, or "".
	CAPEM string
}

type mcpPermission struct {
	Slug        string `json:"slug"`
	Resource    string `json:"resource"`
	Description string `json:"description"`
	// Held says whether the caller's role includes it in some project.
	Held bool `json:"held"`
	// Setting is the server option its tools need, if any; On says
	// whether that is on.
	Setting string `json:"setting,omitempty"`
	On      bool   `json:"on"`
}

type mcpPreset struct {
	ID     string   `json:"id" enums:"look,read,run"`
	Scopes []string `json:"scopes"`
}

type mcpSettings struct {
	Exec         bool `json:"exec"`
	Actions      bool `json:"actions"`
	SecretValues bool `json:"secret_values"`
}

type mcpInfoResponse struct {
	Enabled bool `json:"enabled"`
	// URL is set when the operator gave the server a --web-url.
	URL string `json:"url,omitempty"`
	// CAPEM is the certificate a client has to trust besides those of
	// its system; absent when they are enough.
	CAPEM       string          `json:"ca_pem,omitempty"`
	Settings    mcpSettings     `json:"settings"`
	Permissions []mcpPermission `json:"permissions"`
	// Presets go from least to most access; each includes the one before.
	Presets []mcpPreset `json:"presets"`
}

type mcpInfoHandler struct {
	rbac  *RBAC
	ops   *operations.Service
	offer MCPOffer
}

// RegisterMCPInfoRoute mounts what the page that connects AI agents asks
// for (#550). It is there with MCP off too, to say so.
func RegisterMCPInfoRoute(engine *gin.Engine, rbac *RBAC, offer MCPOffer) {
	h := &mcpInfoHandler{rbac: rbac, ops: operations.New(operations.Deps{DB: rbac.storage}), offer: offer}
	engine.GET("/api/v1/account/mcp", rbac.RequireAuth(), h.get)
}

// get handles GET /api/v1/account/mcp. The settings are no secret: the
// list of tools shows them to anybody with a token.
//
// @Summary     What this server offers AI agents over MCP
// @Description The server's MCP settings, the permissions the tools need and whether the caller holds them, and presets of them.
// @Tags        account
// @Produce     json
// @Success     200 {object} mcpInfoResponse
// @Failure     401 {object} map[string]string
// @Security    BearerAuth
// @Router      /api/v1/account/mcp [get]
func (h *mcpInfoHandler) get(c *gin.Context) {
	held, err := h.ops.ListMyPermissions.Do(c.Request.Context(), restCaller(c), nil)
	if err != nil {
		writeOpJSONError(c, err)
		return
	}
	known, err := h.rbac.storage.Permissions().List(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "list permissions"})
		return
	}
	o := h.offer.Options
	res := mcpInfoResponse{
		Enabled: h.offer.Enabled, URL: h.offer.URL, CAPEM: h.offer.CAPEM,
		Settings: mcpSettings{Exec: o.AllowExec, Actions: o.AllowActions, SecretValues: o.AllowSecretValues},
	}
	for _, p := range mcpserver.Permissions(h.ops, o) {
		out := mcpPermission{Slug: p.Slug, Held: slices.Contains(held.Permissions, p.Slug), Setting: p.Setting, On: p.On}
		if i := slices.IndexFunc(known, func(k *storage.Permission) bool { return k.Slug == p.Slug }); i >= 0 {
			out.Resource, out.Description = known[i].Resource, known[i].Description
		}
		res.Permissions = append(res.Permissions, out)
	}
	for _, p := range mcpserver.Presets(h.ops) {
		res.Presets = append(res.Presets, mcpPreset{ID: p.ID, Scopes: p.Scopes})
	}
	c.JSON(http.StatusOK, res)
}
