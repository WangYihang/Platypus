package api

import (
	"context"
	"crypto/tls"
	"errors"
	"net/http"
	"time"
)

// longestPause: a longer one is left to the caller, as Error.RetryAfter.
const longestPause = time.Minute

// pauseBefore says whether a call that failed with err may be sent again, and
// after which pause. What may be repeated is in docs/api.md; a change that may
// have happened is not.
func pauseBefore(attempt int, method string, err error) (time.Duration, bool) {
	pause := time.Second << min(attempt, 6)
	e, answered := errors.AsType[*Error](err)
	if !answered {
		return pause, method == http.MethodGet && !isFinal(err)
	}
	if e.RetryAfter > 0 {
		pause = e.RetryAfter
	}
	return pause, pause <= longestPause && mayRepeat(method, e)
}

func mayRepeat(method string, e *Error) bool {
	switch e.Code {
	case CodeRateLimited, CodeUnavailable, CodeHostPreparing, CodeRequestTimeout:
		return true // the server did nothing
	case "": // a proxy, while the server restarts
		return method == http.MethodGet && (e.Status == http.StatusBadGateway ||
			e.Status == http.StatusServiceUnavailable || e.Status == http.StatusGatewayTimeout ||
			e.Status == http.StatusTooManyRequests || e.Status == http.StatusRequestTimeout)
	}
	return false
}

// isFinal: it was given up, or the certificate is not trusted.
func isFinal(err error) bool {
	_, untrusted := errors.AsType[*tls.CertificateVerificationError](err)
	return untrusted || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}

// waiter pauses, or ends early with the error of ctx.
type waiter func(ctx context.Context, d time.Duration) error

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
