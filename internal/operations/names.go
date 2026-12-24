package operations

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/storage"
)

// MaxName is how many characters a new name may have. PostgreSQL cannot index
// very long ones, and no page can show them.
const MaxName = 255

// nameFits refuses a new name that is too long. what says whose it is.
func nameFits(what, name string) error {
	if utf8.RuneCountInString(name) > MaxName {
		return Errorf(apierror.CodeInvalidArgument, "the %s is too long: it can have %d characters", what, MaxName)
	}
	return nil
}

// NewUserName is the name that a new user gets, or why there can be none: with
// a line break or another control character it could look like more than one.
func NewUserName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", Errorf(apierror.CodeInvalidArgument, "the user name is empty")
	}
	if name == storage.SystemUserID {
		return "", Errorf(apierror.CodeInvalidArgument, "%q is the name of the server itself", name)
	}
	control := func(r rune) bool { return unicode.IsControl(r) || unicode.In(r, unicode.Zl, unicode.Zp) }
	if strings.ContainsFunc(name, control) {
		return "", Errorf(apierror.CodeInvalidArgument, "a user name cannot have line breaks or other control characters")
	}
	return name, nameFits("user name", name)
}
