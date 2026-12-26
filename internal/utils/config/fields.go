package config

import (
	"fmt"
	"io"
	"reflect"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Field describes one setting, read from the struct tags of an
// options struct. It drives both `config print` and the generated
// reference doc, so the two can never disagree with --help.
type Field struct {
	Name        string // flag name, also the config-file key
	Env         string // environment variable
	Default     string
	Placeholder string
	Help        string
	Required    bool
	Secret      bool
	Positional  bool // kong positional argument rather than a flag
	value       reflect.Value
}

// Fields lists the kong-tagged fields of the struct ptr points to, in
// declaration order. Commands and untagged, hidden and kong:"-" fields are
// skipped.
func Fields(ptr any) []Field {
	v := reflect.ValueOf(ptr).Elem()
	t := v.Type()
	var out []Field
	for i := 0; i < t.NumField(); i++ {
		if f, ok := fieldFromTag(t.Field(i)); ok {
			f.value = v.Field(i)
			out = append(out, f)
		}
	}
	return out
}

func fieldFromTag(sf reflect.StructField) (Field, bool) {
	tag := sf.Tag
	name, ok := tag.Lookup("name")
	_, hidden := tag.Lookup("hidden")
	_, command := tag.Lookup("cmd")
	if !ok || hidden || command || !sf.IsExported() {
		return Field{}, false
	}
	_, required := tag.Lookup("required")
	_, positional := tag.Lookup("arg")
	return Field{
		Name:        name,
		Env:         tag.Get("env"),
		Default:     tag.Get("default"),
		Placeholder: tag.Get("placeholder"),
		Help:        tag.Get("help"),
		Required:    required,
		Secret:      tag.Get("secret") == "true",
		Positional:  positional,
	}, true
}

// Redacted is what `config print` shows in place of a set secret.
const Redacted = "<redacted>"

// displayValue renders the field's current value, redacting secrets.
func (f Field) displayValue() any {
	if f.Secret {
		if f.value.IsZero() {
			return ""
		}
		return Redacted
	}
	if d, ok := f.value.Interface().(time.Duration); ok {
		return d.String()
	}
	return f.value.Interface()
}

// Print writes the effective settings in o, and in more (pointers to structs of
// an edition), as a YAML document keyed by
// setting name, with secret values replaced by Redacted. The output
// uses the config-file key names, so it doubles as a template.
func Print(w io.Writer, o *Options, more ...any) error {
	doc := &yaml.Node{Kind: yaml.MappingNode}
	fields := Fields(o)
	for _, m := range more {
		fields = append(fields, Fields(m)...)
	}
	for _, f := range fields {
		var val yaml.Node
		if err := val.Encode(f.displayValue()); err != nil {
			return fmt.Errorf("encode %s: %w", f.Name, err)
		}
		key := &yaml.Node{Kind: yaml.ScalarNode, Value: f.Name, HeadComment: printComment(f)}
		doc.Content = append(doc.Content, key, &val)
	}
	enc := yaml.NewEncoder(w)
	enc.SetIndent(2)
	if err := enc.Encode(doc); err != nil {
		return err
	}
	return enc.Close()
}

func printComment(f Field) string {
	parts := []string{f.Env}
	if f.Secret {
		parts = append(parts, "secret")
	}
	return strings.Join(parts, ", ")
}
