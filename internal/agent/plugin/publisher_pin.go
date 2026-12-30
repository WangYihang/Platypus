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
// The server sends the publisher's key together with the signed wasm, so the
// signature alone only proves what the server vouches for. The agent pins
// keys:
//
//   - The key of the system plugins is compiled in (SystemPublisherKey).
//     Another key with its id is refused.
//   - Any other is trusted on first use and kept in publishers/. Later a
//     different key with that id is refused, logged and reported as
//     publisher_key_conflict.
//
// This does not stop a server from bringing in a publisher that the agent has
// never seen.

// ErrPublisherKeyConflict marks an install whose publisher key differs
// from the key the agent already pins for that key id.
var ErrPublisherKeyConflict = errors.New("plugin: publisher key conflicts with the pinned key for its key id")

// isSystemKey reports whether pk is this agent's trusted system publisher key
// (the compiled-in one, or the Options override).
func (r *Registry) isSystemKey(pk minisign.PublicKey) bool {
	return pluginbundle.PublicKeyLine(pk) == pluginbundle.PublicKeyLine(r.systemPK)
}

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
