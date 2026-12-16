package link

// End-to-end secure channel for the agent link and for enrollment.
//
// The agent ↔ server hop may cross any number of TLS-terminating
// proxies, Ingress controllers or CDNs, so identity can no longer come
// from TLS itself. Instead both sides run a Noise handshake inside the
// WebSocket (or, for enrollment, inside one HTTP POST) and everything
// after it — yamux and every stream on it — is encrypted and
// authenticated end to end. A proxy in the middle sees only Noise
// ciphertext.
//
// Two patterns are used, both with the server's static key known to
// the agent in advance (pinned at install):
//
//   - Link: Noise_XK_25519_ChaChaPoly_SHA256. The agent proves its
//     identity in the third message, after both ephemeral keys are
//     mixed in, so its identity and certificate get forward secrecy
//     and a recorded handshake cannot be replayed (the server's fresh
//     ephemeral key changes the keys every time).
//   - Enrollment: Noise_NK_25519_ChaChaPoly_SHA256, a single round
//     trip that fits one HTTP request: the request (carrying the
//     install token) is readable only by the server, and the response
//     authenticates the server to the agent.
//
// Every first message is preceded by a small cleartext preamble (wire
// version, server key id, the hostname the agent dialled) so the
// server can pick the right static key and check the hostname. The
// preamble fields are also bound into the Noise prologue, so changing
// them in flight breaks the handshake.

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"

	"github.com/flynn/noise"
)

// NoiseWireVersion is the version byte at the start of every
// handshake preamble. Bump it with any incompatible change to the
// handshake, its payloads or the transport framing.
const NoiseWireVersion byte = 1

// prologueLabel is mixed into every handshake hash ahead of the
// purpose and hostname.
const prologueLabel = "platypus-link"

// Handshake purposes. Bound into the prologue so an enrollment
// message can never be accepted as a link handshake or vice versa.
const (
	purposeLink   = "link"
	purposeEnroll = "enroll"
)

// KeyIDLen is the length of a server key id: the first bytes of the
// SHA-256 of the public key.
const KeyIDLen = 8

// maxHostLen bounds the hostname carried in the preamble (one length
// byte; DNS names are at most 253 characters).
const maxHostLen = 255

// noiseTagLen is the AEAD tag ChaChaPoly appends to every ciphertext.
const noiseTagLen = 16

// cipherSuite is the single suite this build speaks.
var cipherSuite = noise.NewCipherSuite(noise.DH25519, noise.CipherChaChaPoly, noise.HashSHA256)

// Errors returned by the handshake helpers. Callers branch on them for
// logging; a failing handshake always tears the connection down.
var (
	// ErrHandshake wraps any cryptographic handshake failure: wrong
	// server key, tampered message, replay, wrong prologue.
	ErrHandshake = errors.New("link: noise handshake failed")
	// ErrUnknownServerKey means the agent pinned a server key this
	// server does not hold (or has retired).
	ErrUnknownServerKey = errors.New("link: unknown server key")
	// ErrHostNotAllowed means the agent dialled a hostname this server
	// is not configured to answer for.
	ErrHostNotAllowed = errors.New("link: hostname not allowed")
	// ErrBadPreamble covers malformed or wrong-version preambles.
	ErrBadPreamble = errors.New("link: bad handshake preamble")
)

// KeyID identifies a server static key without revealing anything
// beyond what the public key already does.
type KeyID [KeyIDLen]byte

// KeyIDOf returns the id of a server static public key.
func KeyIDOf(pub []byte) KeyID {
	sum := sha256.Sum256(pub)
	var id KeyID
	copy(id[:], sum[:KeyIDLen])
	return id
}

// String renders the id as hex, the form used in logs and the CLI.
func (k KeyID) String() string { return hex.EncodeToString(k[:]) }

// StaticKey is an X25519 keypair used as a Noise static key.
type StaticKey = noise.DHKey

// GenerateStaticKey returns a fresh X25519 keypair.
func GenerateStaticKey() (StaticKey, error) {
	return cipherSuite.GenerateKeypair(rand.Reader)
}

// StaticKeyFromPrivate rebuilds a keypair from its 32-byte private
// half.
func StaticKeyFromPrivate(priv []byte) (StaticKey, error) {
	if len(priv) != 32 {
		return StaticKey{}, fmt.Errorf("link: static private key must be 32 bytes, got %d", len(priv))
	}
	pub, err := x25519Public(priv)
	if err != nil {
		return StaticKey{}, err
	}
	return StaticKey{Private: append([]byte(nil), priv...), Public: pub}, nil
}

// EncodeServerKey renders a server public key the way install
// commands, bundles and the agent's state files carry it: unpadded
// URL-safe base64 (43 characters, shell-safe without quoting).
func EncodeServerKey(pub []byte) string {
	return base64.RawURLEncoding.EncodeToString(pub)
}

// ParseServerKey is the inverse of EncodeServerKey. Standard padded
// base64 is accepted too, for keys pasted from other tools.
func ParseServerKey(s string) ([]byte, error) {
	s = strings.TrimSpace(s)
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		b, err = base64.StdEncoding.DecodeString(s)
	}
	if err != nil {
		return nil, fmt.Errorf("link: server key is not base64: %w", err)
	}
	if len(b) != 32 {
		return nil, fmt.Errorf("link: server key must be 32 bytes, got %d", len(b))
	}
	return b, nil
}

