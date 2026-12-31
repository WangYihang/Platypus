package main

import (
	"encoding/json"
	"fmt"
	"log"
	"maps"
	"slices"
	"strings"
)

// tsWriter writes the types of the web UI and those of the TypeScript client.
type tsWriter struct {
	module string // where the types are, in front of their names
	// open: one of a few words may also be another one, of a newer server. The
	// web UI comes with its server and lists them all.
	open bool
	out  strings.Builder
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
		return w.module + strings.TrimPrefix(s.Ref, refPrefix)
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
		if w.open {
			values = append(values, "(string & {})")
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
		return w.object(s)
	case "":
		return "unknown"
	}
	log.Fatalf("api_types: cannot write a type for %+v", *s)
	return ""
}

// object is a type without a name.
func (w *tsWriter) object(s *schema) string {
	var fields []string
	for _, field := range slices.Sorted(maps.Keys(s.Properties)) {
		fields = append(fields, field+optionalMark(slices.Contains(s.Required, field))+": "+w.typeOf(s.Properties[field]))
	}
	return "{ " + strings.Join(fields, "; ") + " }"
}

func optionalMark(required bool) string {
	if required {
		return ""
	}
	return "?"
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
		fmt.Fprintf(&w.out, "    %s%s: %s;\n", field, optionalMark(slices.Contains(s.Required, field)), w.typeOf(p))
	}
	w.out.WriteString("}\n")
}

const tsHeader = "// Written by scripts/api_types from docs/swagger.json; DO NOT EDIT.\n" +
	"// Is a type wrong, correct it in Go and run `task gen -- swagger`.\n"

func typescript(d *description, open bool) string {
	w := &tsWriter{open: open}
	w.out.WriteString(tsHeader)
	for _, name := range slices.Sorted(maps.Keys(d.types)) {
		w.definition(name, d.types[name])
	}
	return w.out.String()
}
