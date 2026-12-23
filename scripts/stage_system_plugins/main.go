// stage_system_plugins is a one-shot helper used to populate
// internal/server/sysplugins/embedded/ from the rust artefacts under
// examples/plugins/system/. Run via:
//
//	go run ./scripts/stage_system_plugins
//
// from the repo root, AFTER `cargo build --release --target
// wasm32-unknown-unknown` in each plugin directory.
//
// On every run it:
//  1. Reads the system signing key at scripts/.system-signing.secret
//     (gitignored) and stops when it is not there or not the key
//     compiled into server and agents. --new-key makes one, for a
//     rotation (docs/plugins/SECURITY.md). The public key is staged at
//     internal/server/sysplugins/embedded/system-plugins/publisher.pub.
//  2. For each plugin under examples/plugins/system/<dir>/:
//     - rewrites its plugin.yaml signature.key_id to match the
//     system key,
//     - locates target/wasm32-unknown-unknown/release/<entry>.wasm,
//     - signs both files,
//     - copies plugin.yaml + .wasm + .minisig into
//     internal/server/sysplugins/embedded/system-plugins/<plugin-id>/<version>/,
//     removing any other staged version of that plugin.
//  3. Verifies every staged package as a server and an agent do, also
//     those it did not write, and fails when one is wrong or its
//     signature does not cover plugin.yaml.
//
// The staged tree is what go:embed pulls into the server binary. The
// server's reconciler falls back to it when <data-dir>/system-plugins/
// is empty.
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/jedisct1/go-minisign"
	"gopkg.in/yaml.v3"

	"github.com/WangYihang/Platypus/internal/pluginbundle"
)

const (
	pluginsRoot   = "examples/plugins/system"
	stagedRoot    = "internal/server/sysplugins/embedded/system-plugins"
	secretPath    = "scripts/.system-signing.secret"
	publisherName = "untrusted comment: Platypus system publisher"
)

type manifestSnippet struct {
	ID      string `yaml:"id"`
	Version string `yaml:"version"`
	Runtime struct {
		Entry string `yaml:"entry"`
	} `yaml:"runtime"`
}

func main() {
	newKey := flag.Bool("new-key", false, "make a new system key when there is none")
	flag.Parse()
	if err := run(*newKey); err != nil {
		fmt.Fprintln(os.Stderr, "stage_system_plugins:", err)
		os.Exit(1)
	}
}

func run(newKey bool) error {
	sk, err := loadKey(newKey)
	if err != nil {
		return err
	}
	pk := sk.PublicKey()

	if err := os.MkdirAll(stagedRoot, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(stagedRoot, "publisher.pub"),
		[]byte(pluginbundle.EncodePublicKey(pk, publisherName)), 0o644); err != nil {
		return fmt.Errorf("write publisher.pub: %w", err)
	}

	plugins, err := os.ReadDir(pluginsRoot)
	if err != nil {
		return fmt.Errorf("read %s: %w", pluginsRoot, err)
	}
	staged := 0
	for _, d := range plugins {
		if !d.IsDir() {
			continue
		}
		dir := filepath.Join(pluginsRoot, d.Name())
		manifestPath := filepath.Join(dir, "plugin.yaml")
		raw, err := os.ReadFile(manifestPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "  skip %s: %v\n", d.Name(), err)
			continue
		}
		var ms manifestSnippet
		if err := yaml.Unmarshal(raw, &ms); err != nil {
			fmt.Fprintf(os.Stderr, "  skip %s: %v\n", d.Name(), err)
			continue
		}
		if ms.ID == "" || ms.Version == "" || ms.Runtime.Entry == "" {
			fmt.Fprintf(os.Stderr, "  skip %s: incomplete manifest\n", d.Name())
			continue
		}
		wasmPath := filepath.Join(dir, "target/wasm32-unknown-unknown/release", ms.Runtime.Entry)
		wasmBytes, err := os.ReadFile(wasmPath)
		if err != nil {
			return fmt.Errorf("%s is not built (run `task plugins:stage`): %w", d.Name(), err)
		}

		stagedDir := filepath.Join(stagedRoot, ms.ID, ms.Version)
		if err := pruneOtherVersions(filepath.Join(stagedRoot, ms.ID), ms.Version); err != nil {
			return err
		}
		if err := os.MkdirAll(stagedDir, 0o755); err != nil {
			return err
		}
		manifest := pluginbundle.SetKeyID(raw, pk)
		sig, err := pluginbundle.SignPackage(sk, manifest, wasmBytes)
		if err != nil {
			return fmt.Errorf("sign %s: %w", ms.ID, err)
		}
		if err := os.WriteFile(filepath.Join(stagedDir, "plugin.yaml"), manifest, 0o644); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(stagedDir, ms.Runtime.Entry),
			wasmBytes, 0o644); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(stagedDir, ms.Runtime.Entry+".minisig"), sig, 0o644); err != nil {
			return err
		}
		fmt.Printf("  staged %s@%s -> %s\n", ms.ID, ms.Version, stagedDir)
		staged++
	}
	fmt.Printf("staged %d plugin(s) under %s with key %s\n", staged, stagedRoot, pluginbundle.HumanKeyID(pk))
	good, err := verifyStaged(stagedRoot, pk)
	fmt.Printf("verified: %d staged package(s) have a signature that covers wasm and plugin.yaml\n", good)
	return err
}

