package plugin

import (
	"errors"
	"fmt"
	"os"

	"github.com/jedisct1/go-minisign"

	"github.com/WangYihang/Platypus/internal/pluginbundle"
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

// ErrPublisherKeyConflict marks an install whose publisher key differs
// from the key the agent already pins for that key id.
var ErrPublisherKeyConflict = errors.New("plugin: publisher key conflicts with the pinned key for its key id")

// checkPublisherPin refuses pk when its key id is pinned to another
// key: the compiled-in system key, or the key stored on first use.
func (r *Registry) checkPublisherPin(keyID string, pk minisign.PublicKey) error {
	if keyID == pluginbundle.SystemPublisherKeyID() {
		if !pluginbundle.IsSystemPublisherKey(pk) {
			return fmt.Errorf("%w: key id %s is the system publisher's, but the key differs from the one compiled into this agent", ErrPublisherKeyConflict, keyID)
		}
		return nil
	}
	stored, _, err := pluginbundle.LoadPublicKey(r.paths.PublisherKeyFile(keyID))
	switch {
	case errors.Is(err, os.ErrNotExist):
		return nil // first use
	case err != nil:
		return fmt.Errorf("%w: key id %s: stored key unreadable: %v", ErrPublisherKeyConflict, keyID, err)
	case pluginbundle.PublicKeyLine(stored) != pluginbundle.PublicKeyLine(pk):
		return fmt.Errorf("%w: key id %s is already pinned to a different key; refusing to replace it", ErrPublisherKeyConflict, keyID)
	}
	return nil
}
