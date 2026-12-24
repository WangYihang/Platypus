package main

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/go-openapi/spec"
)

// ids are the examples of the parts of a path that many routes share. Any other
// one has example(…) in its @Param.
var ids = map[string]string{
	"pid":      "7c9e6679-7425-40de-944b-e07fc1f90ae7",
	"hid":      "3f2b8c1d-5a64-4e0f-9b7a-2d1c6e8f4a53",
	"agent_id": "a81bc81b-dead-4e5d-abff-90865d1e13b1",
	"id":       "0b9d6f4e-8c3a-4f27-b1d5-6e7a9c2f8d10",
	"cid":      "5d2e7b90-1f4c-4a86-93be-c70d8a61f2e4",
	"did":      "e4a7c215-6b08-4d3f-8f92-1a5b9d0c7e36",
	"rid":      "91c3f8d6-2e5a-47b0-a4c8-f6b17d209e5c",
	"sid":      "c86f0a2b-9d71-4e35-8b6c-03e5a4d7f918",
	"tid":      "2a7d5e81-c4f6-49b3-b02e-8d9f1c6a3750",
	"uid":      "f05b9c34-7a1d-4268-9ec7-b3d84e6012af",
}

const otherHost = "b7e2d940-1c5f-4a38-8d06-95f3a2c7e61b"

// idFields are the fields of bodies that have one of ids, or a list of them.
var idFields = map[string]string{
	"agent_id": "agent_id", "agent_ids": "agent_id", "host_id": "hid", "host_ids": "hid", "project_id": "pid", "ids": "id", "check_id": "id",
}

// addExample gives a parameter that a request cannot do without an example, and
// the operation the x-example of its body unless the handler has one.
func addExample(api *spec.Swagger, op *spec.Operation, p *spec.Parameter) error {
	if p.In == "body" {
		return addBody(api, op, p)
	}
	value := p.Example
	switch {
	case value != nil || !p.Required:
	case len(p.Enum) > 0:
		value = p.Enum[0]
	case p.In == "path" && ids[p.Name] != "":
		value = ids[p.Name]
	case p.Name == "host" && p.Type == "array":
		value = []any{ids["hid"], otherHost}
	default:
		return fmt.Errorf("no example(…) for the parameter %s", p.Name)
	}
	if value != nil {
		p.AddExtension("x-example", value)
	}
	p.Example = nil // Swagger 2.0 has it in a schema only
	return nil
}

func addBody(api *spec.Swagger, op *spec.Operation, p *spec.Parameter) error {
	if op.Extensions["x-example"] != nil || slices.Contains(op.Consumes, "application/octet-stream") {
		return nil
	}
	e := exampler{api: api}
	value, _ := e.of(p.Schema, "body")
	if len(e.missing) > 0 {
		return fmt.Errorf(`no example:"…" for %s`, strings.Join(e.missing, ", "))
	}
	if !isEmpty(value) {
		op.AddExtension("x-example", value)
	} else if p.Required {
		return errors.New(`the example of the body is empty: give a field an example:"…", or the handler an @x-example`)
	}
	return nil
}

func isEmpty(v any) bool {
	m, ok := v.(map[string]any)
	return ok && len(m) == 0
}

// exampler makes an example of a body: the fields that have to be there, and
// those with an example in Go.
type exampler struct {
	api     *spec.Swagger
	missing []string
}

// of returns the example of s, and whether the source gives one; else it is
// only good for a field that has to be there.
func (e *exampler) of(s *spec.Schema, at string) (value any, given bool) {
	if s.Example != nil {
		return s.Example, true
	}
	if name, ok := strings.CutPrefix(s.Ref.String(), "#/definitions/"); ok {
		def := e.api.Definitions[name]
		return e.of(&def, at)
	}
	if len(s.AllOf) == 1 {
		return e.of(&s.AllOf[0], at)
	}
	switch {
	case s.Default != nil:
		return s.Default, false
	case len(s.Enum) > 0:
		return s.Enum[0], false
	case s.Type.Contains("boolean"):
		return true, false
	case s.Type.Contains("array") && s.Items != nil && s.Items.Schema != nil:
		item, given := e.of(s.Items.Schema, at)
		return []any{item}, given
	case len(s.Properties) > 0:
		return e.object(s, at)
	}
	e.missing = append(e.missing, at)
	return nil, false
}

func (e *exampler) object(s *spec.Schema, at string) (map[string]any, bool) {
	out, given := map[string]any{}, false
	for _, name := range slices.Sorted(maps.Keys(s.Properties)) {
		field, required := s.Properties[name], slices.Contains(s.Required, name)
		inner := exampler{api: e.api}
		value, ok := inner.of(&field, at+"."+name)
		if id := ids[idFields[name]]; id != "" && len(inner.missing) > 0 {
			value, inner.missing = id, nil
			if field.Type.Contains("array") {
				value = []any{id}
			}
		}
		if required {
			e.missing = append(e.missing, inner.missing...)
		}
		if required || ok && len(inner.missing) == 0 {
			out[name] = value
		}
		given = given || ok
	}
	return out, given
}
