// Package confirmation makes and checks receipts: a session has one when its
// user has just confirmed who they are, and need not do so again for a few
// minutes. See docs/design/confirm-identity.md.
package confirmation

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"sync"
	"time"

	"github.com/WangYihang/Platypus/internal/cryptobox"
)

// Lasts is how long a receipt counts, whether it is used or not.
const Lasts = 5 * time.Minute

// Header has the receipt in a request.
const Header = "X-Platypus-Confirmation"

const (
	endBytes  = 8
	maxMethod = 64
)

// ErrNotValid is a receipt that is too old, of another session, or not ours.
var ErrNotValid = errors.New("confirmation: not a receipt of this session, or too old")

// Of is what a receipt is bound to.
type Of struct {
	// Session is its id.
	Session string
	// State changes with the password and the second factors of the user
	// (storage.UserRepo.ProofState): a receipt for the old ones ends then.
	State string
}

// New is a receipt for the session of, whose user has just confirmed by method. It is
// stored nowhere, and any replica can check it.
func New(of Of, method string, now time.Time) (receipt string, ends time.Time, err error) {
	ends = now.Add(Lasts).UTC().Truncate(time.Millisecond)
	head := binary.BigEndian.AppendUint64(nil, uint64(ends.UnixMilli())) //nolint:gosec // G115: a date of ours
	head = append(head, method...)
	mac, err := seal(head, of)
	if err != nil {
		return "", time.Time{}, err
	}
	return base64.RawURLEncoding.EncodeToString(append(head, mac...)), ends, nil
}

// Check is how the user of the session confirmed, or ErrNotValid.
func Check(receipt string, of Of, now time.Time) (method string, err error) {
	if of.Session == "" || len(receipt) > base64.RawURLEncoding.EncodedLen(endBytes+maxMethod+sha256.Size) {
		return "", ErrNotValid
	}
	raw, err := base64.RawURLEncoding.DecodeString(receipt)
	if err != nil || len(raw) <= endBytes+sha256.Size {
		return "", ErrNotValid
	}
	head, got := raw[:len(raw)-sha256.Size], raw[len(raw)-sha256.Size:]
	want, err := seal(head, of)
	if err != nil {
		return "", err
	}
	if !hmac.Equal(got, want) {
		return "", ErrNotValid
	}
	ends := time.UnixMilli(int64(binary.BigEndian.Uint64(head))) //nolint:gosec // G115: sealed by us
	if !now.Before(ends) {
		return "", ErrNotValid
	}
	return string(head[endBytes:]), nil
}

func seal(head []byte, of Of) ([]byte, error) {
	key, err := cryptobox.Derive("platypus-confirmation/v2")
	if errors.Is(err, cryptobox.ErrKEKMissing) {
		key, err = ownKey(), nil
	}
	if err != nil {
		return nil, err
	}
	mac := hmac.New(sha256.New, key)
	for _, part := range [][]byte{head, []byte(of.Session), []byte(of.State)} {
		mac.Write(binary.BigEndian.AppendUint32(nil, uint32(len(part)))) //nolint:gosec // G115: at most a few bytes
		mac.Write(part)
	}
	return mac.Sum(nil), nil
}

// ownKey is for a server without a KEK: its receipts end with the process.
var ownKey = sync.OnceValue(func() []byte {
	key := make([]byte, sha256.Size)
	_, _ = rand.Read(key)
	return key
})
