package pluginbundle

import (
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"github.com/jedisct1/go-minisign"
)

// HumanKeyID returns a stable, operator-readable identifier for a
// minisign public key. The minisign format reserves an 8-byte KeyId
// inside the key material; we render it as 16 hex chars (the same
// shape minisign(1) prints in its `untrusted comment`). Used both as
// the publishers/<keyid>.pub filename and in audit log records so
// rotating one key never collides with another in display.
func HumanKeyID(pk minisign.PublicKey) string {
	return hex.EncodeToString(pk.KeyId[:])
}

// KeyIDMatches reports whether a manifest's signature.key_id names pk.
// Two spellings are in use: HumanKeyID (what `platypus-cli plugin
// keygen` prints) and minisign(1)'s own, the same 8 bytes in reverse
// order in upper case (what the system plugin manifests carry). Both
// are accepted, case-insensitively.
func KeyIDMatches(manifestKeyID string, pk minisign.PublicKey) bool {
	reversed := make([]byte, len(pk.KeyId))
	for i, b := range pk.KeyId {
		reversed[len(pk.KeyId)-1-i] = b
	}
	return strings.EqualFold(manifestKeyID, HumanKeyID(pk)) ||
		strings.EqualFold(manifestKeyID, hex.EncodeToString(reversed))
}

// LoadPublicKey parses a minisign public key file (the one-line file
// produced by `minisign -G`). Returns the parsed key plus its human
// id so callers don't have to call HumanKeyID separately.
func LoadPublicKey(path string) (minisign.PublicKey, string, error) {
	pk, err := minisign.NewPublicKeyFromFile(path)
	if err != nil {
		return minisign.PublicKey{}, "", fmt.Errorf("plugin: load pubkey %s: %w", path, err)
	}
	return pk, HumanKeyID(pk), nil
}

// LoadPublicKeyFromBytes parses an in-memory minisign public key. Used
// when the server pushes a publisher pubkey alongside an install
// request rather than relying on a pre-seeded publishers/ file.
func LoadPublicKeyFromBytes(b []byte) (minisign.PublicKey, string, error) {
	pk, err := minisign.DecodePublicKey(string(b))
	if err != nil {
		return minisign.PublicKey{}, "", fmt.Errorf("plugin: decode pubkey: %w", err)
	}
	return pk, HumanKeyID(pk), nil
}

// LoadSignatureFromBytes parses an in-memory detached .minisig.
func LoadSignatureFromBytes(b []byte) (minisign.Signature, error) {
	sig, err := minisign.DecodeSignature(string(b))
	if err != nil {
		return minisign.Signature{}, fmt.Errorf("plugin: decode sig: %w", err)
	}
	return sig, nil
}

// VerifyWasm checks that `wasmBytes` was signed by `pk` and the
// detached signature `sig`; it says nothing about the manifest
// (VerifyPackage does). Returns nil on success; a wrapped
// error otherwise. The minisign library returns a bool+error pair where
// success is (true, nil) and verification failure is (false, err); we
// flatten that here so callers don't accidentally treat (false, nil)
// as success.
func VerifyWasm(pk minisign.PublicKey, wasmBytes []byte, sig minisign.Signature) error {
	ok, err := pk.Verify(wasmBytes, sig)
	if err != nil {
		return fmt.Errorf("plugin: signature verify: %w", err)
	}
	if !ok {
		return errors.New("plugin: signature verify: did not match")
	}
	return nil
}
