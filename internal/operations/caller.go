package operations

import "github.com/WangYihang/Platypus/internal/authz"

// Origin names the transport a call came through.
type Origin string

// Origins.
const (
	OriginREST Origin = "rest"
	OriginMCP  Origin = "mcp"
	// OriginSchedule: the server acting for the creator of a schedule
	// when it fires.
	OriginSchedule Origin = "schedule"
)

// bounded reports whether results for this origin must be bounded in
// size (file contents, command output, list lengths). REST keeps the
// unbounded behaviour its clients were built against; a model's
// context window is not.
func (o Origin) bounded() bool { return o != OriginREST }

// auditsReads reports whether metadata reads (listing projects, hosts,
// processes) are recorded in the activity log for this origin. The web
// UI polls them every few seconds over REST, which would flood the
// log; calls from an AI agent are all recorded.
func (o Origin) auditsReads() bool { return o != OriginREST }

// Caller is who is calling and through what: the authenticated
// principal plus transport details for the audit row. Adapters build
// it after authenticating; operations never look at the transport.
type Caller struct {
	authz.Principal
	Origin Origin
	// Client names the calling program, e.g. an MCP client's
	// "name/version" from its handshake.
	Client    string
	IP        string
	UserAgent string
	RequestID string
	// SignInProof stands in for the password where that is asked for again, if
	// this edition knows such proofs (signin.Hooks.Confirm).
	SignInProof string
	// Confirmation is the receipt of an answer a few minutes ago
	// (internal/confirmation), for what takes one: see confirmForTokens.
	Confirmation string
	// MaskInventoryValues hides every environment variable value from
	// this caller, whatever its inventory:secrets permission. The MCP
	// adapter sets it unless the server runs with
	// --mcp-allow-secret-values, so values do not reach a model
	// provider by default.
	MaskInventoryValues bool
}

// asking is c for an operation's Check that only shows what c might do.
func (c *Caller) asking() *Caller {
	asks := *c
	asks.Asking = true
	return &asks
}

// rateKey is the rate-limit bucket of the caller: per user, shared
// with the HTTP RPC middleware so both transports draw on one budget.
func (c *Caller) rateKey() string {
	if c.UserID == "" {
		return ""
	}
	return "user:" + c.UserID
}
