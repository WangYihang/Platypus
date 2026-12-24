// api_types writes the types of the web UI's API from docs/swagger.json, so
// that what the server says about an answer is said once, in Go. Run it with
// `task gen -- swagger`; the UI gives the types its own names in
// desktop/frontend/src/lib/api.
//
// It is a program of our own because the known generators cannot be used here
// (December 2026): openapi-typescript and @hey-api/openapi-ts need the compiler
// API that TypeScript 7 no longer has, and swagger-typescript-api makes a
// field that can be null optional, which hides the null.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
)

// schema is the part of a Swagger 2.0 schema that swag writes. A keyword that
// is not here fails the run: ignoring it could make a type wrong.
type schema struct {
	Ref         string             `json:"$ref"`
	AllOf       []*schema          `json:"allOf"`
	Type        string             `json:"type"`
	Enum        []any              `json:"enum"`
	Items       *schema            `json:"items"`
	Properties  map[string]*schema `json:"properties"`
	Required    []string           `json:"required"`
	Values      *additional        `json:"additionalProperties"`
	Nullable    bool               `json:"x-nullable"`
	Description string             `json:"description"`

	// Known, but of no use in a type.
	Format     any `json:"format"`
	Example    any `json:"example"`
	Default    any `json:"default"`
	Minimum    any `json:"minimum"`
	Maximum    any `json:"maximum"`
	MinLength  any `json:"minLength"`
	MaxLength  any `json:"maxLength"`
	VarNames   any `json:"x-enum-varnames"`
	Comments   any `json:"x-enum-comments"`
	Enumerated any `json:"x-enum-descriptions"`
}

// additional is the type of a map's values: a schema, or true for any.
type additional struct{ schema }

func (a *additional) UnmarshalJSON(raw []byte) error {
	if string(raw) == "true" {
		return nil
	}
	return strictly(raw, &a.schema)
}

func strictly(raw []byte, into any) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	return d.Decode(into)
}

const refPrefix = "#/definitions/"

var separator = regexp.MustCompile(`[./_]`)

func upperFirst(s string) string { return strings.ToUpper(s[:1]) + s[1:] }

// shortNames turns internal_api.hostResponse into HostResponse. Where two
// packages have the same name, both get the package in front. A generic type,
// operations.ReportList-operations_AlertView, becomes ReportListAlertView.
// The Python client names them the same way (sdk/python/generate.py).
func shortNames(definitions map[string]json.RawMessage) (map[string]string, error) {
	short := func(parts []string) string { return upperFirst(parts[len(parts)-1]) }
	count := map[string]int{}
	for full := range definitions {
		if !strings.Contains(full, "-") {
			count[strings.ToLower(short(separator.Split(full, -1)))]++
		}
	}
	names, owners := map[string]string{}, map[string]string{}
	for full := range definitions {
		var name strings.Builder
		for typ := range strings.SplitSeq(full, "-") {
			parts := separator.Split(typ, -1)
			if count[strings.ToLower(short(parts))] > 1 {
				name.WriteString(upperFirst(parts[len(parts)-2]))
			}
			name.WriteString(short(parts))
		}
		if other, ok := owners[name.String()]; ok {
			return nil, fmt.Errorf("%s and %s are both %s", full, other, name.String())
		}
		names[full], owners[name.String()] = name.String(), full
	}
	return names, nil
}

type generator struct {
	names map[string]string
	out   strings.Builder
}

func (g *generator) typeOf(s *schema) string {
	t := g.typeWithoutNull(s)
	if s.Nullable {
		t += " | null"
	}
	return t
}

func (g *generator) typeWithoutNull(s *schema) string {
	switch {
	case s.Ref != "":
		return g.names[strings.TrimPrefix(s.Ref, refPrefix)]
	case len(s.AllOf) > 0:
		parts := make([]string, len(s.AllOf))
		for i, part := range s.AllOf {
			parts[i] = g.typeOf(part)
		}
		return strings.Join(parts, " & ")
	case len(s.Enum) > 0:
		values := make([]string, len(s.Enum))
		for i, v := range s.Enum {
			raw, _ := json.Marshal(v)
			values[i] = string(raw)
		}
		return strings.Join(values, " | ")
	}
	switch s.Type {
	case "string", "boolean", "number":
		return s.Type
	case "integer":
		return "number"
	case "array":
		item := g.typeOf(s.Items)
		if strings.Contains(item, " ") {
			item = "(" + item + ")"
		}
		return item + "[]"
	case "object":
		if s.Values != nil {
			return "Record<string, " + g.typeOf(&s.Values.schema) + ">"
		}
		if len(s.Properties) == 0 {
			return "Record<string, unknown>"
		}
	case "":
		return "unknown"
	}
	log.Fatalf("api_types: cannot write a type for %+v", *s)
	return ""
}

func (g *generator) comment(indent, text string) {
	text = strings.ReplaceAll(strings.TrimSpace(text), "*/", "*\\/")
	switch {
	case text == "":
	case strings.Contains(text, "\n"):
		fmt.Fprintf(&g.out, "%s/**\n", indent)
		for line := range strings.Lines(text) {
			g.out.WriteString(strings.TrimRight(indent+" * "+line, " \n") + "\n")
		}
		fmt.Fprintf(&g.out, "%s */\n", indent)
	default:
		fmt.Fprintf(&g.out, "%s/** %s */\n", indent, text)
	}
}

func (g *generator) definition(name string, s *schema) {
	g.out.WriteString("\n")
	g.comment("", s.Description)
	if len(s.Properties) == 0 {
		fmt.Fprintf(&g.out, "export type %s = %s;\n", name, g.typeOf(s))
		return
	}
	fmt.Fprintf(&g.out, "export interface %s {\n", name)
	for _, field := range slices.Sorted(maps.Keys(s.Properties)) {
		p := s.Properties[field]
		g.comment("    ", p.Description)
		optional := "?"
		if slices.Contains(s.Required, field) {
			optional = ""
		}
		fmt.Fprintf(&g.out, "    %s%s: %s;\n", field, optional, g.typeOf(p))
	}
	g.out.WriteString("}\n")
}

func generate(swagger []byte) (string, error) {
	var api struct {
		Definitions map[string]json.RawMessage `json:"definitions"`
	}
	if err := json.Unmarshal(swagger, &api); err != nil {
		return "", err
	}
	names, err := shortNames(api.Definitions)
	if err != nil {
		return "", err
	}
	g := &generator{names: names}
	g.out.WriteString("// Written by scripts/api_types from docs/swagger.json; DO NOT EDIT.\n" +
		"// Is a type wrong, correct it in Go and run `task gen -- swagger`.\n")
	byName := map[string]string{}
	for full, name := range g.names {
		byName[name] = full
	}
	for _, name := range slices.Sorted(maps.Keys(byName)) {
		var s schema
		if err := strictly(api.Definitions[byName[name]], &s); err != nil {
			return "", fmt.Errorf("%s: %w", byName[name], err)
		}
		g.definition(name, &s)
	}
	return g.out.String(), nil
}

func main() {
	from := flag.String("from", "docs/swagger.json", "the API description")
	to := flag.String("to", "desktop/frontend/src/lib/api/schema.gen.ts", "the file to write")
	flag.Parse()
	swagger, err := os.ReadFile(*from)
	if err != nil {
		log.Fatal(err)
	}
	types, err := generate(swagger)
	if err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile(*to, []byte(types), 0o644); err != nil { //nolint:gosec // G306: a source file
		log.Fatal(err)
	}
}
