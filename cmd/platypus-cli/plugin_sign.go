package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/WangYihang/Platypus/internal/pluginbundle"
)

// pluginSignCmd signs a plugin: one detached .minisig over the .wasm
// and plugin.yaml. Output defaults to <wasm>.minisig next to the wasm,
// the name the install and the agent expect.
type pluginSignCmd struct {
	Key      string `required:"" help:"Path to the secret key file produced by 'platypus-cli plugin keygen'."`
	Manifest string `required:"" help:"Path to the plugin.yaml to sign. Ship exactly this file: any later change needs a new signature."`
	Wasm     string `required:"" help:"Path to the .wasm artefact to sign."`
	Out      string `help:"Path to write the .minisig file. Defaults to <wasm>.minisig."`
	SetKeyID bool   `name:"set-key-id" help:"First write the id of --key into the manifest's signature.key_id."`
	Force    bool   `help:"Overwrite the output file if it already exists."`
}

func (c *pluginSignCmd) Run(_ *runContext) error {
	skBytes, err := os.ReadFile(c.Key)
	if err != nil {
		return fmt.Errorf("read key: %w", err)
	}
	sk, err := pluginbundle.DecodeSecretKey(string(skBytes))
	if err != nil {
		return fmt.Errorf("parse key: %w", err)
	}
	manifest, err := os.ReadFile(c.Manifest)
	if err != nil {
		return fmt.Errorf("read manifest: %w", err)
	}
	wasm, err := os.ReadFile(c.Wasm)
	if err != nil {
		return fmt.Errorf("read wasm: %w", err)
	}

	out, err := c.outPath()
	if err != nil {
		return err
	}
	if c.SetKeyID {
		manifest = pluginbundle.SetKeyID(manifest, sk.PublicKey())
	}
	m, err := pluginbundle.ParseManifest(manifest)
	if err != nil {
		return fmt.Errorf("%s: %w", c.Manifest, err)
	}
	if m.Runtime.Entry != filepath.Base(c.Wasm) {
		return fmt.Errorf("%s is for %s (runtime.entry), not %s", c.Manifest, m.Runtime.Entry, filepath.Base(c.Wasm))
	}
	sig, err := pluginbundle.SignPackage(sk, manifest, wasm)
	if err != nil {
		return fmt.Errorf("sign: %w", err)
	}
	if c.SetKeyID {
		if err := os.WriteFile(c.Manifest, manifest, 0o644); err != nil { //nolint:gosec // G306: a manifest is public
			return fmt.Errorf("write manifest: %w", err)
		}
	}
	// A signature is published alongside the artifact it signs;
	// world-readable is the point.
	if err := os.WriteFile(out, sig, 0o644); err != nil { //nolint:gosec // G306: signature is public by design
		return fmt.Errorf("write sig: %w", err)
	}
	fmt.Printf("Signed %s and %s -> %s\n", c.Manifest, c.Wasm, out)
	return nil
}

// outPath is where the signature goes.
func (c *pluginSignCmd) outPath() (string, error) {
	out := c.Out
	if out == "" {
		out = c.Wasm + ".minisig"
	}
	if !c.Force {
		if _, err := os.Stat(out); err == nil {
			return "", fmt.Errorf("refusing to overwrite existing %s (pass --force to override)", out)
		}
	}
	return out, nil
}
