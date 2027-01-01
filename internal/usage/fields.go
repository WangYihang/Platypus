// Package usage makes the usage statistics that an administrator can choose
// to share, and sends them once a week (docs/design/usage-statistics.md, #578).
//
// fields.json lists what may be in a message. The receiver and the website
// read the same file, and Check holds every message against it before it
// leaves the server.
package usage

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
)

//go:embed fields.json
var fieldsJSON []byte

// Text is one text in both languages.
type Text struct {
	En string `json:"en"`
	Zh string `json:"zh"`
}

// Field is one field of the message. Exactly one of Value, Pattern, One and
// Some says what it may hold.
type Field struct {
	Name string `json:"name"`
	Why  Text   `json:"why"`

	Value   int      `json:"value"`
	Pattern string   `json:"pattern"`
	One     []string `json:"one"`
	Some    []string `json:"some"`

	pattern *regexp.Regexp
}

// Fields are the fields of the message, in its order.
var Fields = readFields()

// Format is the version of the message. It changes with the fields and their
// values; a yes counts for one format only.
var Format = field("format").Value

func readFields() []Field {
	var file struct {
		Fields []Field `json:"fields"`
	}
	if err := json.Unmarshal(fieldsJSON, &file); err != nil {
		panic("usage: fields.json: " + err.Error())
	}
	for i := range file.Fields {
		if f := &file.Fields[i]; f.Pattern != "" {
			f.pattern = regexp.MustCompile(f.Pattern)
		}
	}
	return file.Fields
}

func field(name string) *Field {
	return &Fields[slices.IndexFunc(Fields, func(f Field) bool { return f.Name == name })]
}

// Check refuses a message, as JSON, that has a field or a value that
// fields.json does not allow, or lacks a field.
func Check(raw []byte) error {
	var message map[string]json.RawMessage
	if err := json.Unmarshal(raw, &message); err != nil {
		return err
	}
	for i := range Fields {
		f := &Fields[i]
		v, ok := message[f.Name]
		if !ok {
			return fmt.Errorf("field %q is missing", f.Name)
		}
		delete(message, f.Name)
		if !f.allows(v) {
			return fmt.Errorf("field %q has a value that is not allowed", f.Name)
		}
	}
	for name := range message {
		return fmt.Errorf("field %q is not in the list", name)
	}
	return nil
}

func (f *Field) allows(raw json.RawMessage) bool {
	if f.Some != nil {
		var list []string
		if json.Unmarshal(raw, &list) != nil || list == nil {
			return false
		}
		for i, s := range list {
			if !slices.Contains(f.Some, s) || slices.Contains(list[:i], s) {
				return false
			}
		}
		return true
	}
	if f.Value != 0 {
		var n int
		return json.Unmarshal(raw, &n) == nil && n == f.Value
	}
	var s string
	return json.Unmarshal(raw, &s) == nil && f.has(s)
}

// has reports whether s is one of the words of the field.
func (f *Field) has(s string) bool {
	return f.pattern != nil && f.pattern.MatchString(s) || slices.Contains(f.One, s) || slices.Contains(f.Some, s)
}

// or is s if the field may hold it, or "other".
func (f *Field) or(s string) string {
	if f.has(s) {
		return s
	}
	return "other"
}
