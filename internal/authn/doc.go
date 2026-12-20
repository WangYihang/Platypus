// Package authn is the server's authentication layer: it turns a
// credential off the wire into an authenticated principal, and nothing
// more. What the principal may then do is internal/authz's decision,
// taken inside the operation layer (internal/operations).
//
// Users authenticate with an opaque token (a browser session pst_ or a
// personal access token pat_, TokenVerifier), or a WebSocket ticket
// traded for one (Tickets). Agents authenticate with the certificate
// they prove in the link handshake (AgentVerifier, trusting one
// project's CA through CAPool), or by redeeming an enrollment token
// (internal/enrollment). Both kinds end up as a Principal of their
// own: an agent is never a user.
//
// The HTTP adapter (internal/api) calls this package from its
// authentication middleware and handlers; it reaches storage only
// through here and through operations.
package authn
