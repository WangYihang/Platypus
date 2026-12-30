package api

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/accessdoc"
	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/operations"
)

// Every error of this package goes through writeError; the test
// TestErrorsHaveOneWriter holds that.

// errorJSON is the body of every error, unless its code adds fields.
type errorJSON = apierror.Body

// deniedJSON is the 403 body: which permission is missing, if one is.
type deniedJSON struct {
	apierror.Body
	Permission string `json:"permission,omitempty"`
	// ConfirmAt goes with confirmation_required if the answer is to go there, and
	// its receipt along with this request. Else the answer goes with the request.
	ConfirmAt string `json:"confirm_at,omitempty" example:"/api/v1/account/confirm"`
}

// problemsJSON is the 400 body for the document of a role or a token.
type problemsJSON struct {
	apierror.Body
	Problems []accessdoc.DocProblem `json:"problems,omitempty"`
}

// incompatibleJSON is the 409 body of an install the agent cannot run
// (needs_agent_upgrade, unsupported_plugin).
type incompatibleJSON struct {
	apierror.Body
	PluginID string   `json:"plugin_id"`
	Version  string   `json:"version"`
	Missing  []string `json:"missing"`
}

// supervisedJSON is the 409 body of a refused stop of an agent, with what on
// the host would start it again; it is empty for another refusal.
type supervisedJSON struct {
	apierror.Body
	Supervisor operations.AgentSupervisor `json:"supervisor"`
}

// publisherRefusedJSON is the 409 body of an install refused because of
// the key that signs the build (publisher_not_trusted,
// publisher_key_conflict).
type publisherRefusedJSON struct {
	apierror.Body
	PluginID string `json:"plugin_id"`
	Version  string `json:"version"`
	KeyID    string `json:"key_id"`
}

// scopeChangeJSON is the 409 body of an install or upgrade whose scope
// change needs approval (scope_change_needs_approval): send
// confirm_scope_change (and, to approve exactly this change,
// scope_digest = scope_change.digest).
type scopeChangeJSON struct {
	apierror.Body
	PluginID    string                  `json:"plugin_id"`
	Version     string                  `json:"version"`
	ScopeChange *operations.ScopeChange `json:"scope_change"`
}

// activeJobJSON is the 409 body of a job that runs already
// (already_running).
type activeJobJSON struct {
	apierror.Body
	ActiveJobID string `json:"active_job_id,omitempty"`
}

// pluginMissingJSON is the 502 body of a call to a plugin the host lacks
// (plugin_not_installed).
type pluginMissingJSON struct {
	apierror.Body
	PluginID string `json:"plugin_id"`
}

// secondFactorJSON is the body of a refusal over a code of the second factor.
type secondFactorJSON struct {
	apierror.Body
	// Reason is missing, wrong, used (wait for the next code), locked
	// (Retry-After) or new_code_wrong (the first code of a new app).
	Reason string `json:"reason" enums:"missing,wrong,used,locked,new_code_wrong"`
	// Methods are the ways the user has: totp, recovery_code; or passkey, to sign
	// in with that instead of the password.
	Methods []string `json:"methods"`
	// PasskeyHosts are the names of this server that the passkeys are for.
	PasskeyHosts []string `json:"passkey_hosts,omitempty"`
	// ServerTime is to compare the clock of the phone with.
	ServerTime time.Time `json:"server_time"`
	// ClockDifferenceSeconds is how far the phone is ahead, if the first code
	// of a new app tells.
	ClockDifferenceSeconds int `json:"clock_difference_seconds,omitempty"`
}

// writeError ends the request with err: its code, the status of that
// code, its text, the fields its cause adds and, where the server knows
// one, the time to try again (Retry-After). What failed inside the
// server goes to the log and not to the client.
func writeError(c *gin.Context, err error) {
	code := operations.KindOf(err)
	if code == apierror.CodeInternal {
		ctx, level := c.Request.Context(), slog.LevelError
		if errors.Is(ctx.Err(), context.Canceled) {
			level = slog.LevelInfo // the client left, which ended the work
		}
		log.L.Log(ctx, level, "api.internal_error",
			"method", c.Request.Method, "route", c.FullPath(), "error", err.Error(), "cause", causeText(err))
	}
	var e *operations.Error
	if errors.As(err, &e) && e.RetryAfter > 0 {
		c.Header("Retry-After", strconv.Itoa(int(math.Ceil(e.RetryAfter.Seconds()))))
	}
	apierror.WriteBody(c, answerFor(err, apierror.New(code, err.Error())))
}

