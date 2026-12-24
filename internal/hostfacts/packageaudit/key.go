package packageaudit

import (
	"crypto/sha1" //nolint:gosec // G505: what the fingerprint of an OpenPGP key of version 4 is
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Key is a public key that the package manager trusts. The key itself is
// not kept.
type Key struct {
	Manager string `json:"manager"`
	// Error says why it could not be read; then there is no fingerprint.
	Error           string `json:"error,omitempty"`
	Fingerprint     string `json:"fingerprint,omitempty" jsonschema:"In hex: of an OpenPGP key its own, of a key of apk the SHA-256."`
	Name            string `json:"name,omitempty" jsonschema:"Whom the key says it belongs to. Anyone can write anything there."`
	CreatedUnix     int64  `json:"created_unix,omitempty"`
	AllRepositories bool   `json:"all_repositories" jsonschema:"It counts for every repository, not only for its own."`
	Path            string `json:"path,omitempty" jsonschema:"Absent for the RPM database."`
}

func (k *Key) words() string { return words(k.Name, k.Fingerprint, k.Path) }

// Formats of a key as collected.
const (
	formatOpenPGP     = "openpgp"
	formatPEM         = "pem"
	formatFingerprint = "fingerprint"
)

// readKey never fails on a key, only on an item that is none.
func readKey(raw json.RawMessage) (*Key, error) {
	var in struct {
		Key
		Format string `json:"format"`
		Data   string `json:"data"`
	}
	err := json.Unmarshal(raw, &in)
	k := &in.Key
	if err != nil || in.Format == formatFingerprint {
		k.Fingerprint = strings.ToUpper(in.Data)
		return k, err
	}
	k.read(in.Format, in.Data)
	return k, nil
}

func (k *Key) read(format, data string) {
	b, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(data), ""))
	switch {
	case err != nil:
		k.Error = "not base64"
	case format == formatOpenPGP:
		if err := k.openPGP(b); err != nil {
			k.Error = err.Error()
		}
	case format == formatPEM:
		k.Fingerprint, k.Name = fmt.Sprintf("%X", sha256.Sum256(b)), baseName(k.Path)
	default:
		k.Error = "a format that this server does not know"
	}
}

// Packets of OpenPGP (RFC 9580, section 5).
const (
	publicKeyPacket = 6
	userIDPacket    = 13
)

// openPGP reads the first key of b and its first name.
func (k *Key) openPGP(b []byte) error {
	for len(b) > 0 {
		tag, body, rest, err := packet(b)
		if err != nil {
			return err
		}
		switch {
		case tag == publicKeyPacket && k.Fingerprint == "":
			if err := k.publicKey(body); err != nil {
				return err
			}
		case tag == publicKeyPacket:
			return nil // the next key
		case tag == userIDPacket && k.Fingerprint != "":
			k.Name = strings.ToValidUTF8(string(body[:min(len(body), 300)]), "")
			return nil
		}
		b = rest
	}
	if k.Fingerprint == "" {
		return errors.New("not an OpenPGP key")
	}
	return nil
}

func (k *Key) publicKey(body []byte) error {
	if len(body) < 6 || len(body) > 0xffff {
		return errors.New("not an OpenPGP key")
	}
	if body[0] != 4 {
		return fmt.Errorf("an OpenPGP key of version %d", body[0])
	}
	h := sha1.New() //nolint:gosec // G401: see the import
	h.Write([]byte{0x99, byte(len(body) >> 8), byte(len(body))})
	h.Write(body)
	k.Fingerprint = fmt.Sprintf("%X", h.Sum(nil))
	k.CreatedUnix = int64(binary.BigEndian.Uint32(body[1:]))
	return nil
}

var errBroken = errors.New("a broken OpenPGP key")

// packet splits the first packet off b.
func packet(b []byte) (tag int, body, rest []byte, err error) {
	head, b := b[0], b[1:]
	tag = int(head & 0x3f)
	size, n := 1, uint64(0) // octets of the length, and the length
	switch old := head&0x40 == 0; {
	case head&0x80 == 0 || len(b) == 0 || old && head&3 == 3:
		return 0, nil, nil, errBroken
	case old:
		tag, size = tag>>2, 1<<(head&3)
	case b[0] == 0xff:
		b, size = b[1:], 4
	case b[0] >= 224: // the length of a part only
		return 0, nil, nil, errBroken
	case b[0] >= 192:
		size = 2
	}
	if len(b) < size {
		return 0, nil, nil, errBroken
	}
	for _, c := range b[:size] {
		n = n<<8 | uint64(c)
	}
	if head&0x40 != 0 && size == 2 {
		n -= 192<<8 - 192
	}
	if b = b[size:]; n > uint64(len(b)) {
		return 0, nil, nil, errBroken
	}
	return tag, b[:n], b[n:], nil
}
