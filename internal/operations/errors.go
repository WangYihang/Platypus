package operations

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
)

// Kind is an error's code. The Kind... names stand for the general codes
// until every branch in flight is merged (#547); the more precise codes
// have no such name.
type Kind = apierror.Code

// The general codes.
const (
	KindInternal        = apierror.CodeInternal
	KindInvalidArgument = apierror.CodeInvalidArgument
	KindUnauthenticated = apierror.CodeUnauthenticated
	KindForbidden       = apierror.CodeForbidden
	KindNotFound        = apierror.CodeNotFound
	KindConflict        = apierror.CodeConflict
	KindRateLimited     = apierror.CodeRateLimited
	KindOffline         = apierror.CodeOffline
	KindUnsupported     = apierror.CodeUnsupported
	KindUpstream        = apierror.CodeUpstream
	KindTimeout         = apierror.CodeTimeout
	KindUnavailable     = apierror.CodeUnavailable
)

// Error is the typed error every operation returns. Msg is for the
// caller, except that of an internal error (PublicText); Err, when set, is
// the underlying cause. RetryAfter is set only where the server knows when
// the same call can succeed.
type Error struct {
	Kind Kind
	Msg  string
	Err  error

	RetryAfter time.Duration

	// refused marks an error from before the operation ran:
	// authentication, authorization or the resolution of the resource.
	refused bool
}

func (e *Error) Error() string { return e.Msg }
func (e *Error) Unwrap() error { return e.Err }

// Errorf builds an *Error of kind k.
func Errorf(k Kind, format string, args ...any) *Error {
	return &Error{Kind: k, Msg: fmt.Sprintf(format, args...)}
}

// PluginNotInstalled is the cause of an AgentError: the host lacks the
// plugin that would do the work.
type PluginNotInstalled struct{ PluginID string }

func (e *PluginNotInstalled) Error() string { return CodePluginNotInstalled + ": " + e.PluginID }

// AgentError is the error for text an agent answered with: that it lacks
// the plugin, else a failure upstream. Agents say so only in the text.
func AgentError(text string) *Error {
	if _, rest, ok := strings.Cut(text, CodePluginNotInstalled+": "); ok {
		if id := strings.FieldsFunc(rest, func(r rune) bool { return r == ' ' || r == ',' || r == ';' || r == '"' || r == ')' || r == '\n' }); len(id) > 0 {
			return &Error{Kind: apierror.CodePluginNotInstalled, Msg: text, Err: &PluginNotInstalled{PluginID: id[0]}}
		}
	}
	return Errorf(KindUpstream, "%s", text)
}

// KindOf returns err's Kind: the kind of the *Error it wraps,
// KindTimeout for a deadline, KindInternal otherwise.
func KindOf(err error) Kind {
	var e *Error
	if errors.As(err, &e) && e.Kind != "" {
		return e.Kind
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return KindTimeout
	}
	return KindInternal
}

// HTTPStatus is the HTTP status for err.
func HTTPStatus(err error) int { return KindOf(err).Status() }

// PublicText is what a caller may read about err: its message, but
// nothing about an internal error, whose cause is for the log.
func PublicText(err error) string { return apierror.New(KindOf(err), err.Error()).Error }

// Refused reports whether err refused the call before the operation
// ran: no caller, a denial, a resource that could not be resolved, or
// an exhausted rate limit.
func Refused(err error) bool {
	var e *Error
	return errors.As(err, &e) && e.refused
}

// refuse marks err as a refusal (see Refused).
func refuse(err error) error {
	var e *Error
	if !errors.As(err, &e) {
		e = &Error{Kind: KindInternal, Msg: err.Error(), Err: err}
	}
	cp := *e
	cp.refused = true
	return &cp
}

// fromAuthz turns an authz denial into an *Error.
func fromAuthz(err error) error {
	var d *authz.Denied
	if !errors.As(err, &d) {
		return &Error{Kind: KindInternal, Msg: "authorization lookup", Err: err}
	}
	switch {
	case errors.Is(err, authz.ErrUnauthenticated):
		return &Error{Kind: KindUnauthenticated, Msg: d.Msg, Err: err}
	case errors.Is(err, authz.ErrNotFound):
		return &Error{Kind: KindNotFound, Msg: d.Msg, Err: err}
	default:
		return &Error{Kind: KindForbidden, Msg: d.Msg, Err: err}
	}
}
