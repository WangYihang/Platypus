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
// "needs agent upgrade: missing feature X". Agents ignore the key
// (their manifest decoding is not strict), so declaring it is safe on
// any agent version. An empty or nil manifest declares nothing.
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
	var out []string
	for _, f := range m.RequiresFeatures {
		if f != "" {
			out = append(out, f)
		}
	}
	return sortedUnique(out), nil
}
