package changes

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"

	"github.com/WangYihang/Platypus/internal/cryptobox"
)

// Key makes the digests in a baseline. It follows from the key that the
// server encrypts with, which is not in the database, so a copy of the
// database is not enough to guess a value from its digest.
type Key []byte

// NewKey is the server's key. The error is that of cryptobox.
func NewKey() (Key, error) { return cryptobox.Derive("platypus-inventory-changes/v1") }

// Digest identifies a text.
func (k Key) Digest(text string) string {
	mac := hmac.New(sha256.New, k)
	mac.Write([]byte(text))
	return hex.EncodeToString(mac.Sum(nil)[:16])
}

// id tells keys apart.
func (k Key) id() string { return k.Digest("id")[:8] }
