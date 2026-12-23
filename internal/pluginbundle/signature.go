package pluginbundle

import (
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"github.com/jedisct1/go-minisign"
)

// HumanKeyID returns the 8-byte id in a minisign key as 16 hex digits, as
// minisign(1) prints it. It names the file of the key and appears in the audit
// log.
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

// VerifyWasm checks that pk signed wasmBytes with sig. It says nothing about
// the manifest; VerifyPackage does. Every failure is an error, also where the
// library returns only false.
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
