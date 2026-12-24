package platypus

import (
	"errors"

	"github.com/WangYihang/Platypus/sdk/go/v2/api"
)

// Error is a refusal or a failure that the server answered with. Its Code is
// text such as "rate_limited"; the package api has constants for all of them.
// Without an answer, a call returns the error of net/http.
type Error = api.Error

// Ask for these with errors.Is. A file that is there already is fs.ErrExist,
// on a host and on this computer.
var (
	// ErrNotFound: no project or host has the name, or the server has no such thing.
	ErrNotFound = api.ErrNotFound
	// ErrOffline: the host is not connected.
	ErrOffline = api.ErrOffline
	// ErrForbidden: the role or the token does not allow it. Error has the Permission.
	ErrForbidden = api.ErrForbidden
	// ErrAmbiguous: several have the name, or there are several projects and
	// none was named. The error has their IDs.
	ErrAmbiguous = errors.New("ambiguous")
	// ErrFilter: a filter that says nothing, where that could reach more
	// hosts than meant.
	ErrFilter = errors.New("filter")
	// ErrNotRun: the host could not run the command.
	ErrNotRun = errors.New("the command did not run")
)
