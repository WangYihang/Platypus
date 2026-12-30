package pluginbundle

import (
	"fmt"
	"strings"
	"sync"

	"github.com/jedisct1/go-minisign"
)

// SystemPublisherKey is the minisign public key of the Platypus system
// plugin publisher: the same key as
// internal/server/sysplugins/embedded/system-plugins/publisher.pub
// (TestSystemPublisherKeyMatchesEmbedded keeps the two equal). A
// rotation of the system signing key must update both.
const SystemPublisherKey = "untrusted comment: Platypus system publisher\n" +
	"RWT2xBw2Z+4g+0/yV1fZ1ZS+g7n4wUqs2k1q8Z5W/QomyMfyDJIhv43V\n"

var systemPublisher = sync.OnceValues(func() (minisign.PublicKey, string) {
	pk, id, err := LoadPublicKeyFromBytes([]byte(SystemPublisherKey))
	if err != nil {
		// A compile-time constant; a bad value fails every test.
		panic("plugin: compiled-in system publisher key: " + err.Error())
	}
	return pk, id
})

// SystemPublisher is SystemPublisherKey parsed, and its key id.
func SystemPublisher() (minisign.PublicKey, string) { return systemPublisher() }

// SystemPublisherKeyID is the key id of SystemPublisherKey.
func SystemPublisherKeyID() string {
	_, id := SystemPublisher()
	return id
}

// IsSystemPublisherKey reports whether pk is the compiled-in system
// publisher key.
func IsSystemPublisherKey(pk minisign.PublicKey) bool {
	sys, _ := SystemPublisher()
	return PublicKeyLine(sys) == PublicKeyLine(pk)
}

// ReservedIDPrefix starts the ids of the plugins that come with Platypus.
const ReservedIDPrefix = "com.platypus."

// IsReservedID reports whether id is reserved for the plugins that come with
// Platypus.
func IsReservedID(id string) bool { return strings.HasPrefix(id, ReservedIDPrefix) }

// ReservedSignerOK reports whether a bundle with this id may be signed by pk,
// where systemKey is the one key an agent trusts for reserved ids. A
// non-reserved id may be signed by anyone; a reserved id only by systemKey.
func ReservedSignerOK(id string, pk, systemKey minisign.PublicKey) bool {
	return !IsReservedID(id) || PublicKeyLine(pk) == PublicKeyLine(systemKey)
}

// CheckReservedSigner refuses a reserved id whose bundle is not signed by the
// system publisher key compiled into this build. Every agent applies it, not
// only a look-only one: a deployment that runs plugins of its own build
// compiles the agent with its own key (that key's id is then this build's
// system key id), so from any agent's side there is exactly one trusted system
// key. The server's own-key leeway (MaySignID) is a server concern; an agent
// never trusts a reserved id signed by anything but its built-in key.
func CheckReservedSigner(id string, pk minisign.PublicKey) error {
	sys, _ := SystemPublisher()
	if !ReservedSignerOK(id, pk, sys) {
		return fmt.Errorf("plugin id %q is reserved for the system publisher, but its bundle is signed with a different key", id)
	}
	return nil
}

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
	return err == nil && PublicKeyLine(ownPK) == PublicKeyLine(pk)
}
