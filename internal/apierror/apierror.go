// Package apierror is the error answer of the HTTP API: one JSON
// shape with a stable code, the list of codes, and the one function that
// writes it. See docs/design/error-codes.md.
package apierror

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// Code says what went wrong, for programs. A code is never renamed or
// given another meaning within a major version.
type Code string

// General codes. The comments are the descriptions in the API spec.
const (
	CodeInternal            Code = "internal"              // The server failed. Its log says why.
	CodeInvalidArgument     Code = "invalid_argument"      // The request is malformed or a value is not allowed.
	CodeUnauthenticated     Code = "unauthenticated"       // No valid session or access token.
	CodeForbidden           Code = "forbidden"             // The role or the token does not allow this.
	CodeNotFound            Code = "not_found"             // It does not exist, or the caller may not know that it does.
	CodeOffline             Code = "offline"               // The host's agent is not connected.
	CodeCanceled            Code = "canceled"              // Somebody canceled the transfer.
	CodeRequestTimeout      Code = "request_timeout"       // The request body did not arrive in time.
	CodeConflict            Code = "conflict"              // The current state does not allow this.
	CodeGone                Code = "gone"                  // It existed and was removed for good.
	CodeTooLarge            Code = "too_large"             // The request is larger than the server accepts.
	CodeRangeNotSatisfiable Code = "range_not_satisfiable" // The requested byte range is outside the file.
	CodeRateLimited         Code = "rate_limited"          // Too many requests.
	CodeUnsupported         Code = "unsupported"           // The agent is too old for this, or its system cannot do it.
	CodeUpstream            Code = "upstream"              // The agent or another service failed or reported an error.
	CodeUnavailable         Code = "unavailable"           // The server is too busy or is stopping.
	CodeNotConfigured       Code = "not_configured"        // The server is not set up for this.
	CodeTimeout             Code = "timeout"               // No answer in time.
)

// Codes that say more than a general one, where a client acts on it.
const (
	CodeSessionRequired          Code = "session_required"             // An access token cannot do this. Sign in with a password.
	CodeConfirmationRequired     Code = "confirmation_required"        // The password of the account, or a code of its second factor, is missing or wrong (reason).
	CodeChangedMeanwhile         Code = "changed_meanwhile"            // Somebody saved it after it was read (If-Match).
	CodeAlreadyExists            Code = "already_exists"               // The name is taken.
	CodeAlreadyRunning           Code = "already_running"              // Such a job is running already (active_job_id).
	CodeNeedsAgentUpgrade        Code = "needs_agent_upgrade"          // The agent is too old for this plugin or job (missing).
	CodeUnsupportedPlugin        Code = "unsupported_plugin"           // No agent can run this plugin (missing).
	CodePublisherNotTrusted      Code = "publisher_not_trusted"        // The server does not trust the plugin's publisher (key_id).
	CodePublisherKeyConflict     Code = "publisher_key_conflict"       // The server knows this key id with another key (key_id).
	CodeScopeChangeNeedsApproval Code = "scope_change_needs_approval"  // The plugin asks for more than before (scope_change).
	CodeBuildChanged             Code = "build_changed"                // The marketplace now gives other files than those approved (build_sha256).
	CodeManifestNotSigned        Code = "manifest_not_signed"          // The plugin's signature does not cover plugin.yaml.
	CodePluginNotInstalled       Code = "plugin_not_installed"         // The host lacks the plugin that does this (plugin_id).
	CodeHostPreparing            Code = "host_preparing"               // The host has just connected and its plugins are still being installed. Nothing was done.
	CodeNotRun                   Code = "not_run"                      // The host could not run the command, such as when there is no such program.
	CodeWouldDelete              Code = "would_delete"                 // A stop would delete this container. Send it again with delete.
	CodeUploadPosition           Code = "upload_position"              // The upload is at another place (upload).
	CodeNoSpace                  Code = "no_space"                     // The host's disk has no room for it.
	CodeCannotSave               Code = "cannot_save"                  // The server cannot store anything: its disk is full, or its database cannot be written.
	CodeHostUser                 Code = "host_user_unavailable"        // The host cannot run it as the user that the role names. It did not run.
	CodeSecondFactorRequired     Code = "second_factor_required"       // The password is right; a code of the second factor is needed too (methods, reason).
	CodeSecondFactorSetup        Code = "second_factor_setup_required" // The user must set up a second factor before anything else.
	CodeDisplayEnded             Code = "display_ended"                // The link of this display does not work, or not any more.
)

// Info is what a code means to a client.
type Info struct {
	Code   Code
	Status int
	// Retry says whether sending the same request again can help.
	Retry string
}