// NormalizeHost reduces a hostname (optionally with a port, optionally
// a bracketed IPv6 literal) to the canonical form bound into the
// handshake: lower case, no port, no brackets, no trailing dot.
func NormalizeHost(hostport string) string {
	h := strings.TrimSpace(hostport)
	if host, _, err := net.SplitHostPort(h); err == nil {
		h = host
	}
	h = strings.TrimSuffix(strings.TrimPrefix(h, "["), "]")
	return strings.TrimSuffix(strings.ToLower(h), ".")
}

// KeyResolver returns the server static keypair for a key id. It
// returns ErrUnknownServerKey (possibly wrapped) when the id is not a
// live key.
type KeyResolver func(id KeyID) (StaticKey, error)

// StaticKeys is a KeyResolver over a fixed set of keys, for tests and
// simple embeddings.
func StaticKeys(keys ...StaticKey) KeyResolver {
	return func(id KeyID) (StaticKey, error) {
		for _, k := range keys {
			if KeyIDOf(k.Public) == id {
				return k, nil
			}
		}
		return StaticKey{}, ErrUnknownServerKey
	}
}

// ServerConfig is what the responder side of both handshakes needs.
type ServerConfig struct {
	// Keys resolves the server static key the agent pinned. Required.
	Keys KeyResolver
	// AllowHost reports whether the server answers for a (normalized)
	// hostname. Nil accepts every hostname.
	AllowHost func(host string) bool
}

// preamble is the cleartext header in front of every first handshake
// message: version(1) | key id(8) | host length(1) | host.
type preamble struct {
	keyID KeyID
	host  string
}

func (p preamble) marshal() []byte {
	out := make([]byte, 0, 1+KeyIDLen+1+len(p.host))
	out = append(out, NoiseWireVersion)
	out = append(out, p.keyID[:]...)
	out = append(out, byte(len(p.host)))
	return append(out, p.host...)
}

// parsePreamble splits b into the preamble and the Noise message that
// follows it.
func parsePreamble(b []byte) (preamble, []byte, error) {
	const fixed = 1 + KeyIDLen + 1
	if len(b) < fixed {
		return preamble{}, nil, ErrBadPreamble
	}
	if b[0] != NoiseWireVersion {
		return preamble{}, nil, fmt.Errorf("%w: wire version %d, want %d", ErrBadPreamble, b[0], NoiseWireVersion)
	}
	var p preamble
	copy(p.keyID[:], b[1:1+KeyIDLen])
	n := int(b[1+KeyIDLen])
	if len(b) < fixed+n {
		return preamble{}, nil, ErrBadPreamble
	}
	p.host = string(b[fixed : fixed+n])
	return p, b[fixed+n:], nil
}

// prologue binds the wire version, the purpose and the hostname into
// the handshake hash.
func prologue(purpose, host string) []byte {
	return []byte(fmt.Sprintf("%s/%d\x00%s\x00%s", prologueLabel, NoiseWireVersion, purpose, host))
}

// newPreamble validates and normalizes the client-side inputs.
func newPreamble(serverKey []byte, host string) (preamble, error) {
	if len(serverKey) != 32 {
		return preamble{}, fmt.Errorf("link: pinned server key must be 32 bytes, got %d", len(serverKey))
	}
	h := NormalizeHost(host)
	if h == "" || len(h) > maxHostLen {
		return preamble{}, fmt.Errorf("link: invalid server hostname %q", host)
	}
	return preamble{keyID: KeyIDOf(serverKey), host: h}, nil
}

// resolveResponder checks the preamble against cfg and returns the
// static key and the prologue for the responder side.
func resolveResponder(cfg ServerConfig, p preamble, purpose string) (StaticKey, []byte, error) {
	if cfg.Keys == nil {
		return StaticKey{}, nil, errors.New("link: server has no static keys configured")
	}
	if cfg.AllowHost != nil && !cfg.AllowHost(p.host) {
		return StaticKey{}, nil, fmt.Errorf("%w: %q", ErrHostNotAllowed, p.host)
	}
	key, err := cfg.Keys(p.keyID)
	if err != nil {
		return StaticKey{}, nil, fmt.Errorf("%w: %s: %v", ErrUnknownServerKey, p.keyID, err)
	}
	return key, prologue(purpose, p.host), nil
}

// writeMsg writes one length-prefixed (u16, big-endian) message.
func writeMsg(w io.Writer, msg []byte) error {
	if len(msg) > noise.MaxMsgLen {
		return fmt.Errorf("link: message of %d bytes exceeds the Noise limit", len(msg))
	}
	buf := make([]byte, 2+len(msg))
	binary.BigEndian.PutUint16(buf, uint16(len(msg)))
	copy(buf[2:], msg)
	_, err := w.Write(buf)
	return err
}

// readMsg reads one length-prefixed message.
func readMsg(r io.Reader) ([]byte, error) {
	var hdr [2]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return nil, err
	}
	msg := make([]byte, binary.BigEndian.Uint16(hdr[:]))
	if _, err := io.ReadFull(r, msg); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, io.ErrUnexpectedEOF
		}
		return nil, err
	}
	return msg, nil
}
