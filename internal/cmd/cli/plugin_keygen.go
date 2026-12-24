package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"

	"github.com/WangYihang/Platypus/internal/pluginbundle"
)

// pluginKeygenCmd writes a new key pair: the public key in the format of
// minisign, sent with each install, and the secret key for `platypus-cli
// plugin sign --key`. Unlike minisign's, the secret file is not encrypted.
type pluginKeygenCmd struct {
	OutSecret string `name:"out-secret" required:"" help:"Path to write the secret key file. Keep this private."`
	OutPublic string `name:"out-public" required:"" help:"Path to write the public key file (sent with each install; agents pin it to its key id)."`
	Force     bool   `help:"Overwrite the output files if they already exist."`
}

func (c *pluginKeygenCmd) Run(_ *runContext) error {
	if !c.Force {
		for _, p := range []string{c.OutSecret, c.OutPublic} {
			if _, err := os.Stat(p); err == nil {
				return fmt.Errorf("refusing to overwrite existing %s (pass --force to override)", p)
			}
		}
	} else if err := os.Chmod(c.OutSecret, 0o600); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("write secret: %w", err) // a file that is there keeps its permissions
	}

	sk, pk, err := pluginbundle.GenerateKeyPair()
	if err != nil {
		return fmt.Errorf("keygen: %w", err)
	}

	// Write secret first (mode 0600); if that fails we don't leak a
	// pubkey for which there's no recoverable secret key.
	if err := os.WriteFile(c.OutSecret, []byte(pluginbundle.EncodeSecretKey(sk)), 0o600); err != nil {
		return fmt.Errorf("write secret: %w", err)
	}
	// 0644 is deliberate: this is the *public* half, meant to be
	// distributed and read by anyone verifying a plugin. The secret
	// key is written 0600 above.
	if err := os.WriteFile(c.OutPublic, []byte(pluginbundle.EncodePublicKey(pk, "")), 0o644); err != nil { //nolint:gosec // G306: public key, published by design
		// Best-effort cleanup of the orphaned secret so the operator
		// isn't left with a half-written keypair on disk.
		_ = os.Remove(c.OutSecret)
		return fmt.Errorf("write public: %w", err)
	}

	fmt.Printf("Generated keypair %s\n", pluginbundle.HumanKeyID(pk))
	fmt.Printf("  secret: %s (mode 0600)\n", c.OutSecret)
	fmt.Printf("  public: %s\n", c.OutPublic)
	fmt.Printf("\nPut %s in plugin.yaml as signature.key_id. The public key goes with\n", pluginbundle.HumanKeyID(pk))
	fmt.Printf("every install (platypus-cli plugin install --pubkey %s, or Install\n", c.OutPublic)
	fmt.Printf("from files in the web UI); each agent pins it to this key id on first use.\n")
	return nil
}
