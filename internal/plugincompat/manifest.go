package plugincompat

import (
	"fmt"

	"gopkg.in/yaml.v3"
)

// ManifestFeatures reads requires_features from a plugin.yaml: the features of
// an agent the plugin needs beyond its wasm imports. An unknown name is no
// error; no agent has it, so they all need an upgrade. Agents from before #411
// ignore the key, later ones refuse the install themselves.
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
