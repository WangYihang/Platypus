// Package user models authenticated principals of the Platypus server: who
// they are, what global role they hold, and how their passwords are hashed.
// Persistence lives elsewhere (internal/storage/users.go); this package is
// the shared type + crypto primitives used by both the HTTP layer and the
// repo layer.
package user

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"
)

// Role names match the CHECK constraint on users.role in the initial
// migration. The zero value is deliberately invalid so a missing role in a
// response body can be detected.
type Role string

const (
	RoleAdmin    Role = "admin"
	RoleOperator Role = "operator"
	RoleViewer   Role = "viewer"
)

// User is the in-memory form of a row in the users table.
type User struct {
	ID           string
	Username     string
	PasswordHash string
	Role         Role
	CreatedAt    time.Time
	LastLoginAt  *time.Time
}

// ParseRole normalises and validates a role string. Unknown values return an
// error so callers can return a 400 instead of deferring the failure to the
// DB CHECK constraint.
func ParseRole(s string) (Role, error) {
	switch Role(strings.ToLower(strings.TrimSpace(s))) {
	case RoleAdmin:
		return RoleAdmin, nil
	case RoleOperator:
		return RoleOperator, nil
	case RoleViewer:
		return RoleViewer, nil
	default:
		return "", errors.New("invalid role")
	}
}

// MinPasswordLength is the fewest characters of a new password. The web UI
// checks the same number.
const MinPasswordLength = 8

// ErrPasswordTooShort is HashPassword's answer to a password with fewer.
var ErrPasswordTooShort = fmt.Errorf("the password must have at least %d characters", MinPasswordLength)

// PasswordHashCost is the bcrypt cost of HashPassword, about 250 ms. Each hash
// holds its cost, so changing it does not break old ones. A variable only for
// the tests.
var PasswordHashCost = 12

// HashPassword returns a bcrypt hash usable as users.password_hash. Every new
// password goes through it, so the rule for new passwords is here. Signing in
// does not check it: a short password from before goes on working.
func HashPassword(plain string) (string, error) {
	if utf8.RuneCountInString(plain) < MinPasswordLength {
		return "", ErrPasswordTooShort
	}
	b, err := bcrypt.GenerateFromPassword([]byte(plain), PasswordHashCost)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// VerifyPassword returns true iff the bcrypt hash was produced from the
// given plaintext. Constant-time under the hood (bcrypt.CompareHashAndPassword).
func VerifyPassword(hash, plain string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(plain)) == nil
}

// NoPassword is the PasswordHash of a user without a password: no password has it.
const NoPassword = "!"

// HasPassword reports whether u can sign in with a password.
func (u *User) HasPassword() bool { return !strings.HasPrefix(u.PasswordHash, NoPassword) }
