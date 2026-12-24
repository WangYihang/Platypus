package main

import (
	"encoding/json"
	"fmt"
	"log"
	"maps"
	"slices"
	"strings"
)

// tsWriter writes the types of the web UI.
type tsWriter struct {
	names map[string]string
	out   strings.Builder
}

func (w *tsWriter) typeOf(s *schema) string {
	t := w.typeWithoutNull(s)
	if s.Nullable {
		t += " | null"
	}
	return t
}

func (w *tsWriter) typeWithoutNull(s *schema) string {
	switch {
	case s.Ref != "":
		return w.names[strings.TrimPrefix(s.Ref, refPrefix)]
	case len(s.AllOf) > 0:
		parts := make([]string, len(s.AllOf))
		for i, part := range s.AllOf {
			parts[i] = w.typeOf(part)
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
		item := w.typeOf(s.Items)
		if strings.Contains(item, " ") {
			item = "(" + item + ")"
		}
		return item + "[]"
	case "object":
		if s.Values != nil {
			return "Record<string, " + w.typeOf(&s.Values.schema) + ">"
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

func (w *tsWriter) comment(indent, text string) {
	text = strings.ReplaceAll(strings.TrimSpace(text), "*/", "*\\/")
	switch {
	case text == "":
	case strings.Contains(text, "\n"):
		fmt.Fprintf(&w.out, "%s/**\n", indent)
		for line := range strings.Lines(text) {
			w.out.WriteString(strings.TrimRight(indent+" * "+line, " \n") + "\n")
		}
		fmt.Fprintf(&w.out, "%s */\n", indent)
	default:
		fmt.Fprintf(&w.out, "%s/** %s */\n", indent, text)
	}
}

func (w *tsWriter) definition(name string, s *schema) {
	w.out.WriteString("\n")
	w.comment("", s.Description)
	if len(s.Properties) == 0 {
		fmt.Fprintf(&w.out, "export type %s = %s;\n", name, w.typeOf(s))
		return
	}
	fmt.Fprintf(&w.out, "export interface %s {\n", name)
	for _, field := range slices.Sorted(maps.Keys(s.Properties)) {
		p := s.Properties[field]
		w.comment("    ", p.Description)
		optional := "?"
		if slices.Contains(s.Required, field) {
			optional = ""
		}
		fmt.Fprintf(&w.out, "    %s%s: %s;\n", field, optional, w.typeOf(p))
	}
	w.out.WriteString("}\n")
}

func typescript(d *description) string {
	w := &tsWriter{names: d.names}
	w.out.WriteString("// Written by scripts/api_types from docs/swagger.json; DO NOT EDIT.\n" +
		"// Is a type wrong, correct it in Go and run `task gen -- swagger`.\n")
	for _, name := range slices.Sorted(maps.Keys(d.types)) {
		w.definition(name, d.types[name])
	}
	return w.out.String()
}
