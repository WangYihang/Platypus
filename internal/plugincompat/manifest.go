package plugincompat

import (
	"fmt"

	"gopkg.in/yaml.v3"
)

// ManifestFeatures reads the requires_features list from a plugin.yaml.
//
// A plugin declares there the agent feature flags it depends on beyond
// its wasm imports. Names are not checked against the flags this
// server knows: a name no agent advertises yet simply reads as
// "needs agent upgrade: missing feature X". Agents built before #411
// ignore the key (their manifest decoding is not strict); later agents
// refuse the install themselves when they lack a named flag. An empty or nil manifest declares nothing.
func ManifestFeatures(manifest []byte) ([]string, error) {
	if len(manifest) == 0 {
		return nil, nil
	}
	var m struct {
		RequiresFeatures []string `yaml:"requires_features"`
	}
	if err := yaml.Unmarshal(manifest, &m); err != nil {
		return nil, fmt.Errorf("parse manifest: %w", err)
	}
	return NormalizeFeatures(m.RequiresFeatures), nil
}

// NormalizeFeatures drops empty names from a requires_features list
// and returns the rest sorted and de-duplicated.
func NormalizeFeatures(features []string) []string {
	var out []string
	for _, f := range features {
		if f != "" {
			out = append(out, f)
		}
	}
	return sortedUnique(out)
}
