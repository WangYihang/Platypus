package pluginbundle

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/jedisct1/go-minisign"
)

// A plugin has one signature, made over its wasm. minisign signs the
// trusted comment together with it, and there stands the sha256 of
// plugin.yaml, so the signature covers both files
// (docs/design/signed-manifest.md, #568).

// packageCommentPrefix starts the trusted comment of a signature that
// covers the manifest. The number is the version of the format.
const (
	packageCommentPrefix = "platypus-plugin:"
	packageCommentFormat = packageCommentPrefix + "1 %s@%s manifest-sha256:%x"
)

// Why VerifyPackage refuses a package. Any other error of it is about
// the manifest itself.
var (
	ErrSignatureDecode   = errors.New("plugin: not a minisign signature")
	ErrSignatureMismatch = errors.New("plugin: the signature does not match the wasm, or was changed")
	// ErrManifestChanged: the signature covers another plugin.yaml.
	ErrManifestChanged = errors.New("plugin: the signature is for another plugin.yaml")
	// ErrManifestNotSigned: signed the old way, over the wasm only. The
	// caller decides; VerifyPackage returns the manifest with it.
	ErrManifestNotSigned = errors.New("plugin: the signature does not cover plugin.yaml")
	// ErrCommandsNotSigned: the same, for a manifest with fixed commands.
	// Nobody signed the command lines, so such a package never runs.
	ErrCommandsNotSigned = errors.New("plugin: the signature does not cover plugin.yaml, which has fixed commands")
)

// PackageErrorCode is the install error code of a VerifyPackage error.
func PackageErrorCode(err error) string {
	switch {
	case errors.Is(err, ErrSignatureDecode):
		return "signature_decode_failed"
	case errors.Is(err, ErrSignatureMismatch):
		return "signature_mismatch"
	case errors.Is(err, ErrManifestChanged):
		return "manifest_changed"
	case errors.Is(err, ErrManifestNotSigned), errors.Is(err, ErrCommandsNotSigned):
		return "manifest_not_signed"
	}
	return "manifest_invalid"
}

// The most an agent takes of each part of a build. The server refuses a
// larger build before it sends anything.
const (
	MaxManifestBytes  = 1 << 20
	MaxWasmBytes      = 64 << 20
	MaxSignatureBytes = 8 << 10
)

// packageComment is the trusted comment for a package with manifest m,
// whose file is raw.
func packageComment(m *Manifest, raw []byte) string {
	return fmt.Sprintf(packageCommentFormat, m.ID, m.Version, sha256.Sum256(raw))
}

// VerifyPackage is the one check of a plugin package, for the CLI, the
// server, the agent and the website: signature (a .minisig file) is by
// pk and covers both wasm and manifest, and manifest is valid and names
// pk. A package signed the old way gives its manifest and
// ErrManifestNotSigned.
func VerifyPackage(pk minisign.PublicKey, manifest, wasm, signature []byte) (*Manifest, error) {
	sig, err := LoadSignatureFromBytes(signature)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrSignatureDecode, err)
	}
	if err := VerifyWasm(pk, wasm, sig); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrSignatureMismatch, err)
	}
	m, err := ParseManifest(manifest)
	if err != nil {
		return nil, err
	}
	comment := strings.TrimPrefix(sig.TrustedComment, trustedCommentPrefix)
	if !strings.HasPrefix(comment, packageCommentPrefix) {
		if len(m.Capabilities.Commands) > 0 {
			return nil, ErrCommandsNotSigned
		}
		return m, ErrManifestNotSigned
	}
	if want := packageComment(m, manifest); comment != want {
		return nil, fmt.Errorf("%w: it says %q, this file needs %q", ErrManifestChanged, comment, want)
	}
	// Not asked of the old way: agents never checked it, and what they
	// have installed keeps loading.
	if !KeyIDMatches(m.Signature.KeyID, pk) {
		return nil, fmt.Errorf("%w: the manifest names %q, the public key is %s", ErrPublisherKeyIDMismatch, m.Signature.KeyID, HumanKeyID(pk))
	}
	return m, nil
}

// SignPackage signs wasm and manifest together and returns the .minisig
// file. The manifest must be valid and name the key.
func SignPackage(sk SecretKey, manifest, wasm []byte) ([]byte, error) {
	m, err := ParseManifest(manifest)
	if err != nil {
		return nil, err
	}
	sig, err := Sign(sk, wasm, packageComment(m, manifest))
	if err != nil {
		return nil, err
	}
	out := []byte(EncodeSignature(sig))
	if _, err := VerifyPackage(sk.PublicKey(), manifest, wasm, out); err != nil {
		return nil, err
	}
	return out, nil
}

// PublicKey is the public half of sk.
func (sk SecretKey) PublicKey() minisign.PublicKey {
	pk := minisign.PublicKey{SignatureAlgorithm: [2]byte{'E', 'd'}, KeyId: sk.KeyID}
	if len(sk.Ed25519) == ed25519.PrivateKeySize {
		copy(pk.PublicKey[:], sk.Ed25519[ed25519.PrivateKeySize-ed25519.PublicKeySize:])
	}
	return pk
}

var keyIDLine = regexp.MustCompile(`(?m)^(\s*key_id:\s*)\S+`)

// SetKeyID makes manifest name pk in signature.key_id, spelled as
// minisign(1) does, and leaves the rest of the file as it is, comments
// included.
func SetKeyID(manifest []byte, pk minisign.PublicKey) []byte {
	id := fmt.Sprintf("%016X", binary.LittleEndian.Uint64(pk.KeyId[:]))
	return keyIDLine.ReplaceAll(manifest, []byte("${1}"+id))
}
