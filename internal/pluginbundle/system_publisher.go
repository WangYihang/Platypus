package pluginbundle

import (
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
