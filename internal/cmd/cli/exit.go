package cli

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/alecthomas/kong"

	"github.com/WangYihang/Platypus/internal/cmd/cli/profile"
	platypus "github.com/WangYihang/Platypus/sdk/go/v2"
	"github.com/WangYihang/Platypus/sdk/go/v2/api"
)

// The exit codes; docs/command-line.md explains them.
const (
	exitFailed      = 1
	exitUsage       = 2
	exitRefused     = 3 // not signed in, or not allowed
	exitNotFound    = 4
	exitNotAll      = 5 // not on every host
	exitUnreachable = 6
	exitTaken       = 7   // another device has the terminal now
	exitInterrupted = 130 // as a shell has it for Ctrl+C
)

// usageError is a command that was written wrong.
type usageError struct{ error }

func (e usageError) Unwrap() error { return e.error }

func usagef(format string, args ...any) error { return usageError{fmt.Errorf(format, args...)} }

// exitError ends the program with code. It says nothing if err is nil: what
// went wrong is in the result already.
type exitError struct {
	code int
	err  error
}

func (e *exitError) Error() string {
	if e.err == nil {
		return fmt.Sprintf("exit code %d", e.code)
	}
	return e.err.Error()
}

func (e *exitError) Unwrap() error { return e.err }

// exitOf is the exit code for that of a program on a host. Windows has larger
// ones, of which a shell would see the last byte only: 256 is no success.
func exitOf(code int) int {
	if last := code & 0xff; last != 0 || code == 0 {
		return last
	}
	return 255
}

// report says what went wrong, if something did, and returns the exit code.
func (rc *runContext) report(err error) int {
	if err == nil {
		return 0
	}
	exit, name := classify(err)
	if e, ok := errors.AsType[*exitError](err); ok {
		exit = e.code
		if e.err == nil {
			return exit
		}
	}
	text := printable(explain(err))
	if rc.json {
		_ = json.NewEncoder(rc.errOut).Encode(map[string]string{"error": text, "code": name})
		return exit
	}
	_, _ = fmt.Fprintf(rc.errOut, "platypus-cli: %s\n", text)
	if parse, ok := errors.AsType[*kong.ParseError](err); ok {
		_, _ = fmt.Fprintf(rc.errOut, "See %s --help.\n", strings.TrimSpace("platypus-cli "+parse.Context.Command()))
	}
	return exit
}

// classify is the exit code for err and its code for programs: that of the
// API, or one of the CLI's own.
func classify(err error) (exit int, code string) {
	if e, ok := errors.AsType[*api.Error](err); ok {
		return apiExit(e.Code), string(e.Code)
	}
	if e, ok := errors.AsType[*platypus.TerminalError](err); ok {
		return terminalExit(e.Code)
	}
	if _, ok := errors.AsType[usageError](err); ok {
		return exitUsage, "usage"
	}
	if _, ok := errors.AsType[*url.Error](err); ok && !errors.Is(err, context.Canceled) {
		return exitUnreachable, "unreachable"
	}
	for _, c := range []struct {
		is   error
		exit int
		code string
	}{
		{context.Canceled, exitInterrupted, "interrupted"},
		{context.DeadlineExceeded, exitUnreachable, "unreachable"},
		{platypus.ErrNotFound, exitNotFound, "not_found"},
		{profile.ErrNone, exitNotFound, "not_found"},
		{platypus.ErrAmbiguous, exitUsage, "ambiguous"},
		{platypus.ErrFilter, exitUsage, "usage"},
		{errNotSignedIn, exitRefused, "unauthenticated"},
		{errNoTerminalSignIn, exitRefused, "session_required"},
		{errConnectionLost, exitUnreachable, "unreachable"},
	} {
		if errors.Is(err, c.is) {
			return c.exit, c.code
		}
	}
	return exitFailed, "failed"
}

func apiExit(code api.Code) int {
	switch code {
	case api.CodeUnauthenticated, api.CodeForbidden, api.CodeSessionRequired, api.CodeConfirmationRequired, api.CodeSecondFactorSetupRequired:
		return exitRefused
	case api.CodeNotFound:
		return exitNotFound
	case api.CodeOffline:
		return exitNotAll
	case "": // of a proxy in front of the server
		return exitUnreachable
	}
	return exitFailed
}

// explained is an error with other words for people.
type explained struct {
	text string
	error
}

func (e *explained) Error() string { return e.text }
func (e *explained) Unwrap() error { return e.error }

// explain is err for people.
func explain(err error) string {
	if _, ok := errors.AsType[*explained](err); ok {
		return err.Error()
	}
	if e, ok := errors.AsType[*api.Error](err); ok { // and what is around it
		return strings.Replace(err.Error(), e.Error(), explainRefusal(e), 1)
	}
	if e, ok := errors.AsType[*platypus.TerminalError](err); ok {
		return "the terminal ended: " + endText(e.Code, e.Reason)
	}
	if errors.Is(err, context.Canceled) {
		return "interrupted"
	}
	if _, ok := errors.AsType[*tls.CertificateVerificationError](err); ok {
		return err.Error() + "; if the server has a certificate authority of its own, give its certificate with --ca"
	}
	return err.Error()
}

func explainRefusal(e *api.Error) string {
	switch e.Code {
	case "":
		return fmt.Sprintf("the server answered with HTTP status %d, and not as a Platypus server does", e.Status)
	case api.CodeUnauthenticated:
		return "the access token is wrong, was revoked or has expired; sign in again with platypus-cli login"
	case api.CodeForbidden:
		if e.Permission != "" {
			return fmt.Sprintf("not allowed: %s (it takes %s, in your role and in the token)", e.Message, e.Permission)
		}
	}
	return e.Message
}
