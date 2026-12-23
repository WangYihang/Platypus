// resign_system_plugins signs every plugin under
// internal/server/sysplugins/embedded/system-plugins/ again with
// scripts/.system-signing.secret and sets signature.key_id, without building
// any wasm. For when the key changed and not all plugins were staged again.
//
//	go run ./scripts/resign_system_plugins
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/WangYihang/Platypus/internal/pluginbundle"
)

const (
	stagedRoot = "internal/server/sysplugins/embedded/system-plugins"
	secretPath = "scripts/.system-signing.secret"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "resign:", err)
		os.Exit(1)
	}
}

func run() error {
	skBytes, err := os.ReadFile(secretPath)
	if err != nil {
		return fmt.Errorf("read secret: %w", err)
	}
	sk, err := pluginbundle.DecodeSecretKey(string(skBytes))
	if err != nil {
		return fmt.Errorf("decode secret: %w", err)
	}

	walked := 0
	signed := 0
	err = filepath.WalkDir(stagedRoot, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() || !strings.HasSuffix(path, ".minisig") {
			return nil
		}
		walked++
		wasmPath := strings.TrimSuffix(path, ".minisig")
		wasmBytes, rdErr := os.ReadFile(wasmPath)
		if rdErr != nil {
			fmt.Fprintf(os.Stderr, "  skip %s: %v\n", path, rdErr)
			return nil
		}
		yamlPath := filepath.Join(filepath.Dir(wasmPath), "plugin.yaml")
		raw, err := os.ReadFile(yamlPath)
		if err != nil {
			return err
		}
		manifest := pluginbundle.SetKeyID(raw, sk.PublicKey())
		sig, err := pluginbundle.SignPackage(sk, manifest, wasmBytes)
		if err != nil {
			return fmt.Errorf("sign %s: %w", wasmPath, err)
		}
		if err := os.WriteFile(yamlPath, manifest, 0o644); err != nil {
			return err
		}
		if err := os.WriteFile(path, sig, 0o644); err != nil {
			return err
		}
		signed++
		fmt.Printf("  resigned %s\n", wasmPath)
		return nil
	})
	if err != nil {
		return err
	}
	fmt.Printf("resigned %d / %d minisig files (key %s)\n", signed, walked, pluginbundle.HumanKeyID(sk.PublicKey()))
	return nil
}
