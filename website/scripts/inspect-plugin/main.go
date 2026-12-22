// Command inspect-plugin tells what an agent makes of plugin packages, for
// website/scripts/check-registry.mjs. It uses the agent's own code to read
// the manifest and to verify the signature, and never runs the plugin.
//
//	inspect-plugin <publisher.pub> <package directory> [...]
//
// It prints one JSON object per package.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	agentplugin "github.com/WangYihang/Platypus/internal/agent/plugin"
	"github.com/WangYihang/Platypus/internal/plugincompat"
)

type answer struct {
	Error        string                        `json:"error,omitempty"`
	ID           string                        `json:"id"`
	Version      string                        `json:"version"`
	Name         string                        `json:"name"`
	Author       string                        `json:"author"`
	OS           []string                      `json:"os"`
	Capabilities []agentplugin.CapabilityScope `json:"capabilities"`
}

func inspect(pubFile, dir string) (answer, error) {
	var a answer
	raw, err := os.ReadFile(filepath.Join(dir, "plugin.yaml")) //nolint:gosec // G304: the caller's own paths
	if err != nil {
		return a, err
	}
	m, err := agentplugin.ParseManifest(raw)
	if err != nil {
		return a, err
	}
	a = answer{ID: m.ID, Version: m.Version, Name: m.Name, Author: m.Author.Name, OS: m.Runtime.OSTargets, Capabilities: m.CapabilityScopes()}
	pk, keyID, err := agentplugin.LoadPublicKey(pubFile)
	if err != nil {
		return a, err
	}
	if !agentplugin.KeyIDMatches(m.Signature.KeyID, pk) {
		return a, fmt.Errorf("the manifest names the key %q, the publisher's is %s", m.Signature.KeyID, keyID)
	}
	// ParseManifest refuses names with a path.
	wasmFile := filepath.Join(dir, m.Runtime.Entry)
	if err := agentplugin.VerifyWasmFile(pk, wasmFile, filepath.Join(dir, m.Signature.SigFile)); err != nil {
		return a, err
	}
	wasm, err := os.ReadFile(wasmFile) //nolint:gosec // G304: see above
	if err != nil {
		return a, err
	}
	imports, err := plugincompat.ParseImports(wasm)
	if err != nil {
		return a, err
	}
	needs := plugincompat.RequirementsOf(imports)
	needs.Features = m.RequiresFeatures
	agent := agentplugin.Advertisement()
	if v := plugincompat.Check(needs, plugincompat.Resolve(&agent)); !v.OK() {
		return a, errors.New(v.Reason())
	}
	return a, nil
}

func main() {
	if len(os.Args) < 3 {
		fmt.Fprintln(os.Stderr, "usage: inspect-plugin <publisher.pub> <package directory> [...]")
		os.Exit(2)
	}
	out := json.NewEncoder(os.Stdout)
	for _, dir := range os.Args[2:] {
		a, err := inspect(os.Args[1], dir)
		if err != nil {
			a.Error = err.Error()
		}
		if err := out.Encode(a); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
}
