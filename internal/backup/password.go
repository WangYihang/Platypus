package backup

import (
	"fmt"
	"unicode/utf8"
)

// MinPassword is how many characters the password of a new backup needs:
// whoever has the file can try passwords for ever.
const MinPassword = 12

// CheckNewPassword refuses a password that is too short for a new backup.
func CheckNewPassword(password string) error {
	if utf8.RuneCountInString(password) < MinPassword {
		return fmt.Errorf("the password needs at least %d characters", MinPassword)
	}
	return nil
}
