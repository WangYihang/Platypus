// Package operations is the server's core operation layer: every
// thing the server does on a caller's behalf is a plain Go function
// with a typed request and result, defined once here and exposed by
// thin adapters (the HTTP API in internal/api, MCP in
// internal/mcpserver, later a CLI or the desktop app).
//
// An operation is declared with define: a Spec (name, required
// authz.Action, side-effect class, rate limiting, audit action) and a
// Run function holding only the business logic. define wraps Run once
// in a fixed interceptor chain:
//
//	trace → audit → authorize → rate limit → Run
//
// (audit outside authorize, so refused calls are recorded too)
//
// The authorize interceptor is mandatory: define panics on a Spec
// without an Action, and the chain cannot be built without it. It
// resolves the operation's resource from the request (the request
// type implements Scoped) and calls authz.Authorizer.Authorize, so no
// operation carries authorization code of its own and no transport
// can skip it.
//
// Adapters only authenticate: they build a Caller (principal plus
// transport origin), call Op.Do and map *Error to their own status
// codes (HTTPStatus gives the canonical HTTP mapping).
//
// See docs/contributing/operations.md for adding an operation.
package operations
