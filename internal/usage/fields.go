// Package usage makes the usage statistics that an administrator can choose
// to share, and sends them once a week (docs/design/usage-statistics.md, #576).
//
// fields.json lists what may be in a document. The receiver and the website
// read the same file, and Check holds every document against it before it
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

// Bilingual is one text in both languages.
type Bilingual struct {
	En string `json:"en"`
	Zh string `json:"zh"`
}

// Field is one field of the document. Exactly one of Value, Pattern, One and
// Some says what it may hold.
type Field struct {
	Name string    `json:"name"`
	What Bilingual `json:"what"`
	Why  Bilingual `json:"why"`

	Value   int    `json:"value"`
	Pattern string `json:"pattern"`
	One     words  `json:"one"`
	Some    words  `json:"some"`
}

// words is a list of allowed words, or "systems" for the shared list.
type words []string

func (w *words) UnmarshalJSON(raw []byte) error {
	if string(raw) == `"systems"` {
		*w = words{"systems"}
		return nil
	}
	return json.Unmarshal(raw, (*[]string)(w))
}

var (
	// Fields are the fields of the document, in its order.
	Fields []Field
	// Format is the version of the document. It changes with the fields and
	// their values; a yes counts for one format only.
	Format int
	// KeepDays is how long the receiver keeps a single document.
	KeepDays int

	patterns = map[string]*regexp.Regexp{}
)

func init() {
	var file struct {
		KeepDays int      `json:"keep_days"`
		Systems  []string `json:"systems"`
		Fields   []Field  `json:"fields"`
	}
	if err := json.Unmarshal(fieldsJSON, &file); err != nil {
		panic("usage: fields.json: " + err.Error())
	}
	for i := range file.Fields {
		f := &file.Fields[i]
		if slices.Equal(f.One, words{"systems"}) {
			f.One = file.Systems
		}
		if slices.Equal(f.Some, words{"systems"}) {
			f.Some = file.Systems
		}
		if f.Pattern != "" {
			patterns[f.Name] = regexp.MustCompile(f.Pattern)
		}
	}
	Fields, KeepDays = file.Fields, file.KeepDays
	Format = field("format").Value
}

// Check refuses a document, as JSON, that has a field or a value that
// fields.json does not allow, or lacks a field.
func Check(raw []byte) error {
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(raw, &doc); err != nil {
		return err
	}
	for _, f := range Fields {
		v, ok := doc[f.Name]
		if !ok {
			return fmt.Errorf("field %q is missing", f.Name)
		}
		delete(doc, f.Name)
		if !f.allows(v) {
			return fmt.Errorf("field %q has a value that is not allowed", f.Name)
		}
	}
	for name := range doc {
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
	if json.Unmarshal(raw, &s) != nil {
		return false
	}
	if p := patterns[f.Name]; p != nil {
		return p.MatchString(s)
	}
	return slices.Contains(f.One, s)
}
