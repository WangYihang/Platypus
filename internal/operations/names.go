package operations

import (
	"unicode/utf8"

	"github.com/WangYihang/Platypus/internal/apierror"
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
