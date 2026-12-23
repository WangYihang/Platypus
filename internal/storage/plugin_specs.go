package storage

import (
	"encoding/json"
	"fmt"

	"github.com/WangYihang/Platypus/internal/pluginbundle"
)

// PluginSpec is the atomic deployment unit for a plugin: which plugin,
// at which version, with which capabilities granted, and with which
// configuration overrides on top of the manifest's defaults. The same
// struct serialises across every layer that carries plugin deployment
// intent — enrollment_presets.plugin_specs, install_download_tokens.
// plugin_specs, hosts.plugin_specs, host_plugins, and the wire-side
// PluginInstallRequest.PluginSpec — so each layer's encode/decode goes
// through one helper rather than its own ad-hoc translation.
//
// ConfigOverrides goes to the agent as it is: a reference to a project
// secret, {"$secret": "sec_<id>"}, is stored and sent, never resolved.
type PluginSpec struct {
	PluginID string `json:"plugin_id"`
	Version  string `json:"version,omitempty"`
	// GrantedCapabilities uses the typed CapabilityID so the
	// compiler catches unknown families everywhere a PluginSpec
	// is constructed in Go. The on-the-wire JSON shape is the
	// same `["fs.read", ...]` array — encoding/json marshals
	// string-derived types as plain strings, so existing
	// consumers see no diff.
	//
	// Described as strings: callers pass on what a manifest declares,
	// which may be a family this server does not know.
	GrantedCapabilities []pluginbundle.CapabilityID `json:"granted_capabilities,omitempty" swaggertype:"array,string"`
	// ConfigOverrides holds the operator's deltas over the manifest's
	// schema defaults. json.RawMessage so we never round-trip through
	// a Go-typed AST: the schema is plugin-author-controlled, so the
	// server passes the bytes through and validates against the schema
	// elsewhere.
	ConfigOverrides json.RawMessage `json:"config_overrides,omitempty" swaggertype:"object"`
	// SchemaVersion pins which version of the manifest's config_schema
	// these overrides were authored against. The agent and the server
	// validator both refuse to apply a spec whose schema_version
	// doesn't match the manifest currently published — without that,
	// a manifest update that adds a required field would silently
	// produce undefined behaviour on every previously-deployed host.
	SchemaVersion int `json:"schema_version,omitempty"`
}

// EncodePluginSpecs marshals a slice of PluginSpec for storage in a
// TEXT column. Empty slices serialise as NULL so an unset field stays
// NULL rather than "[]" — keeps the "this preset has no plugins"
// signal crisp at the SQL level.
func EncodePluginSpecs(specs []PluginSpec) (interface{}, error) {
	if len(specs) == 0 {
		return nil, nil
	}
	b, err := json.Marshal(specs)
	if err != nil {
		return nil, fmt.Errorf("encode plugin specs: %w", err)
	}
	return string(b), nil
}

// DecodePluginSpecs unmarshals a stored TEXT column back into a slice.
// NULL or empty round-trips to nil — the inverse of EncodePluginSpecs.
func DecodePluginSpecs(s string) ([]PluginSpec, error) {
	if s == "" || s == "[]" {
		return nil, nil
	}
	var out []PluginSpec
	if err := json.Unmarshal([]byte(s), &out); err != nil {
		return nil, fmt.Errorf("decode plugin specs: %w", err)
	}
	return out, nil
}