// verifyStaged checks every package under root as a server and an agent
// do. It returns how many are right and an error naming the others.
func verifyStaged(root string, pk minisign.PublicKey) (int, error) {
	dirs, err := filepath.Glob(filepath.Join(root, "*", "*"))
	if err != nil {
		return 0, err
	}
	good := 0
	var wrong []error
	for _, dir := range dirs {
		if err := verifyDir(dir, pk); err != nil {
			wrong = append(wrong, fmt.Errorf("%s: %w", dir, err))
			continue
		}
		good++
	}
	return good, errors.Join(wrong...)
}

func verifyDir(dir string, pk minisign.PublicKey) error {
	manifest, err := os.ReadFile(filepath.Join(dir, "plugin.yaml"))
	if err != nil {
		return err
	}
	m, err := pluginbundle.ParseManifest(manifest)
	if err != nil {
		return err
	}
	wasm, err := os.ReadFile(filepath.Join(dir, m.Runtime.Entry))
	if err != nil {
		return err
	}
	sig, err := os.ReadFile(filepath.Join(dir, m.Runtime.Entry+".minisig"))
	if err != nil {
		return err
	}
	if _, err := pluginbundle.VerifyPackage(pk, manifest, wasm, sig); err != nil {
		return err
	}
	if want := filepath.Join(m.ID, m.Version); !strings.HasSuffix(dir, want) {
		return fmt.Errorf("holds %s", want)
	}
	return nil
}

// pruneOtherVersions removes every staged version of a plugin except
// keep. The reconciler only ever installs the highest staged version,
// so superseded directories would just bloat the server binary (and
// keep shipping old wasm in it).
func pruneOtherVersions(pluginDir, keep string) error {
	entries, err := os.ReadDir(pluginDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	for _, e := range entries {
		if e.Name() == keep {
			continue
		}
		if err := os.RemoveAll(filepath.Join(pluginDir, e.Name())); err != nil {
			return err
		}
		fmt.Printf("  pruned %s\n", filepath.Join(pluginDir, e.Name()))
	}
	return nil
}

// loadKey reads the system key. A key that is missing, unreadable or not
// the one compiled into server and agents stops the run, so a batch is
// never signed with a wrong key by accident; newKey allows a missing or
// other key, and never replaces one that is there.
func loadKey(newKey bool) (pluginbundle.SecretKey, error) {
	where, err := filepath.Abs(secretPath)
	if err != nil {
		where = secretPath
	}
	data, err := os.ReadFile(secretPath)
	switch {
	case errors.Is(err, os.ErrNotExist) && newKey:
		return makeKey()
	case errors.Is(err, os.ErrNotExist):
		return pluginbundle.SecretKey{}, fmt.Errorf("no signing key: looked for the system key %s in %s; "+
			"copy it there, or pass --new-key to make a new one (then every server and agent has to be rebuilt)",
			pluginbundle.SystemPublisherKeyID(), where)
	case err != nil:
		return pluginbundle.SecretKey{}, fmt.Errorf("read the signing key: %w", err)
	}
	sk, err := pluginbundle.DecodeSecretKey(string(data))
	if err != nil {
		return pluginbundle.SecretKey{}, fmt.Errorf("the signing key in %s is unreadable: %w", where, err)
	}
	if pk := sk.PublicKey(); !newKey && !pluginbundle.IsSystemPublisherKey(pk) {
		return pluginbundle.SecretKey{}, fmt.Errorf("%s holds the key %s, but servers and agents have %s compiled in; pass --new-key if this is a rotation",
			where, pluginbundle.HumanKeyID(pk), pluginbundle.SystemPublisherKeyID())
	}
	return sk, nil
}

func makeKey() (pluginbundle.SecretKey, error) {
	sk, _, err := pluginbundle.GenerateKeyPair()
	if err != nil {
		return pluginbundle.SecretKey{}, err
	}
	if err := os.MkdirAll(filepath.Dir(secretPath), 0o755); err != nil {
		return pluginbundle.SecretKey{}, err
	}
	return sk, os.WriteFile(secretPath, []byte(pluginbundle.EncodeSecretKey(sk)), 0o600)
}
