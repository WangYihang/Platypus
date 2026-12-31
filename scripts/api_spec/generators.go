package main

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/go-openapi/spec"
)

const refPrefix = "#/definitions/"

var separator = regexp.MustCompile(`[./_]`)

// forGenerators changes what makes a client that somebody generates ugly or
// wrong: every type gets its short name, and every integer its size, as Java,
// C# and Rust take 32 bits otherwise, too few for the memory of a host.
// x-go-type keeps the name of swag, by which the tests of internal/api find
// the type of an answer.
func forGenerators(api *spec.Swagger) error {
	names, err := shortNames(api.Definitions)
	if err != nil {
		return err
	}
	short := spec.Definitions{}
	for full, definition := range api.Definitions {
		definition.AddExtension("x-go-type", full)
		short[names[full]] = definition
	}
	api.Definitions = short
	raw, err := json.Marshal(api)
	if err != nil {
		return err
	}
	var whole any
	if err := json.Unmarshal(raw, &whole); err != nil {
		return err
	}
	adapt(whole, names)
	if raw, err = json.Marshal(whole); err != nil {
		return err
	}
	*api = spec.Swagger{}
	return json.Unmarshal(raw, api)
}

func adapt(node any, names map[string]string) {
	switch n := node.(type) {
	case []any:
		for _, item := range n {
			adapt(item, names)
		}
	case map[string]any:
		if ref, ok := n["$ref"].(string); ok {
			n["$ref"] = refPrefix + names[strings.TrimPrefix(ref, refPrefix)]
		}
		if n["type"] == "integer" && n["format"] == nil {
			n["format"] = "int64"
		}
		for key, value := range n {
			if key != "x-example" && key != "example" {
				adapt(value, names)
			}
		}
	}
}

// shortNames turns internal_api.hostResponse into HostResponse. Where two
// packages have the same name, both get the package in front. A generic type,
// operations.ReportList-operations_AlertView, becomes ReportListAlertView.
func shortNames(definitions spec.Definitions) (map[string]string, error) {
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

func upperFirst(s string) string { return strings.ToUpper(s[:1]) + s[1:] }
