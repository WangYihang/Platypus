// Package operations has everything the server does for a caller, each a
// function with a typed request and result. The HTTP API and MCP only
// authenticate, build a Caller, call Op.Do and map *Error to their own codes.
//
// define wraps each operation in the same chain:
//
//	trace → audit → authorize → rate limit → Run
//
// Audit comes before authorize, so that refused calls are recorded. No
// operation is without authorization: define panics on a Spec without an
// Action, and the resource comes from the request (Scoped).
//
// See docs/contributing/operations.md for adding an operation.
package operations
