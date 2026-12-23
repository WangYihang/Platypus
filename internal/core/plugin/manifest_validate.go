package plugin

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/santhosh-tekuri/jsonschema/v5"
	"gopkg.in/yaml.v3"

	"github.com/WangYihang/Platypus/internal/pluginbundle"
)

// ValidateConfig checks a configuration against the schema of the manifest.
// The error names the JSON pointer of the field and the broken rule. A
// configuration for another schema_version is refused: a new version may
// need a field that the old one does not have. The server does not call it
// yet, only the test of the template that `plugin new` writes.
func ValidateConfig(manifest *pluginbundle.Manifest, configJSON []byte, schemaVersion int) error {
	if manifest == nil {
		return errors.New("plugin: manifest is nil")
	}
	// The config block is optional. A plugin that doesn't declare a
	// schema accepts any (or no) config. PR 1 lands the validator
	// API; later PRs add stricter "no schema means no config
	// allowed" enforcement once the install path can carry rich
	// PluginSpecs end-to-end.
	if manifest.Config.Schema.IsZero() {
		if len(configJSON) > 0 && string(configJSON) != "null" && string(configJSON) != "{}" {
			return fmt.Errorf("plugin %q declares no config schema but a non-empty config was supplied", manifest.ID)
		}
		return nil
	}
	if manifest.Config.SchemaVersion != schemaVersion {
		return fmt.Errorf(
			"plugin %q config schema_version mismatch: spec has %d, manifest declares %d (re-author the config against the current schema)",
			manifest.ID, schemaVersion, manifest.Config.SchemaVersion,
		)
	}
	schemaJSON, err := yamlNodeToJSON(&manifest.Config.Schema)
	if err != nil {
		return fmt.Errorf("plugin %q: serialise config schema: %w", manifest.ID, err)
	}
	compiler := jsonschema.NewCompiler()
	if err := compiler.AddResource("plugin-config-schema.json", bytes.NewReader(schemaJSON)); err != nil {
		return fmt.Errorf("plugin %q: compile config schema: %w", manifest.ID, err)
	}
	schema, err := compiler.Compile("plugin-config-schema.json")
	if err != nil {
		return fmt.Errorf("plugin %q: compile config schema: %w", manifest.ID, err)
	}
	var configValue interface{}
	if len(configJSON) == 0 {
		// jsonschema treats nil and {} differently for `required:` —
		// passing nil makes the validator generate "expected object,
		// got null" which isn't what we want. Decode as the empty
		// object so missing required fields surface as the actual
		// "missing X" error.
		configValue = map[string]interface{}{}
	} else if err := json.Unmarshal(configJSON, &configValue); err != nil {
		return fmt.Errorf("plugin %q: parse config JSON: %w", manifest.ID, err)
	}
	if err := schema.Validate(configValue); err != nil {
		// jsonschema.ValidationError formats nicely by default; we
		// wrap it with the plugin id so callers can route the error
		// to the right "fix this plugin's config" UI surface.
		return fmt.Errorf("plugin %q: config validation failed: %w", manifest.ID, err)
	}
	return nil
}

// yamlNodeToJSON serialises a YAML node tree into JSON bytes. JSON
// Schema is conventionally JSON, but plugin manifests are YAML — we
// take the YAML path through and convert at the boundary so plugin
// authors don't have to switch encodings mid-file.
func yamlNodeToJSON(n *yaml.Node) ([]byte, error) {
	var v interface{}
	if err := n.Decode(&v); err != nil {
		return nil, err
	}
	v = normaliseYAMLValue(v)
	return json.Marshal(v)
}

// normaliseYAMLValue rewrites map[interface{}]interface{} (which
// gopkg.in/yaml.v3 emits for nested maps) into
// map[string]interface{} so encoding/json can serialise it. JSON
// keys must be strings; YAML keys can be anything, so we coerce
// non-string keys via fmt.Sprintf — schemas with non-string keys
// are pathological and very rare, but we don't want to panic.
func normaliseYAMLValue(v interface{}) interface{} {
	switch t := v.(type) {
	case map[string]interface{}:
		out := make(map[string]interface{}, len(t))
		for k, vv := range t {
			out[k] = normaliseYAMLValue(vv)
		}
		return out
	case map[interface{}]interface{}:
		out := make(map[string]interface{}, len(t))
		for k, vv := range t {
			out[fmt.Sprintf("%v", k)] = normaliseYAMLValue(vv)
		}
		return out
	case []interface{}:
		out := make([]interface{}, len(t))
		for i, vv := range t {
			out[i] = normaliseYAMLValue(vv)
		}
		return out
	default:
		return v
	}
}
