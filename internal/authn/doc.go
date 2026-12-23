// Package authn turns a credential off the wire into a Principal, and nothing
// more: internal/authz decides what it may do, inside internal/operations.
//
// Users have an opaque token (a session pst_ or a personal access token pat_,
// TokenVerifier) or a WebSocket ticket (Tickets). Agents have the certificate
// they prove in the link handshake (AgentVerifier), or redeem an enrollment
// token (internal/enrollment). An agent is never a user.
package authn
