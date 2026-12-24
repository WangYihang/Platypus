package accessdoc

import (
	"maps"
	"slices"
	"strings"
)

// Schema is the JSON Schema of the documents, for editors. perms are all
// permissions there are.
func Schema(perms []string) map[string]any {
	return map[string]any{
		"$schema": "https://json-schema.org/draft/2020-12/schema",
		"title":   "Platypus role or access token",
		"oneOf":   []any{schemaOf(KindRole, perms), schemaOf(KindToken, perms)},
	}
}

func schemaOf(kind string, perms []string) map[string]any {
	props := map[string]any{"$schema": map[string]any{"type": "string"}}
	var required []string
	for _, f := range fields {
		if !f.in(kind) {
			continue
		}
		one := maps.Clone(f.schema)
		one["description"] = f.about
		switch f.name {
		case "kind":
			one["const"] = kind
		case "permissions":
			one["items"] = map[string]any{"enum": withPatterns(perms)}
			if kind == KindToken {
				one["minItems"] = 1
			}
		}
		props[f.name] = one
		if f.required {
			required = append(required, f.name)
		}
	}
	return map[string]any{
		"title": kind, "type": "object", "properties": props, "required": required, "additionalProperties": false,
	}
}

// withPatterns are perms and a pattern for each kind of them.
func withPatterns(perms []string) []string {
	out := slices.Clone(perms)
	for _, s := range perms {
		kind, _, _ := strings.Cut(s, ":")
		out = append(out, kind+":*")
	}
	slices.Sort(out)
	return slices.Compact(out)
}
