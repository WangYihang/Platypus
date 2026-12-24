package platypus

import (
	"errors"

	"github.com/WangYihang/Platypus/sdk/go/v2/api"
)

// Error is a refusal or a failure that the server answered with. Its Code is
// one of the api.Code constants; api.IsCode asks for one. Without an answer,
// a call returns the error of net/http.
type Error = api.Error

// These are in the errors that the server does not know of; ask for them with
// errors.Is.
var (
	// ErrNotFound: no project or host has the name.
	ErrNotFound = errors.New("not found")
	// ErrAmbiguous: several have the name, or there are several projects and
	// none was named. The error has their IDs.
	ErrAmbiguous = errors.New("ambiguous")
	// ErrFilter: a filter that says nothing, where that could reach more
	// hosts than meant.
	ErrFilter = errors.New("filter")
	// ErrNotRun: the host could not run the command.
	ErrNotRun = errors.New("the command did not run")
)
