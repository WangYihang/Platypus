package plugin

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/santhosh-tekuri/jsonschema/v5"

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
	// The config block is optional; without a schema only an empty config is
	// accepted.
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
	schemaJSON, err := manifest.Config.SchemaJSON()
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
	var configValue any
	if len(configJSON) == 0 {
		// jsonschema treats nil and {} differently for `required:` —
		// passing nil makes the validator generate "expected object,
		// got null" which isn't what we want. Decode as the empty
		// object so missing required fields surface as the actual
		// "missing X" error.
		configValue = map[string]any{}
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
