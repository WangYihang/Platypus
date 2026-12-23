// Package systemkey reads the key that signs the built-in plugins and the
// index of the plugin directory. It is only on the maintainer's computer.
package systemkey

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	plugin "github.com/WangYihang/Platypus/internal/agent/plugin"
)

// Path is where the key is, from the root of the repository.
const Path = "scripts/.system-signing.secret"

// Load reads the system key. A key that is missing, unreadable or not
// the one compiled into server and agents stops the run, so nothing is
// signed with a wrong key by accident; newKey allows a missing or
// other key, and never replaces one that is there.
func Load(newKey bool) (plugin.SecretKey, error) {
	where, err := filepath.Abs(Path)
	if err != nil {
		where = Path
	}
	data, err := os.ReadFile(Path)
	switch {
	case errors.Is(err, os.ErrNotExist) && newKey:
		return makeKey()
	case errors.Is(err, os.ErrNotExist):
		return plugin.SecretKey{}, fmt.Errorf("no signing key: looked for the system key %s in %s; "+
			"copy it there, or, for a rotation, make a new one with `task plugins:stage -- --new-key` (then every server and agent has to be rebuilt)",
			plugin.SystemPublisherKeyID(), where)
	case err != nil:
		return plugin.SecretKey{}, fmt.Errorf("read the signing key: %w", err)
	}
	sk, err := plugin.DecodeSecretKey(string(data))
	if err != nil {
		return plugin.SecretKey{}, fmt.Errorf("the signing key in %s is unreadable: %w", where, err)
	}
	if pk := sk.PublicKey(); !newKey && !plugin.IsSystemPublisherKey(pk) {
		return plugin.SecretKey{}, fmt.Errorf("%s holds the key %s, but servers and agents have %s compiled in; for a rotation, see `task plugins:stage -- --new-key`",
			where, plugin.HumanKeyID(pk), plugin.SystemPublisherKeyID())
	}
	return sk, nil
}

func makeKey() (plugin.SecretKey, error) {
	sk, _, err := plugin.GenerateKeyPair()
	if err != nil {
		return plugin.SecretKey{}, err
	}
	if err := os.MkdirAll(filepath.Dir(Path), 0o755); err != nil {
		return plugin.SecretKey{}, err
	}
	return sk, os.WriteFile(Path, []byte(plugin.EncodeSecretKey(sk)), 0o600)
}
