package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"strconv"
	"time"
)

// ErrNotPlatypus is in the error for an answer that a Platypus server of this
// version does not give.
var ErrNotPlatypus = errors.New("not the answer of a Platypus server of this version")

// The errors that programs ask for most, for errors.Is; the package platypus
// has them too. For any other code there is IsCode.
var (
	ErrNotFound  = errors.New("not found")
	ErrOffline   = errors.New("offline")
	ErrForbidden = errors.New("forbidden")
	ErrNotRun    = errors.New("the command did not run")
)

// A file that is there already is the same error as on this computer.
var codeErrors = map[Code]error{
	CodeNotFound: ErrNotFound, CodeOffline: ErrOffline, CodeForbidden: ErrForbidden, CodeAlreadyExists: fs.ErrExist,
	CodeNotRun: ErrNotRun,
}

// Error is a refusal or a failure that the server answered with. When there
// was no answer, a call returns the error of net/http instead; a change may
// have happened then.
type Error struct {
	Status int
	// Code says what went wrong, for programs. It is empty if the answer did
	// not come from the API but from a proxy in front of it. For one you do
	// not know, go by Status.
	Code Code
	// Message says it for people. It may change in any release.
	Message string
	// Permission is what the role or the token lacks, with CodeForbidden.
	Permission string
	// RetryAfter is the pause that the server asks for, or 0.
	RetryAfter time.Duration
	// Body is the whole answer; some codes have more fields in it.
	Body []byte
}

func (e *Error) Error() string {
	code := e.Code
	if code == "" {
		code = "not from the API"
	}
	return fmt.Sprintf("%d %s: %s", e.Status, code, e.Message)
}

// Is lets errors.Is compare e with ErrNotFound, ErrOffline, ErrForbidden,
// ErrNotRun and fs.ErrExist.
func (e *Error) Is(target error) bool { return target != nil && codeErrors[e.Code] == target }

// IsCode reports whether err is an Error with this code.
func IsCode(err error, code Code) bool {
	e, ok := errors.AsType[*Error](err)
	return ok && e.Code == code
}

const maxErrorBody = 1 << 20

func newError(res *http.Response) *Error {
	e := &Error{Status: res.StatusCode}
	e.Body, _ = io.ReadAll(io.LimitReader(res.Body, maxErrorBody))
	var fields struct {
		Error      string `json:"error"`
		Code       Code   `json:"code"`
		Permission string `json:"permission"`
	}
	if json.Unmarshal(e.Body, &fields) == nil {
		e.Message, e.Code, e.Permission = fields.Error, fields.Code, fields.Permission
	}
	if e.Message == "" {
		e.Message = string(e.Body[:min(len(e.Body), 200)])
	}
	if seconds, err := strconv.ParseUint(res.Header.Get("Retry-After"), 10, 31); err == nil {
		e.RetryAfter = time.Duration(seconds) * time.Second
	}
	return e
}