// causeText is the text of what an operation error wraps, or "".
func causeText(err error) string {
	var e *operations.Error
	if errors.As(err, &e) && e.Err != nil {
		return e.Err.Error()
	}
	return ""
}

// answerFor adds the fields of err's cause to b.
func answerFor(err error, b errorJSON) apierror.Answer {
	var (
		incompatible *operations.PluginIncompatible
		publisher    *operations.PluginPublisherRefused
		scope        *operations.PluginScopeChangeNeedsApproval
		active       *operations.ActiveJobError
		missing      *operations.PluginNotInstalled
		position     *operations.UploadPosition
		exists       *operations.UploadTargetExists
		supervised   *operations.AgentSupervised
		problems     *accessdoc.Problems
		factor       *operations.SecondFactorRefused
		receipt      *operations.ReceiptWanted
	)
	switch {
	case authz.PermissionOf(err) != "":
		return deniedJSON{Body: b, Permission: string(authz.PermissionOf(err))}
	case errors.As(err, &receipt):
		return deniedJSON{Body: b, ConfirmAt: "/api/v1/account/confirm"}
	case errors.As(err, &problems):
		return problemsJSON{Body: b, Problems: problems.List}
	case errors.As(err, &factor):
		return secondFactorJSON{
			Body: b, Reason: factor.Reason, Methods: factor.Methods, PasskeyHosts: factor.PasskeyHosts, ServerTime: factor.ServerTime,
			ClockDifferenceSeconds: int(factor.ClockDifference.Seconds()),
		}
	case errors.As(err, &supervised):
		return supervisedJSON{Body: b, Supervisor: supervised.Supervisor}
	case errors.As(err, &incompatible):
		return incompatibleJSON{Body: b, PluginID: incompatible.PluginID, Version: incompatible.Version, Missing: incompatible.Missing}
	case errors.As(err, &publisher):
		return publisherRefusedJSON{Body: b, PluginID: publisher.PluginID, Version: publisher.Version, KeyID: publisher.KeyID}
	case errors.As(err, &scope):
		return scopeChangeJSON{Body: b, PluginID: scope.Change.PluginID, Version: scope.Change.ToVersion, ScopeChange: scope.Change}
	case errors.As(err, &active):
		return activeJobJSON{Body: b, ActiveJobID: active.JobID}
	case errors.As(err, &missing):
		return pluginMissingJSON{Body: b, PluginID: missing.PluginID}
	case errors.As(err, &position):
		return uploadPositionJSON{Body: b, Upload: position.Status}
	case errors.As(err, &exists):
		return targetExistsJSON{Body: b, Target: exists.Target}
	}
	return b
}

// writeCode is writeError for an error the handler finds itself.
func writeCode(c *gin.Context, code apierror.Code, format string, args ...any) {
	writeError(c, operations.Errorf(code, format, args...))
}

// writeDone ends a request that has nothing to return: 204, or err.
func writeDone(c *gin.Context, err error) {
	if err != nil {
		writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// badRequest refuses input the handler could not read.
func badRequest(c *gin.Context, format string, args ...any) {
	writeCode(c, apierror.CodeInvalidArgument, format, args...)
}

// upstreamError reports a failed exchange with an agent, or that the
// caller's access ended and cut it.
func upstreamError(c *gin.Context, what string, err error) {
	if accessEnded(c) {
		return
	}
	writeError(c, upstream(what, err))
}

func upstream(what string, err error) *operations.Error { return operations.Upstream(what, err) }

// accessEnded answers a request that was cut because the caller's access
// ended (openHostFiles), and reports whether that is so.
func accessEnded(c *gin.Context) bool {
	if !operations.AccessEnded(c.Request.Context()) {
		return false
	}
	writeError(c, &operations.Error{Kind: apierror.CodeCanceled, Msg: operations.ErrAccessEnded.Error(), Err: operations.ErrAccessEnded})
	return true
}

// writeCut is writeCode for a transfer that was cut: when it was because
// the caller's access ended, the answer says that instead.
func writeCut(c *gin.Context, code apierror.Code, format string, args ...any) {
	if !accessEnded(c) {
		writeCode(c, code, format, args...)
	}
}

// writeCutError is writeError for a transfer that was cut, as writeCut.
func writeCutError(c *gin.Context, err error) {
	if !accessEnded(c) {
		writeError(c, err)
	}
}

// writeUnparsed answers a request whose body could not be parsed: check
// is the operation's Check for the request's path parameters. A caller
// the operation would refuse gets that refusal, anyone else badRequest.
func writeUnparsed(c *gin.Context, check error, format string, args ...any) {
	if check != nil {
		writeError(c, check)
		return
	}
	badRequest(c, format, args...)
}
