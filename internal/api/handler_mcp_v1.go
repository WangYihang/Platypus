package api

import (
	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/mcpserver"
	"github.com/WangYihang/Platypus/internal/operations"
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
