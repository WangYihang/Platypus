package operations

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/hostuser"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Error is the typed error every operation returns. Msg is for the
// caller, except that of an internal error (PublicText); Err, when set, is
// the underlying cause. RetryAfter is set only where the server knows when
// the same call can succeed.
type Error struct {
	Kind apierror.Code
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
func Errorf(k apierror.Code, format string, args ...any) *Error {
	return &Error{Kind: k, Msg: fmt.Sprintf(format, args...)}
}

// PluginNotInstalled is the cause of an AgentError: the host lacks the
// plugin that would do the work.
type PluginNotInstalled struct{ PluginID string }

func (e *PluginNotInstalled) Error() string { return CodePluginNotInstalled + ": " + e.PluginID }

// AgentError is the error for text an agent answered with: that it lacks
// the plugin, else a failure upstream. Agents say so only in the text, which
// can be as long as a frame and is cut.
func AgentError(text string) *Error {
	text = string(clipUTF8([]byte(text), maxStoredText))
	if _, rest, ok := strings.Cut(text, CodePluginNotInstalled+": "); ok {
		if id := strings.FieldsFunc(rest, func(r rune) bool { return r == ' ' || r == ',' || r == ';' || r == '"' || r == ')' || r == '\n' }); len(id) > 0 {
			return &Error{Kind: apierror.CodePluginNotInstalled, Msg: text, Err: &PluginNotInstalled{PluginID: id[0]}}
		}
	}
	if _, why, ok := strings.Cut(text, hostuser.CodeCannotSwitch+": "); ok {
		return Errorf(apierror.CodeHostUser, "%s", why)
	}
	return Errorf(apierror.CodeUpstream, "%s", text)
}

// Upstream is the error for what failed on the way to an agent, or that the
// agent refused.
func Upstream(what string, err error) *Error {
	if refused := refusal(err); refused != nil {
		return refused
	}
	return &Error{Kind: apierror.CodeUpstream, Msg: what + ": " + err.Error(), Err: err}
}

// KindOf returns err's code: that of the *Error it wraps,
// apierror.CodeTimeout for a deadline, apierror.CodeInternal otherwise. An
// internal error is apierror.CodeCannotSave if the server could not store
// something.
func KindOf(err error) apierror.Code {
	var e *Error
	if errors.As(err, &e) && e.Kind != "" && e.Kind != apierror.CodeInternal {
		return e.Kind
	}
	if storage.SaveProblemOf(err) != "" {
		return apierror.CodeCannotSave
	}
	if e != nil && e.Kind != "" {
		return e.Kind
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return apierror.CodeTimeout
	}
	return apierror.CodeInternal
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

// typed makes err an *Error: one that is none, such as an error of the
// database, keeps its text for the log and gives the caller none of it.
func typed(err error) error {
	var e *Error
	if err == nil || errors.As(err, &e) {
		return err
	}
	k, msg := KindOf(err), "internal error"
	switch k {
	case apierror.CodeTimeout:
		msg = "timed out"
	case apierror.CodeCannotSave:
		msg = apierror.CannotSaveText
	}
	return &Error{Kind: k, Msg: msg, Err: err}
}

// refuse marks err as a refusal (see Refused).
func refuse(err error) error {
	var e *Error
	errors.As(typed(err), &e)
	cp := *e
	cp.refused = true
	return &cp
}

// fromAuthz turns an authz denial into an *Error.
func fromAuthz(err error) error {
	var d *authz.Denied
	if !errors.As(err, &d) {
		return &Error{Kind: apierror.CodeInternal, Msg: "authorization lookup", Err: err}
	}
	switch {
	case errors.Is(err, authz.ErrUnauthenticated):
		return &Error{Kind: apierror.CodeUnauthenticated, Msg: d.Msg, Err: err}
	case errors.Is(err, authz.ErrMustSetUp):
		return &Error{Kind: apierror.CodeSecondFactorSetup, Msg: d.Msg, Err: err}
	case errors.Is(err, authz.ErrNotFound):
		return &Error{Kind: apierror.CodeNotFound, Msg: d.Msg, Err: err}
	case errors.Is(err, authz.ErrSessionRequired):
		return &Error{Kind: apierror.CodeSessionRequired, Msg: d.Msg, Err: err}
	default:
		return &Error{Kind: apierror.CodeForbidden, Msg: d.Msg, Err: err}
	}
}
