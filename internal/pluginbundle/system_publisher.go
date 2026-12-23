package pluginbundle

import (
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
