// Package secondfactor has the rules of the second factor at sign-in: the
// codes of an authenticator app, recovery codes, the lock after wrong codes,
// and who must have one. It stores nothing. See docs/design/second-factor.md.
package secondfactor

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1" //nolint:gosec // RFC 6238 asks for HMAC-SHA-1, which is not broken
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
)

const (
	// StepSeconds is how long an app shows one code.
	StepSeconds = 30
	// SecretBytes is the length of a secret, that of a SHA-1 sum.
	SecretBytes = 20

	// signInWindow is how many steps the clock of the phone may be off, each
	// way.
	signInWindow = 1
	// setupWindow is how far setup looks to name the difference: ten minutes.
	setupWindow = 20
)

var encoding = base32.StdEncoding.WithPadding(base32.NoPadding)

// NewSecret makes a secret, as text for people and apps.
func NewSecret() string {
	b := make([]byte, SecretBytes)
	_, _ = rand.Read(b) // never fails (Go 1.24)
	return encoding.EncodeToString(b)
}

// ParseSecret reads the text of NewSecret, also in lower case or in groups.
func ParseSecret(text string) ([]byte, error) {
	b, err := encoding.DecodeString(strings.ToUpper(squeeze(text)))
	if err != nil || len(b) != SecretBytes {
		return nil, errors.New("the secret is not one that this server made")
	}
	return b, nil
}

// URI is what the QR code holds. issuer and account are what the app shows.
func URI(secret, issuer, account string) string {
	q := url.Values{"secret": {secret}, "issuer": {issuer}}
	// Some apps show "+" as it is.
	query := strings.ReplaceAll(q.Encode(), "+", "%20")
	return "otpauth://totp/" + url.PathEscape(issuer) + ":" + url.PathEscape(account) + "?" + query
}

// Step is the number of the 30 seconds that t is in.
func Step(t time.Time) int64 { return t.Unix() / StepSeconds }

// Code is the code of a step.
func Code(secret []byte, step int64) string {
	var counter [8]byte
	binary.BigEndian.PutUint64(counter[:], uint64(step)) //nolint:gosec // G115: steps are positive
	mac := hmac.New(sha1.New, secret)
	mac.Write(counter[:])
	sum := mac.Sum(nil)
	at := sum[len(sum)-1] & 0x0f
	n := binary.BigEndian.Uint32(sum[at:]) & 0x7fffffff
	return fmt.Sprintf("%06d", n%1_000_000)
}

// Match returns the step near now that code belongs to.
func Match(secret []byte, code string, now time.Time) (step int64, ok bool) {
	return match(secret, code, Step(now), signInWindow)
}

// ClockDifference returns how far the clock of the phone is ahead, if code is
// one of the ten minutes before or after now.
func ClockDifference(secret []byte, code string, now time.Time) (time.Duration, bool) {
	step, ok := match(secret, code, Step(now), setupWindow)
	if !ok {
		return 0, false // step is none, not 1970
	}
	return time.Duration(step-Step(now)) * StepSeconds * time.Second, true
}

// match looks at the nearest steps first.
func match(secret []byte, code string, at, window int64) (int64, bool) {
	for d := int64(0); d <= window; d++ {
		for _, step := range []int64{at - d, at + d} {
			if subtle.ConstantTimeCompare([]byte(Code(secret, step)), []byte(code)) == 1 {
				return step, true
			}
		}
	}
	return 0, false
}
