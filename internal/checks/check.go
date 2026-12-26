// Package checks says whether the server is well: the rows at the top of
// Admin, Server status (#682, docs/design/server-status.md).
package checks

import (
	"context"
	"time"
)

// State of a check. Unknown is never shown as good.
type State string // @name checks.ServerCheckState

// States of a check. Warnings and problems both count as problems.
const (
	OK      State = "ok"
	Warning State = "warning"
	Problem State = "problem"
	Unknown State = "unknown"
)

// Text is a sentence in the user's language: the web UI has the words of Code
// under admin:checks.reason or admin:checks.fix, with Values in them. It
// shows a value whose name ends in _bytes as a size, and in _at (RFC 3339) as a date.
type Text struct {
	Code   string         `json:"code"`
	Values map[string]any `json:"values,omitempty"`
} // @name checks.ServerCheckText

// Check is one row.
type Check struct {
	// Name is what is checked, such as "database". The web UI has its words
	// under admin:checks.name.
	Name string `json:"name"`
	// About tells checks of the same name apart: a path, the name of a channel.
	About  string `json:"about,omitempty"`
	State  State  `json:"state"`
	Reason Text   `json:"reason"`
	// Since is when the state began, if that is known.
	Since *time.Time `json:"since,omitempty"`
	// AsOf is how old the fact is. A list sets it to now where it is zero.
	AsOf time.Time `json:"as_of"`
	// Fix is what to do about it. <link> in its words leads to Link, a path
	// of the web UI or an https address.
	Fix  *Text  `json:"fix,omitempty"`
	Link string `json:"link,omitempty"`
	// Cause is the Name of the check that has the reason for this one: while
	// that one is a problem too, this one does not count.
	Cause string `json:"cause,omitempty"`
	// Replica is the server that it is about, empty for all of them.
	Replica string `json:"replica,omitempty"`
	// Project is the one whose alert channel it is about, for the caller's
	// rights.
	Project string `json:"-"`
} // @name checks.ServerCheck

// Source returns the rows of what it checks, none when there is nothing to
// check. An error, or no answer in time, is a row that is not known.
//
//	list.Add("database", func(ctx context.Context) ([]checks.Check, error) { … })
type Source func(ctx context.Context) ([]Check, error)
