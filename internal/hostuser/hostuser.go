// Package hostuser says what the name of a user of a host can look like, for
// the server that stores one in a role and the agent that looks it up.
package hostuser

import (
	"strings"
	"unicode"
)

const maxBytes = 256

// ValidName refuses what is no name: a number, which getent would take for a
// uid, an option of a program, and what separates the fields of passwd. Names
// of a directory service may have @, a backslash and other letters.
func ValidName(name string) bool {
	bad := func(r rune) bool {
		return r == ':' || r == '/' || r == ',' || r == unicode.ReplacementChar || unicode.IsSpace(r) || !unicode.IsPrint(r)
	}
	return name != "" && len(name) <= maxBytes && !strings.ContainsAny(name[:1], "+-") &&
		!strings.ContainsFunc(name, bad) && strings.Trim(name, "0123456789") != ""
}

// Codes of an agent that cannot work as a user, in its StreamReject.
const (
	CodeNoSuchUser   = "no_such_user"
	CodeUserIsRoot   = "user_is_root"
	CodeCannotSwitch = "cannot_switch_user"
	CodeBadName      = "bad_user_name"
	CodeLookupFailed = "user_lookup_failed"
	// CodeUnsupported is also the answer of an agent that is too old.
	CodeUnsupported = "unsupported_type"
)

// IsCode says whether code is one of these.
func IsCode(code string) bool {
	switch code {
	case CodeNoSuchUser, CodeUserIsRoot, CodeCannotSwitch, CodeBadName, CodeLookupFailed, CodeUnsupported:
		return true
	}
	return false
}
