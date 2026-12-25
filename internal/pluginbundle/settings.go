package pluginbundle

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// MaxConfigSchemaBytes is the largest schema that an agent reports and the
// server reads. A plugin with a larger one has no settings.
const MaxConfigSchemaBytes = 64 << 10

// SchemaJSON is the schema of the settings as JSON, nil without one.
func (c *ManifestConfig) SchemaJSON() ([]byte, error) {
	if c.Schema.IsZero() {
		return nil, nil
	}
	return yamlNodeToJSON(&c.Schema)
}

// DescribeSettings says in info which settings the plugin takes.
func (m *Manifest) DescribeSettings(info *v2pb.PluginInfo) {
	schema, err := m.Config.SchemaJSON()
	if err != nil || len(schema) == 0 || len(schema) > MaxConfigSchemaBytes {
		return
	}
	info.ConfigSchemaJson = schema
	info.ConfigSchemaVersion = uint32(m.Config.SchemaVersion) //nolint:gosec // G115: compared only
	info.ConfigSecretFields = m.Config.SecretFields
}

// SettingAt is what is at a JSON pointer of settings, ok=false if nothing is.
func SettingAt(settings any, pointer string) (value any, ok bool) {
	tokens, ok := pointerTokens(pointer)
	if !ok {
		return nil, false
	}
	for _, t := range tokens {
		if settings, ok = member(settings, t); !ok {
			return nil, false
		}
	}
	return settings, true
}

// SetSetting replaces what is at a JSON pointer of settings, if something is.
func SetSetting(settings any, pointer string, value any) {
	i := strings.LastIndex(pointer, "/")
	if i < 0 {
		return
	}
	parent := settings
	if i > 0 {
		var ok bool
		if parent, ok = SettingAt(settings, pointer[:i]); !ok {
			return
		}
	}
	last := unescapePointer(pointer[i+1:])
	if _, ok := member(parent, last); !ok {
		return
	}
	switch p := parent.(type) {
	case map[string]any:
		p[last] = value
	case []any:
		n, _ := strconv.Atoi(last)
		p[n] = value
	}
}

// WithinSetting reports whether a JSON pointer is that of field, or of
// something in it, however either is escaped.
func WithinSetting(pointer, field string) bool {
	at, ok := pointerTokens(pointer)
	in, isField := pointerTokens(field)
	return ok && isField && len(at) >= len(in) && slices.Equal(at[:len(in)], in)
}

func member(v any, token string) (any, bool) {
	switch t := v.(type) {
	case map[string]any:
		m, ok := t[token]
		return m, ok
	case []any:
		n, err := strconv.Atoi(token)
		// "01" is no index: errors about the entry name it "1".
		if err != nil || n < 0 || n >= len(t) || strconv.Itoa(n) != token {
			return nil, false
		}
		return t[n], true
	}
	return nil, false
}

func pointerTokens(pointer string) ([]string, bool) {
	rest, ok := strings.CutPrefix(pointer, "/")
	if !ok {
		return nil, false
	}
	tokens := strings.Split(rest, "/")
	for i := range tokens {
		tokens[i] = unescapePointer(tokens[i])
	}
	return tokens, true
}

func unescapePointer(token string) string {
	return strings.NewReplacer("~1", "/", "~0", "~").Replace(token)
}

// yamlNodeToJSON serialises a YAML node tree into JSON bytes. JSON
// Schema is conventionally JSON, but plugin manifests are YAML — we
// take the YAML path through and convert at the boundary so plugin
// authors don't have to switch encodings mid-file.
func yamlNodeToJSON(n *yaml.Node) ([]byte, error) {
	var v any
	if err := n.Decode(&v); err != nil {
		return nil, err
	}
	v = normaliseYAMLValue(v)
	return json.Marshal(v)
}

// normaliseYAMLValue turns map[interface{}]interface{}, as YAML can give, into
// map[string]interface{} for encoding/json. Keys that are no strings are
// formatted.
func normaliseYAMLValue(v any) any {
	switch t := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, vv := range t {
			out[k] = normaliseYAMLValue(vv)
		}
		return out
	case map[any]any:
		out := make(map[string]any, len(t))
		for k, vv := range t {
			out[fmt.Sprintf("%v", k)] = normaliseYAMLValue(vv)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, vv := range t {
			out[i] = normaliseYAMLValue(vv)
		}
		return out
	default:
		return v
	}
}
