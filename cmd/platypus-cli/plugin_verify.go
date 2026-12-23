package main

import (
	"errors"
	"fmt"
	"os"

	"github.com/WangYihang/Platypus/internal/pluginbundle"
)

// pluginVerifyCmd is the standalone counterpart to the check the server
// and the agent make. Useful for plugin authors to confirm their
// signing flow works before publishing, and for operators auditing a
// third-party plugin out-of-band.
type pluginVerifyCmd struct {
	Pub      string `required:"" help:"Path to the publisher's public key file (minisign-format .pub)."`
	Manifest string `required:"" help:"Path to the plugin.yaml that was signed."`
	Wasm     string `required:"" help:"Path to the .wasm artefact whose signature is being verified."`
	Sig      string `help:"Path to the .minisig file. Defaults to <wasm>.minisig."`
}

func (c *pluginVerifyCmd) Run(_ *runContext) error {
	pk, keyID, err := pluginbundle.LoadPublicKey(c.Pub)
	if err != nil {
		return err
	}
	sigPath := c.Sig
	if sigPath == "" {
		sigPath = c.Wasm + ".minisig"
	}
	var files [3][]byte
	for i, path := range []string{c.Manifest, c.Wasm, sigPath} {
		if files[i], err = os.ReadFile(path); err != nil {
			return err
		}
	}
	m, err := pluginbundle.VerifyPackage(pk, files[0], files[1], files[2])
	if errors.Is(err, pluginbundle.ErrManifestNotSigned) {
		return fmt.Errorf("%w: the wasm is signed by %s, but the old way; sign again with `platypus-cli plugin sign --manifest`", err, keyID)
	}
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stdout, "OK: %s %s, %s and %s verified against publisher %s\n", m.ID, m.Version, c.Manifest, c.Wasm, keyID)
	return nil
}