// Codes lists every code once, by status.
var Codes = []Info{
	{CodeInvalidArgument, http.StatusBadRequest, "no"},
	{CodeManifestNotSigned, http.StatusBadRequest, "after signing the plugin again"},
	{CodeUnauthenticated, http.StatusUnauthorized, "after signing in"},
	{CodeSecondFactorRequired, http.StatusUnauthorized, "with a code; programs use an access token"},
	{CodeForbidden, http.StatusForbidden, "no"},
	{CodeSessionRequired, http.StatusForbidden, "after signing in"},
	{CodeConfirmationRequired, http.StatusForbidden, "with account_password, and code if the answer has a reason"},
	{CodeSecondFactorSetup, http.StatusForbidden, "after setting one up on the account page"},
	{CodeDisplayEnded, http.StatusForbidden, "with a new link"},
	{CodeNotFound, http.StatusNotFound, "no"},
	{CodeOffline, http.StatusNotFound, "once the host is back"},
	{CodeCanceled, http.StatusRequestTimeout, "no"},
	{CodeRequestTimeout, http.StatusRequestTimeout, "yes"},
	{CodeConflict, http.StatusConflict, "no"},
	{CodeChangedMeanwhile, http.StatusConflict, "after reading it again"},
	{CodeAlreadyExists, http.StatusConflict, "no"},
	{CodeAlreadyRunning, http.StatusConflict, "once that job has ended"},
	{CodeNeedsAgentUpgrade, http.StatusConflict, "after upgrading the agent"},
	{CodeHostUser, http.StatusConflict, "after changing the host or the role"},
	{CodeNotRun, http.StatusConflict, "after changing the command"},
	{CodeUnsupportedPlugin, http.StatusConflict, "no"},
	{CodePublisherNotTrusted, http.StatusConflict, "after trusting the key"},
	{CodePublisherKeyConflict, http.StatusConflict, "no"},
	{CodeScopeChangeNeedsApproval, http.StatusConflict, "with the approval"},
	{CodeBuildChanged, http.StatusConflict, "after reviewing the plugin again"},
	{CodeWouldDelete, http.StatusConflict, "with delete, if it may be deleted"},
	{CodeUploadPosition, http.StatusConflict, "from the position in the answer"},
	{CodeGone, http.StatusGone, "no"},
	{CodeTooLarge, http.StatusRequestEntityTooLarge, "no"},
	{CodeRangeNotSatisfiable, http.StatusRequestedRangeNotSatisfiable, "no"},
	{CodeRateLimited, http.StatusTooManyRequests, "after Retry-After"},
	{CodeInternal, http.StatusInternalServerError, "reads only"},
	{CodeUnsupported, http.StatusNotImplemented, "after upgrading the agent"},
	{CodeUpstream, http.StatusBadGateway, "reads only: a change may have happened"},
	{CodePluginNotInstalled, http.StatusBadGateway, "after installing the plugin"},
	{CodeUnavailable, http.StatusServiceUnavailable, "yes, after a pause"},
	{CodeHostPreparing, http.StatusServiceUnavailable, "yes, after a few seconds"},
	{CodeNotConfigured, http.StatusServiceUnavailable, "no: ask whoever runs the server"},
	{CodeTimeout, http.StatusGatewayTimeout, "reads only: a change may have happened"},
	{CodeNoSpace, http.StatusInsufficientStorage, "after making room"},
	{CodeCannotSave, http.StatusInsufficientStorage, "once the server can save again"},
}

var statuses = func() map[Code]int {
	m := make(map[Code]int, len(Codes))
	for _, i := range Codes {
		m[i.Code] = i.Status
	}
	return m
}()

// Status is the HTTP status of c; 500 for a code that is not in Codes.
func (c Code) Status() int {
	if s, ok := statuses[c]; ok {
		return s
	}
	return http.StatusInternalServerError
}

func (c Code) String() string { return string(c) }

// InternalText is all a client learns about an internal error: its text
// could hold a path or a query. The cause belongs in the log.
const InternalText = "internal server error; the server's log has the details"

// CannotSaveText is all a client learns about a server that cannot store
// anything: the error is one of the database.
const CannotSaveText = "the server cannot save anything now: its disk is full, or its database cannot be written"

// Body is the answer to every failed request. Some codes add fields
// beside these two, in a type that embeds Body.
type Body struct {
	// Error says what went wrong, for people. It may change.
	Error string `json:"error"`
	// Code says it for programs, and is stable.
	Code Code `json:"code"`
}

func (b Body) base() Body { return b }

// Answer is a Body, or a struct that embeds one.
type Answer interface{ base() Body }

// Write ends the request with an error. The text of an internal error is
// always InternalText, whatever text is: log the cause before. That of
// CodeCannotSave is CannotSaveText.
func Write(c *gin.Context, code Code, text string) {
	WriteBody(c, New(code, text))
}

// New is the Body for code.
func New(code Code, text string) Body {
	switch code {
	case CodeInternal:
		text = InternalText
	case CodeCannotSave:
		text = CannotSaveText
	}
	return Body{Error: text, Code: code}
}

// WriteBody is Write for an answer with fields of its own; its Body is
// from New. An answer that has begun is only ended.
func WriteBody(c *gin.Context, a Answer) {
	if c.Writer.Written() {
		c.Abort()
		return
	}
	// Set for the answer that failed.
	c.Writer.Header().Del("Content-Encoding")
	c.Writer.Header().Del("Content-Length")
	c.Writer.Header().Del("Content-Type")
	c.AbortWithStatusJSON(a.base().Code.Status(), a)
}
