package secondfactor

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

const (
	// RecoveryCodes is how many somebody gets.
	RecoveryCodes = 10

	recoveryBytes = 10 // 80 random bits, so a fast hash is enough
	recoveryGroup = 4
)

// NewRecoveryCodes makes the codes, such as k7qm-2xwd-pfra-t4hc, and the
// hashes to store.
func NewRecoveryCodes() (codes, hashes []string) {
	for range RecoveryCodes {
		b := make([]byte, recoveryBytes)
		_, _ = rand.Read(b) // never fails (Go 1.24)
		text := strings.ToLower(encoding.EncodeToString(b))
		var groups []string
		for ; text != ""; text = text[recoveryGroup:] {
			groups = append(groups, text[:recoveryGroup])
		}
		code := strings.Join(groups, "-")
		codes, hashes = append(codes, code), append(hashes, HashRecoveryCode(code))
	}
	return codes, hashes
}

// HashRecoveryCode is the stored form of a code, however it was typed.
func HashRecoveryCode(code string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(squeeze(code))))
	return hex.EncodeToString(sum[:])
}

// IsAppCode tells the six digits of an app from a recovery code, and returns
// them without spaces.
func IsAppCode(text string) (string, bool) {
	code := squeeze(text)
	return code, len(code) == 6 && strings.Trim(code, "0123456789") == ""
}

// squeeze takes out what people put between groups.
func squeeze(s string) string {
	return strings.NewReplacer(" ", "", "-", "", "\t", "", "\n", "", "\r", "").Replace(s)
}
