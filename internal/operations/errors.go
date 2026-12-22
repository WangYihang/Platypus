package operations

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/WangYihang/Platypus/internal/authz"
)

// Kind classifies an operation error. Adapters map kinds to their own
// status codes; HTTPStatus is the canonical HTTP mapping.
type Kind int

// Error kinds.
const (
	KindInternal Kind = iota
	KindInvalidArgument
	KindUnauthenticated
	KindForbidden
	KindNotFound
	KindConflict
	KindRateLimited
	// KindOffline: the target host's agent is not connected.
	KindOffline
	// KindUnsupported: the agent or server build cannot do this.
	KindUnsupported
	// KindUpstream: the agent call failed or the agent reported an
	// error.
	KindUpstream
	KindTimeout
	// KindUnavailable: a server subsystem the operation needs is not
	// configured (e.g. the PKI without its key), or too busy.
	KindUnavailable
)

var kindNames = map[Kind]string{
	KindInternal:        "internal",
	KindInvalidArgument: "invalid_argument",
	KindUnauthenticated: "unauthenticated",
	KindForbidden:       "forbidden",
	KindNotFound:        "not_found",
	KindConflict:        "conflict",
	KindRateLimited:     "rate_limited",
	KindOffline:         "offline",
	KindUnsupported:     "unsupported",
	KindUpstream:        "upstream",
	KindTimeout:         "timeout",
	KindUnavailable:     "unavailable",
}

func (k Kind) String() string { return kindNames[k] }

// Error is the typed error every operation returns. Msg is safe to
// show the caller; Err, when set, is the underlying cause.
type Error struct {
	Kind Kind
	Msg  string
	Err  error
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

// KindOf returns err's Kind: the kind of the *Error it wraps,
// KindTimeout for a deadline, KindInternal otherwise.
func KindOf(err error) Kind {
	var e *Error
	if errors.As(err, &e) {
		return e.Kind
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return KindTimeout
	}
	return KindInternal
}

// HTTPStatus is the canonical HTTP status for err.
func HTTPStatus(err error) int {
	switch KindOf(err) {
	case KindInvalidArgument:
		return http.StatusBadRequest
	case KindUnauthenticated:
		return http.StatusUnauthorized
	case KindForbidden:
		return http.StatusForbidden
	case KindNotFound, KindOffline:
		return http.StatusNotFound
	case KindConflict:
		return http.StatusConflict
	case KindRateLimited:
		return http.StatusTooManyRequests
	case KindUnsupported:
		return http.StatusNotImplemented
	case KindUpstream:
		return http.StatusBadGateway
	case KindTimeout:
		return http.StatusGatewayTimeout
	case KindUnavailable:
		return http.StatusServiceUnavailable
	default:
		return http.StatusInternalServerError
	}
}

// Refused reports whether err refused the call before the operation
// ran: no caller, a denial, a resource that could not be resolved, or
// an exhausted rate limit.
// HTTP adapters answer these the way the route middleware they
// replace did (a JSON {"error": ...} body), whatever body the route
// uses for its other errors.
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
