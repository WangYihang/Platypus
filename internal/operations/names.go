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

// tokenNameFits is nameFits for a token or a code, whose name is also part of
// what is kept about it: it is one line.
func tokenNameFits(name string) error {
	if strings.ContainsFunc(name, func(r rune) bool {
		return unicode.IsControl(r) || unicode.In(r, unicode.Zl, unicode.Zp, unicode.Bidi_Control)
	}) {
		return Errorf(apierror.CodeInvalidArgument, "the name cannot have line breaks, control characters or others that change the direction of the text")
	}
	return nameFits("name", name)
}

func errUsernameTaken() error {
	return Errorf(apierror.CodeAlreadyExists, "username already exists: upper and lower case make no difference")
}

// NewUserName is the name that a new user gets, or why there can be none: with
// a line break it could look like more than one, and with a character that
// nobody sees like that of somebody else. Whoever has an invitation chooses it.
func NewUserName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", Errorf(apierror.CodeInvalidArgument, "the user name is empty")
	}
	if strings.EqualFold(name, storage.SystemUserID) {
		return "", Errorf(apierror.CodeInvalidArgument, "%q is the name of the server itself", name)
	}
	if storage.IsDeletedName(name) {
		return "", Errorf(apierror.CodeInvalidArgument, "%q is what the history calls somebody who was deleted: choose another name", name)
	}
	unseen := func(r rune) bool {
		return !unicode.IsPrint(r) || r == '\u2800' /* an empty Braille cell */ || unicode.In(r, unicode.Other_Default_Ignorable_Code_Point, unicode.Variation_Selector)
	}
	if strings.ContainsFunc(name, unseen) {
		return "", Errorf(apierror.CodeInvalidArgument, "a user name cannot have line breaks, control characters or others that nobody sees")
	}
	return name, nameFits("user name", name)
}
