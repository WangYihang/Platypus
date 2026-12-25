package plugin

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"slices"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v5"

	"github.com/WangYihang/Platypus/internal/pluginbundle"
)

const (
	// maxSettingsBytes and maxSettingsList bound how long a check can take.
	maxSettingsBytes = 16 << 10
	maxSettingsList  = 1000
)

// refKeywords make a schema point elsewhere: to a file, an address, or itself.
var refKeywords = []string{"$ref", "$dynamicRef", "$recursiveRef"}

// CheckSettings checks settings against a schema that a host reported, so the
// schema is not trusted. The error names the setting and what is wrong with it,
// never the value of one that is in secretFields.
func CheckSettings(schemaJSON []byte, settings map[string]any, secretFields []string) error {
	raw, err := json.Marshal(settings)
	if err != nil {
		return err
	}
	if len(raw) > maxSettingsBytes {
		return fmt.Errorf("the settings have %d bytes; at most %d are possible", len(raw), maxSettingsBytes)
	}
	if hasLongList(settings) {
		return fmt.Errorf("a list in the settings has more than %d entries", maxSettingsList)
	}
	if len(schemaJSON) > pluginbundle.MaxConfigSchemaBytes {
		return errors.New("the plugin's schema of its settings is too large")
	}
	var parsed any
	if err := json.Unmarshal(schemaJSON, &parsed); err != nil {
		return fmt.Errorf("the plugin's schema of its settings: %w", err)
	}
	if hasReference(parsed) {
		return errors.New("the plugin's schema of its settings refers to others ($ref), which is not supported")
	}
	schema, err := compileSchema(schemaJSON)
	if err != nil {
		return fmt.Errorf("the plugin's schema of its settings: %w", err)
	}
	// Decoded again: the validator wants the types of encoding/json.
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return err
	}
	return describe(schema.Validate(value), value, secretFields)
}

// compileSchema compiles a schema without loading anything for it.
func compileSchema(schemaJSON []byte) (*jsonschema.Schema, error) {
	compiler := jsonschema.NewCompiler()
	compiler.LoadURL = func(address string) (io.ReadCloser, error) {
		return nil, fmt.Errorf("%s is not loaded", address)
	}
	const name = "plugin-config-schema.json"
	if err := compiler.AddResource(name, bytes.NewReader(schemaJSON)); err != nil {
		return nil, err
	}
	return compiler.Compile(name)
}

func hasLongList(v any) bool {
	switch t := v.(type) {
	case map[string]any:
		for _, x := range t {
			if hasLongList(x) {
				return true
			}
		}
	case []any:
		return len(t) > maxSettingsList || slices.ContainsFunc(t, hasLongList)
	}
	return false
}

func hasReference(v any) bool {
	switch t := v.(type) {
	case map[string]any:
		for k, x := range t {
			if slices.Contains(refKeywords, k) || hasReference(x) {
				return true
			}
		}
	case []any:
		return slices.ContainsFunc(t, hasReference)
	}
	return false
}

// describe turns an error of the validator into what the form shows: the first
// setting that does not fit, and why. The validator quotes values in some of
// its messages.
func describe(err error, settings any, secretFields []string) error {
	if err == nil {
		return nil
	}
	broken, ok := errors.AsType[*jsonschema.ValidationError](err)
	if !ok {
		return errors.New("the settings do not fit the plugin's schema")
	}
	for len(broken.Causes) > 0 {
		broken = broken.Causes[0]
	}
	at := broken.InstanceLocation
	if plain, err := url.PathUnescape(at); err == nil {
		at = plain
	}
	for _, field := range secretFields {
		if at == field || strings.HasPrefix(at, field+"/") {
			return fmt.Errorf("%s: the value of the secret does not fit the plugin's schema", at)
		}
		v, _ := pluginbundle.SettingAt(settings, field)
		if s, _ := v.(string); s != "" && strings.Contains(broken.Message, s) {
			return errors.New("the settings do not fit the plugin's schema")
		}
	}
	if at == "" {
		return errors.New(broken.Message)
	}
	return fmt.Errorf("%s: %s", at, broken.Message)
}
