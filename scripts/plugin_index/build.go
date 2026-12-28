package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jedisct1/go-minisign"
	"gopkg.in/yaml.v3"

	"github.com/WangYihang/Platypus/internal/pluginbundle"
	"github.com/WangYihang/Platypus/internal/pluginindex"
	"github.com/WangYihang/Platypus/pkg/version"
)

// entry is website/registry/<id>.yaml. website/registry/schema.json has the
// rules; here only what goes into the index is looked at.
type entry struct {
	ID         string   `yaml:"id"`
	Category   string   `yaml:"category"`
	Repository string   `yaml:"repository"`
	PublicKey  string   `yaml:"public_key"`
	Versions   []listed `yaml:"versions"`
	Withdrawn  []struct {
		Version string `yaml:"version"`
		Reason  string `yaml:"reason"`
	} `yaml:"withdrawn"`
}

type listed struct {
	Version   string `yaml:"version"`
	Manifest  file   `yaml:"manifest"`
	Wasm      file   `yaml:"wasm"`
	Signature file   `yaml:"signature"`
}

type file struct {
	URL    string `yaml:"url"`
	SHA256 string `yaml:"sha256"`
}

// build makes the index from the registry and the packages, and returns
// the manifests by "<id> <version>". It has no date yet.
func (d *directory) build() (*pluginindex.Index, map[string]*pluginbundle.Manifest, error) {
	names, err := filepath.Glob(filepath.Join(d.registry, "*.yaml"))
	if err != nil {
		return nil, nil, err
	}
	slices.Sort(names)
	idx, manifests := &pluginindex.Index{Plugins: []pluginindex.Entry{}}, map[string]*pluginbundle.Manifest{}
	for _, name := range names {
		raw, err := os.ReadFile(name)
		if err != nil {
			return nil, nil, err
		}
		var e entry
		dec := yaml.NewDecoder(bytes.NewReader(raw))
		dec.KnownFields(true)
		if err := dec.Decode(&e); err != nil {
			return nil, nil, fmt.Errorf("%s: %w", name, err)
		}
		if filepath.Base(name) != e.ID+".yaml" {
			return nil, nil, fmt.Errorf("%s: the id is %q", name, e.ID)
		}
		if err := d.add(idx, manifests, &e); err != nil {
			return nil, nil, fmt.Errorf("%s: %w", name, err)
		}
	}
	return idx, manifests, nil
}

func (d *directory) add(idx *pluginindex.Index, manifests map[string]*pluginbundle.Manifest, e *entry) error {
	for _, w := range e.Withdrawn {
		idx.Withdrawn = append(idx.Withdrawn, pluginindex.Withdrawn{PluginID: e.ID, Version: w.Version, Reason: strings.TrimSpace(w.Reason)})
	}
	pub := []byte("untrusted comment: publisher of " + e.ID + "\n" + e.PublicKey + "\n")
	pk, keyID, err := pluginbundle.LoadPublicKeyFromBytes(pub)
	if err != nil {
		return err
	}
	// Newest first, as the pages list them.
	slices.SortFunc(e.Versions, func(a, b listed) int { return version.Compare(b.Version, a.Version) })
	for _, v := range e.Versions {
		at := e.ID + "/" + v.Version + "/"
		m, err := readPackage(filepath.Join(d.packages, e.ID, v.Version), pk, v)
		if err != nil {
			return fmt.Errorf("%s: %w", v.Version, err)
		}
		if m.ID != e.ID || m.Version != v.Version {
			return fmt.Errorf("%s: plugin.yaml is %s %s", v.Version, m.ID, m.Version)
		}
		manifests[e.ID+" "+v.Version] = m
		idx.Plugins = append(idx.Plugins, pluginindex.Entry{
			PluginID: e.ID, Version: v.Version, LatestVersion: e.Versions[0].Version,
			Name: m.Name, Author: m.Author.Name, License: m.License, Homepage: m.Homepage,
			Description: strings.TrimSpace(m.Description), Repository: e.Repository,
			PublisherKeyID: keyID, PublisherPubkeyB64: base64.StdEncoding.EncodeToString(pub),
			ManifestURL: at + "plugin.yaml", WasmURL: at + m.Runtime.Entry, SignatureURL: at + m.Signature.SigFile,
			ManifestSHA256Hex: v.Manifest.SHA256, WasmSHA256Hex: v.Wasm.SHA256, SignatureSHA256Hex: v.Signature.SHA256,
			Capabilities: families(m), Tags: []string{e.Category}, OSTargets: m.Runtime.OSTargets, Translations: m.Translations,
		})
	}
	return nil
}

// readPackage returns the manifest of the package in dir, if its files are
// the listed ones and pk signed them.
func readPackage(dir string, pk minisign.PublicKey, v listed) (*pluginbundle.Manifest, error) {
	manifest, err := readSum(dir, "plugin.yaml", v.Manifest.SHA256)
	if err != nil {
		return nil, err
	}
	m, err := pluginbundle.ParseManifest(manifest)
	if err != nil {
		return nil, err
	}
	wasm, err := readSum(dir, m.Runtime.Entry, v.Wasm.SHA256)
	if err != nil {
		return nil, err
	}
	sig, err := readSum(dir, m.Signature.SigFile, v.Signature.SHA256)
	if err != nil {
		return nil, err
	}
	if _, err := pluginbundle.VerifyPackage(pk, manifest, wasm, sig); err != nil {
		return nil, err
	}
	return m, m.CheckTexts()
}

// families are the permissions of m by name, without the log every plugin
// has.
func families(m *pluginbundle.Manifest) []string {
	out := []string{}
	for _, c := range m.DeclaredCapabilities() {
		if c != pluginbundle.CapLog {
			out = append(out, string(c))
		}
	}
	return out
}

// readSum reads a file of a package, which has to be the reviewed one.
func readSum(dir, name, want string) ([]byte, error) {
	if name != filepath.Base(name) {
		return nil, fmt.Errorf("%q is not a file name", name)
	}
	b, err := os.ReadFile(filepath.Join(dir, name))
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("%w: run the check of the registry first, it downloads the packages", err)
	}
	if err != nil {
		return nil, err
	}
	if sum := sha256.Sum256(b); hex.EncodeToString(sum[:]) != want {
		return nil, fmt.Errorf("%s: the sha256 is %x, the registry says %s", filepath.Join(dir, name), sum, want)
	}
	return b, nil
}
