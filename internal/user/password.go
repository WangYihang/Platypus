package user

import (
	"bufio"
	"bytes"
	"compress/gzip"
	_ "embed"
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	// DefaultMinPasswordLength is the fewest characters of a new password on a
	// new server. Servers from before v2.14.0 keep MinPasswordLength.
	DefaultMinPasswordLength = 12
	// MinPasswordLength is the least that an administrator can set.
	MinPasswordLength = 8
	// MaxMinPasswordLength is the most that an administrator can set.
	MaxMinPasswordLength = 64
	// MaxPasswordBytes is what bcrypt reads of a password.
	MaxPasswordBytes = 72
)

// Why a new password is refused. The web UI has these texts in other languages
// (reasons in desktop/frontend/src/i18n/locales/zh-CN/details.json), so they keep their form.
var (
	ErrPasswordTooShort  = errors.New("the password is too short")
	ErrPasswordTooLong   = fmt.Errorf("the password is too long: at most %d bytes, which is %d Latin or %d Chinese characters", MaxPasswordBytes, MaxPasswordBytes, MaxPasswordBytes/3)
	ErrPasswordCommon    = errors.New("this password is one of the most used ones, which are tried first: choose another one")
	ErrPasswordGuessable = errors.New("this password is only the user name, the name of the product or one character: choose another one")
)

// tooShort is ErrPasswordTooShort with the number.
type tooShort int

func (n tooShort) Error() string {
	return fmt.Sprintf("the password must have at least %d characters", int(n))
}
func (tooShort) Is(err error) bool { return err == ErrPasswordTooShort }

// CheckNewPassword says why username may not choose plain, with at least shortest
// characters. Every new password goes through it or HashNewPassword. Signing in
// does not check it: a password from before goes on working.
func CheckNewPassword(plain, username string, shortest int) error {
	switch {
	case utf8.RuneCountInString(plain) < shortest:
		return tooShort(shortest)
	case len(plain) > MaxPasswordBytes:
		return ErrPasswordTooLong
	case guessable(FoldPassword(plain), FoldPassword(username)):
		return ErrPasswordGuessable
	case common(FoldPassword(plain)):
		return ErrPasswordCommon
	}
	return nil
}

// HashNewPassword is HashPassword for a password that CheckNewPassword allows.
func HashNewPassword(plain, username string, shortest int) (string, error) {
	if err := CheckNewPassword(plain, username, shortest); err != nil {
		return "", err
	}
	return HashPassword(plain)
}

// FoldPassword is the form in which passwords are compared: upper and lower
// case are the same.
func FoldPassword(p string) string { return strings.ToLower(p) }

// guessable reports whether p is one character again and again, or the user
// name or the product, also again and again, or with digits and signs around it.
func guessable(p, username string) bool {
	first, _ := utf8.DecodeRuneInString(p)
	words := strings.TrimFunc(p, func(r rune) bool { return !unicode.IsLetter(r) })
	return repeats(p, string(first)) || repeats(p, username) || repeats(words, username) || repeats(words, "platypus")
}

func repeats(p, word string) bool {
	return p != "" && word != "" && strings.ReplaceAll(p, word, "") == ""
}

// Sorted, folded, one per line; made by ./gen (THIRD_PARTY_NOTICES.md).
//
//go:embed common-passwords.txt.gz
var commonPasswords []byte

// common reads the list each time: passwords are chosen seldom, and unpacked
// it would take 1.5 MB of memory for good.
func common(p string) bool {
	z, err := gzip.NewReader(bytes.NewReader(commonPasswords))
	if err != nil {
		panic(err) // it is part of the program, and a test reads it
	}
	lines := bufio.NewScanner(z)
	for lines.Scan() {
		if lines.Text() >= p {
			return lines.Text() == p
		}
	}
	return false
}
