package link

import (
	"crypto/ed25519"
	"crypto/sha512"
	"fmt"

	"filippo.io/edwards25519"
	"golang.org/x/crypto/curve25519"
)

// The agent's long-term key is the Ed25519 key its project-CA
// certificate binds. Noise needs an X25519 key, so the agent uses the
// standard birational map (the one libsodium calls
// crypto_sign_ed25519_*_to_curve25519): the X25519 private key is the
// clamped first half of SHA-512(seed), and the matching public key is
// the Montgomery form of the Ed25519 public point. The server applies
// the public half of the map to the certificate's key and requires it
// to equal the Noise static key the agent proved it holds.

// StaticKeyFromEd25519 derives the agent's Noise static keypair from
// its Ed25519 private key.
func StaticKeyFromEd25519(priv ed25519.PrivateKey) (StaticKey, error) {
	if len(priv) != ed25519.PrivateKeySize {
		return StaticKey{}, fmt.Errorf("link: Ed25519 private key must be %d bytes, got %d", ed25519.PrivateKeySize, len(priv))
	}
	h := sha512.Sum512(priv.Seed())
	return StaticKeyFromPrivate(h[:32])
}

// X25519FromEd25519Public maps an Ed25519 public key (as found in an
// agent certificate) to the X25519 public key of the same keypair.
func X25519FromEd25519Public(pub ed25519.PublicKey) ([]byte, error) {
	if len(pub) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("link: Ed25519 public key must be %d bytes, got %d", ed25519.PublicKeySize, len(pub))
	}
	p, err := new(edwards25519.Point).SetBytes(pub)
	if err != nil {
		return nil, fmt.Errorf("link: invalid Ed25519 public key: %w", err)
	}
	return p.BytesMontgomery(), nil
}

// x25519Public computes the public half of an X25519 private key.
func x25519Public(priv []byte) ([]byte, error) {
	pub, err := curve25519.X25519(priv, curve25519.Basepoint)
	if err != nil {
		return nil, fmt.Errorf("link: derive X25519 public key: %w", err)
	}
	return pub, nil
}
