package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
)

// description is docs/swagger.json with the short names.
type description struct {
	types      map[string]*schema // by short name
	names      map[string]string  // the short name of each full one
	operations []*operation       // by id
}

// operation is one method of a route.
type operation struct {
	ID          string               `json:"operationId"`
	Summary     string               `json:"summary"`
	Description string               `json:"description"`
	Parameters  []*parameter         `json:"parameters"`
	Produces    []string             `json:"produces"`
	Responses   map[string]*response `json:"responses"`
	// Known, but of no use in a client.
	Consumes any `json:"consumes"`
	Tags     any `json:"tags"`
	Security any `json:"security"`
	// From scripts/api_spec, for the API reference.
	Permissions   any `json:"x-permissions"`
	Administrator any `json:"x-administrator"`
	SessionOnly   any `json:"x-session-only"`
	BodyExample   any `json:"x-example"`
	CodeSamples   any `json:"x-samples"`

	method, path string

	WebUI bool `json:"x-web-ui"` // only a page of the web UI needs it
}

// notInClients are operations that the clients leave out, besides those that
// only the web UI needs, and why. sdk/python/generate.py has the same.
var notInClients = map[string]string{
	"open_terminal":     "a WebSocket",
	"attach_terminal":   "a WebSocket",
	"connect_tunnel":    "a WebSocket",
	"dispatch":          "bulk_exec does more",
	"list_hosts_by_tag": "list_hosts does more",
}

func (o *operation) inClients() bool { return !o.WebUI && notInClients[o.ID] == "" }

type parameter struct {
	schema
	Name             string  `json:"name"`
	In               string  `json:"in"`
	Required         bool    `json:"required"`
	Schema           *schema `json:"schema"` // of a body
	CollectionFormat string  `json:"collectionFormat"`
	RequestExample   any     `json:"x-example"`
}

type response struct {
	Description string  `json:"description"`
	Schema      *schema `json:"schema"`
	// Headers say nothing about the types.
	Headers map[string]any `json:"headers"`
}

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
	// One text for each value of Enum.
	EnumTexts []string `json:"x-enum-descriptions"`

	// Known, but of no use in a type.
	Format    any `json:"format"`
	Example   any `json:"example"`
	Default   any `json:"default"`
	Minimum   any `json:"minimum"`
	Maximum   any `json:"maximum"`
	MinLength any `json:"minLength"`
	MaxLength any `json:"maxLength"`
	VarNames  any `json:"x-enum-varnames"`
	Comments  any `json:"x-enum-comments"`
}

// additional is the type of a map's values: a schema, or true for any.
type additional struct{ schema }

func (a *additional) UnmarshalJSON(raw []byte) error {
	if string(raw) == "true" {
		return nil
	}
	return strictly(raw, &a.schema)
}

// isFile: the answer of o is no JSON, but a file.
func (s *schema) isFile(o *operation) bool {
	return s.Type == "file" || slices.Contains(o.Produces, "text/csv")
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

// typeName is the short name of the type that s points to, "" when s has a
// type of its own. A field with a text of its own has its type in allOf.
func (d *description) typeName(s *schema) string {
	if len(s.AllOf) == 1 {
		s = s.AllOf[0]
	}
	return d.names[strings.TrimPrefix(s.Ref, refPrefix)]
}

func parse(swagger []byte) (*description, error) {
	var api struct {
		Definitions map[string]json.RawMessage            `json:"definitions"`
		Paths       map[string]map[string]json.RawMessage `json:"paths"`
	}
	if err := json.Unmarshal(swagger, &api); err != nil {
		return nil, err
	}
	names, err := shortNames(api.Definitions)
	if err != nil {
		return nil, err
	}
	d := &description{names: names, types: map[string]*schema{}}
	for full, name := range names {
		s := &schema{}
		if err := strictly(api.Definitions[full], s); err != nil {
			return nil, fmt.Errorf("%s: %w", full, err)
		}
		d.types[name] = s
	}
	for _, path := range slices.Sorted(maps.Keys(api.Paths)) {
		for method, raw := range api.Paths[path] {
			o := &operation{method: strings.ToUpper(method), path: path}
			if err := strictly(raw, o); err != nil {
				return nil, fmt.Errorf("%s %s: %w", o.method, path, err)
			}
			d.operations = append(d.operations, o)
		}
	}
	slices.SortFunc(d.operations, func(a, b *operation) int { return strings.Compare(a.ID, b.ID) })
	return d, nil
}
