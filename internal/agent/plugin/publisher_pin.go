package plugin

import (
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"

	"github.com/jedisct1/go-minisign"
)

// Publisher key pinning.
//
// An install request carries the publisher's public key next to the
// signed wasm, so the signature alone only proves the plugin is what
// the server vouches for. The agent narrows that with pins:
//
//   - The system plugin publisher key is compiled into the agent
//     (SystemPublisherKey). An install, or a stored key, that claims
//     its key id with a different key is refused.
//   - Any other key id is trusted on first use: the key that first
//     installs a plugin under that id is stored in publishers/ and a
//     later install presenting a different key for the same id is
//     refused, logged, and reported back to the server as
//     publisher_key_conflict. Previously installed plugins therefore
//     keep resolving the key they were verified with.
//
// A new key id is still accepted on first use; pinning does not stop a
// server from introducing a publisher the agent has never seen.

// SystemPublisherKey is the minisign public key of the Platypus system
// plugin publisher: the same key as
// internal/server/sysplugins/embedded/system-plugins/publisher.pub
// (TestSystemPublisherKeyMatchesEmbedded keeps the two equal). A
// rotation of the system signing key must update both.
const SystemPublisherKey = "untrusted comment: Platypus system publisher\n" +
	"RWT2xBw2Z+4g+0/yV1fZ1ZS+g7n4wUqs2k1q8Z5W/QomyMfyDJIhv43V\n"

// ErrPublisherKeyConflict marks an install whose publisher key differs
// from the key the agent already pins for that key id.
var ErrPublisherKeyConflict = errors.New("plugin: publisher key conflicts with the pinned key for its key id")

var systemPublisher = sync.OnceValues(func() (minisign.PublicKey, string) {
	pk, id, err := LoadPublicKeyFromBytes([]byte(SystemPublisherKey))
	if err != nil {
		// A compile-time constant; a bad value fails every test.
		panic("plugin: compiled-in system publisher key: " + err.Error())
	}
	return pk, id
})

// SystemPublisherKeyID is the key id of SystemPublisherKey.
func SystemPublisherKeyID() string {
	_, id := systemPublisher()
	return id
}

func sameMinisignKey(a, b minisign.PublicKey) bool {
	return a.SignatureAlgorithm == b.SignatureAlgorithm && a.KeyId == b.KeyId && a.PublicKey == b.PublicKey
}

// checkPublisherPin refuses pk when its key id is pinned to another
// key: the compiled-in system key, or the key stored on first use.
func (r *Registry) checkPublisherPin(keyID string, pk minisign.PublicKey) error {
	if sys, sysID := systemPublisher(); keyID == sysID {
		if !sameMinisignKey(sys, pk) {
			return fmt.Errorf("%w: key id %s is the system publisher's, but the key differs from the one compiled into this agent", ErrPublisherKeyConflict, keyID)
		}
		return nil
	}
	stored, _, err := LoadPublicKey(r.paths.PublisherKeyFile(keyID))
	switch {
	case errors.Is(err, os.ErrNotExist):
		return nil // first use
	case err != nil:
		return fmt.Errorf("%w: key id %s: stored key unreadable: %v", ErrPublisherKeyConflict, keyID, err)
	case !sameMinisignKey(stored, pk):
		return fmt.Errorf("%w: key id %s is already pinned to a different key; refusing to replace it", ErrPublisherKeyConflict, keyID)
	}
	return nil
}

// IsSystemPublisherKey reports whether pk is the compiled-in system
// publisher key.
func IsSystemPublisherKey(pk minisign.PublicKey) bool {
	sys, _ := systemPublisher()
	return sameMinisignKey(sys, pk)
}

// ReservedIDPrefix starts the ids of the plugins that come with Platypus.
const ReservedIDPrefix = "com.platypus."

// MaySignID reports whether a plugin with this id may be signed with pk.
// Ids under ReservedIDPrefix are for the system publisher key and for own,
// the key file of the server's system bundle: another key when the operator
// runs plugins of their own build (--system-plugins-custom-key). own may
// be empty.
func MaySignID(id string, pk minisign.PublicKey, own []byte) bool {
	if !strings.HasPrefix(id, ReservedIDPrefix) || IsSystemPublisherKey(pk) {
		return true
	}
	ownPK, _, err := LoadPublicKeyFromBytes(own)
	return err == nil && sameMinisignKey(ownPK, pk)
}

// PublicKeyLine is the key line of pk's minisign .pub file (base64 of
// algorithm, key id and key): the key without its comment, the form
// the server stores and compares (#475).
func PublicKeyLine(pk minisign.PublicKey) string {
	body := append([]byte{}, pk.SignatureAlgorithm[:]...)
	body = append(body, pk.KeyId[:]...)
	body = append(body, pk.PublicKey[:]...)
	return base64.StdEncoding.EncodeToString(body)
}
