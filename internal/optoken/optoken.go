// Package optoken makes, parses, hashes and compares the opaque tokens of
// every credential, so that they all have one format:
// "<prefix><id_b32>.<secret_b32>". The id is the key in storage, the secret is
// compared in constant time with a stored sha256. What a kind may do is
// decided by the callers.
package optoken

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"errors"
	"fmt"
	"strings"
)

const (
	idLen     = 20
	secretLen = 20
	// 13 raw bytes encode to 21 base32 chars; we slice to 20 to keep the
	// id/secret human-stable and free of the trailing padding-equivalent
	// character produced by the 13→21 expansion.
	rawLen = 13
)

// enc is unpadded uppercase base32 (RFC 4648). We lowercase on emit for
// log-grep stability; Parse uppercases on decode, so case round-trips.
var enc = base32.StdEncoding.WithPadding(base32.NoPadding)

// ErrMalformed signals any input that fails the prefix / dot / base32
// shape check. Callers map this to a 401 with a generic message — the
// exact subreason stays internal so we don't help token-format probes.
var ErrMalformed = errors.New("optoken: malformed token")

// Generate produces a fresh (id, secret, hash, plaintext) tuple for a
// caller-supplied prefix. The plaintext is the only string the user
// ever sees; secret/hash are what storage holds. The caller is
// responsible for persisting (id, hash) and returning plaintext exactly
// once.
func Generate(prefix string) (id string, secret, hash []byte, plaintext string, err error) {
	idRaw := make([]byte, rawLen)
	if _, err = rand.Read(idRaw); err != nil {
		return "", nil, nil, "", fmt.Errorf("optoken: read id entropy: %w", err)
	}
	idPart := strings.ToLower(enc.EncodeToString(idRaw))[:idLen]
	id = prefix + idPart
	secret, hash, plaintext, err = NewSecret(id)
	return id, secret, hash, plaintext, err
}

// NewSecret is Generate for a token that has its id already.
func NewSecret(id string) (secret, hash []byte, plaintext string, err error) {
	secretRaw := make([]byte, rawLen)
	if _, err = rand.Read(secretRaw); err != nil {
		return nil, nil, "", fmt.Errorf("optoken: read secret entropy: %w", err)
	}
	secretPart := strings.ToLower(enc.EncodeToString(secretRaw))[:secretLen]
	// The hash is over the *decoded* secret bytes so it round-trips with
	// what Parse returns. Re-decoding our own emit is the simplest way
	// to guarantee that contract.
	secret, err = enc.DecodeString(strings.ToUpper(secretPart))
	if err != nil {
		return nil, nil, "", fmt.Errorf("optoken: decode fresh secret: %w", err)
	}
	return secret, Hash(secret), id + "." + secretPart, nil
}

// Parse splits a presented token into (id, secret) using the supplied
// expected prefix. Returns ErrMalformed for anything that doesn't match
// `<expectedPrefix><id_b32>.<secret_b32>` or whose secret half isn't
// valid base32. Parse never touches storage — verification is the
// caller's job.
func Parse(raw, expectedPrefix string) (id string, secret []byte, err error) {
	if expectedPrefix == "" || !strings.HasPrefix(raw, expectedPrefix) {
		return "", nil, ErrMalformed
	}
	rest := strings.TrimPrefix(raw, expectedPrefix)
	parts := strings.SplitN(rest, ".", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", nil, ErrMalformed
	}
	secret, decErr := enc.DecodeString(strings.ToUpper(parts[1]))
	if decErr != nil {
		return "", nil, ErrMalformed
	}
	return expectedPrefix + parts[0], secret, nil
}

// Hash returns sha256(secret). Wrapped so storage code never imports
// crypto/sha256 directly and so a future migration (e.g. blake3) lands
// in one place.
func Hash(secret []byte) []byte {
	sum := sha256.Sum256(secret)
	return sum[:]
}

// Mark is put in front of the Hash of a token with limits. A server that does
// not know the limit compares the marked hash with a plain one, finds them
// different and refuses the token, where it would ignore the limit.
type Mark string

const (
	unmarked Mark = ""
	// inProjects: the token works only in chosen projects.
	inProjects Mark = "L"
	// fromAddresses: it works only from some addresses, and perhaps only in
	// chosen projects. Its own mark, as the one above is older.
	fromAddresses Mark = "A"
)

// MarkFor is the mark of a token that works in all projects or not, and
// from these addresses.
func MarkFor(allProjects bool, addresses []string) Mark {
	switch {
	case len(addresses) > 0:
		return fromAddresses
	case !allProjects:
		return inProjects
	}
	return unmarked
}

// Put marks a Hash, and Off takes the mark off again.
func (m Mark) Put(hash []byte) []byte { return append([]byte(m), hash...) }

// Off is the Hash that Put marked.
func (m Mark) Off(marked []byte) []byte { return bytes.TrimPrefix(marked, []byte(m)) }

// Unmark takes off any mark that this server knows, from what cannot begin
// with the letter of one itself.
func Unmark(marked []byte) []byte {
	for _, m := range []Mark{inProjects, fromAddresses} {
		if bytes.HasPrefix(marked, []byte(m)) {
			return m.Off(marked)
		}
	}
	return marked
}

// Matches compares a presented secret with the stored hash of a token that
// has the mark.
func Matches(secret, stored []byte, mark Mark) bool {
	return Equal(mark.Put(Hash(secret)), stored)
}

// Equal compares two byte slices in constant time. Returns true iff the
// slices have identical length and contents. Safe for hash comparison
// — never short-circuits on length, never branches on content.
func Equal(a, b []byte) bool {
	return subtle.ConstantTimeCompare(a, b) == 1
}
