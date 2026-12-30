package link

// The secure channel of the agent link and of enrollment, end to end inside
// the WebSocket or the POST, as proxies on the way may end TLS. The agent
// knows the server's static key since its install.
//
//   - Link: Noise XK. The agent proves its identity in the third message, so
//     its certificate has forward secrecy and a recording cannot be replayed.
//   - Enrollment: Noise NK, one round trip in one HTTP request.
//
// A cleartext preamble (wire version, server key id, dialled hostname) comes
// first, so that the server can pick its key. It is bound into the Noise
// prologue: changing it breaks the handshake.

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
	"strconv"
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
	// ErrKeyNotRead means that the server could not look the pinned key up, so
	// it says nothing about the key: try again.
	ErrKeyNotRead = errors.New("link: the server could not read its key")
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

// CheckEndpoint refuses a server address that is not HOST:PORT.
func CheckEndpoint(endpoint string) error {
	host, port, err := net.SplitHostPort(endpoint)
	if err != nil || host == "" {
		return fmt.Errorf("%q is not HOST:PORT", endpoint)
	}
	// A hostname, an IPv4 or an IPv6 address (brackets already stripped, so it
	// may carry ":"). Nothing else: the endpoint is pasted into install
	// commands, and a quote or a space there would break out of them. A "%zone"
	// is allowed only on an IPv6 address (which has ":"), and only once with a
	// non-empty zone, so "%" cannot appear in an ordinary hostname. An
	// internationalised name must be given in its xn-- (punycode) form.
	name := host
	if before, zone, found := strings.Cut(host, "%"); found {
		if !strings.Contains(before, ":") || zone == "" || strings.ContainsRune(zone, '%') {
			return fmt.Errorf("host %q is not a hostname or IP address", host)
		}
		name = before + zone // the rest is checked below, with the "%" removed
	}
	if i := strings.IndexFunc(name, func(r rune) bool { return !endpointHostRune(r) }); i >= 0 {
		return fmt.Errorf("host %q is not a hostname or IP address", host)
	}
	return CheckPort(port)
}

// endpointHostRune reports whether r may appear in an endpoint host: ASCII
// letters and digits, and . : - _ (so a hostname, an IPv4 or an IPv6 address).
// Anything else is refused — a quote or space would break out of the install
// commands the endpoint is pasted into, and an internationalised name must be
// given in its xn-- (punycode) form.
func endpointHostRune(r rune) bool {
	switch {
	case r >= '0' && r <= '9', r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z':
		return true
	case r == '.' || r == ':' || r == '-' || r == '_':
		return true
	default:
		return false
	}
}

// SameEndpoint reports whether a and b, both HOST:PORT, are the same address.
func SameEndpoint(a, b string) bool {
	_, portA, _ := net.SplitHostPort(a)
	_, portB, _ := net.SplitHostPort(b)
	return portA == portB && NormalizeHost(a) == NormalizeHost(b)
}

// CheckPort refuses a port that is not a number from 1 to 65535.
func CheckPort(port string) error {
	if n, err := strconv.ParseUint(port, 10, 16); err != nil || n == 0 {
		return fmt.Errorf("port %q is not a number from 1 to 65535", port)
	}
	return nil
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
	if err != nil && !errors.Is(err, ErrUnknownServerKey) {
		return StaticKey{}, nil, fmt.Errorf("%w: %s: %w", ErrKeyNotRead, p.keyID, err)
	}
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
