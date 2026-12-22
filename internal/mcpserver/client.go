package mcpserver

import (
	"context"
	"strings"
	"unicode"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/WangYihang/Platypus/internal/operations"
)

// maxClientName bounds the name a client gives itself, in characters.
const maxClientName = 100

// clientName is info as "name/version", cut and without control
// characters: whoever connects chooses it. "" when it has no name.
func clientName(info *mcp.Implementation) string {
	if info == nil || info.Name == "" {
		return ""
	}
	name := info.Name
	if info.Version != "" {
		name += "/" + info.Version
	}
	return cleanName(name)
}

func cleanName(name string) string {
	name = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, name))
	if r := []rune(name); len(r) > maxClientName {
		name = string(r[:maxClientName])
	}
	return name
}

// infoOf is what the client says it is: in the handshake, or, since
// protocol 2026-07-28, which has none, with every request.
func infoOf(req mcp.Request) *mcp.Implementation {
	if p, ok := req.GetParams().(*mcp.InitializeParams); ok && p != nil {
		return p.ClientInfo
	}
	if r, ok := req.(interface{ ClientInfo() *mcp.Implementation }); ok {
		return r.ClientInfo()
	}
	return nil
}

// noteConnections tells opts.Connected about each client that connects
// or lists the tools, which every client does on start. Tool calls are
// left out: they are in the activity log, and there are many.
func noteConnections(connected func(ctx context.Context, tokenID, client string, sure bool)) mcp.Middleware {
	return func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			res, err := next(ctx, method, req)
			switch method {
			case "initialize", "server/discover", "tools/list":
			default:
				return res, err
			}
			if c := baseCaller(req.GetExtra()); err == nil && c != nil && c.TokenID != "" {
				if name := clientName(infoOf(req)); name != "" {
					connected(ctx, c.TokenID, name, true)
				} else if name := cleanName(c.UserAgent); name != "" {
					connected(ctx, c.TokenID, name, false)
				} else {
					connected(ctx, c.TokenID, "unknown client", false)
				}
			}
			return res, err
		}
	}
}

// baseCaller is the authenticated caller NewHandler put on the request.
func baseCaller(extra *mcp.RequestExtra) *operations.Caller {
	if extra == nil || extra.TokenInfo == nil {
		return nil
	}
	c, _ := extra.TokenInfo.Extra[callerExtra].(*operations.Caller)
	return c
}
