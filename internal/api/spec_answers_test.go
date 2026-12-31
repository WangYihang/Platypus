package api

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync"

	ginjson "github.com/gin-gonic/gin/codec/json"
)

// The clients' types come from docs/swagger.json, so it has to be true. Which
// fields can be null, or what the values of a text are, swag only knows from
// the tags in Go, and those are easy to forget. So every answer that any test
// of this package gets is held against its type in the description, and
// TestMain fails when they differ.

type answerSchema struct {
	Ref        string                   `json:"$ref"`
	AllOf      []*answerSchema          `json:"allOf"`
	Type       string                   `json:"type"`
	Enum       []any                    `json:"enum"`
	Items      *answerSchema            `json:"items"`
	Properties map[string]*answerSchema `json:"properties"`
	Required   []string                 `json:"required"`
	Values     json.RawMessage          `json:"additionalProperties"`
	Nullable   bool                     `json:"x-nullable"`
	GoType     string                   `json:"x-go-type"`
}

// answerCheck is gin's JSON codec, which also checks what it writes.
type answerCheck struct {
	ginjson.Core
	types map[string]*answerSchema
	names map[string]string // of the types, by x-go-type

	mu     sync.Mutex
	faults map[string]bool
}

func checkAnswers() *answerCheck {
	raw, err := os.ReadFile("../../docs/swagger.json")
	if err != nil {
		panic(err)
	}
	var spec struct {
		Definitions map[string]*answerSchema `json:"definitions"`
	}
	if err := json.Unmarshal(raw, &spec); err != nil {
		panic(err)
	}
	c := &answerCheck{Core: ginjson.API, types: spec.Definitions, names: map[string]string{}, faults: map[string]bool{}}
	for name, s := range spec.Definitions {
		if s.GoType == "" {
			panic("docs/swagger.json: " + name + " has no x-go-type, so no answer would be held against it")
		}
		c.names[s.GoType] = name
	}
	ginjson.API = c
	return c
}

func (c *answerCheck) Marshal(v any) ([]byte, error) {
	c.find(reflect.ValueOf(v))
	return c.Core.Marshal(v)
}

func (c *answerCheck) report() {
	for _, fault := range slices.Sorted(maps.Keys(c.faults)) {
		fmt.Println("docs/swagger.json is not true:", fault)
	}
}

// find checks each value in v whose type is described.
func (c *answerCheck) find(v reflect.Value) {
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		c.find(v.Elem())
	case reflect.Slice:
		for i := range v.Len() {
			c.find(v.Index(i))
		}
	case reflect.Map:
		for _, k := range v.MapKeys() {
			c.find(v.MapIndex(k))
		}
	case reflect.Struct:
		// swag's names: internal/api.X is internal_api.X, and a package that
		// is only a dependency has its whole path.
		full := strings.NewReplacer("/", "_", ".", "_").Replace(v.Type().PkgPath()) + "." + v.Type().Name()
		for _, goType := range []string{full, strings.TrimPrefix(full, "github_com_WangYihang_Platypus_")} {
			name := c.names[goType]
			if name == "" {
				continue
			}
			raw, err := json.Marshal(v.Interface())
			var answer any
			if err != nil || json.Unmarshal(raw, &answer) != nil {
				return
			}
			c.compare(&answerSchema{Ref: "#/definitions/" + name}, answer, name)
		}
	}
}

func (c *answerCheck) fault(format string, args ...any) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.faults[fmt.Sprintf(format, args...)] = true
}

// compare holds an answer against its schema; at names it in a fault.
func (c *answerCheck) compare(s *answerSchema, answer any, at string) {
	if name, ok := strings.CutPrefix(s.Ref, "#/definitions/"); ok {
		c.compare(c.types[name], answer, name)
		return
	}
	if len(s.AllOf) == 1 && (answer != nil || !s.Nullable) {
		c.compare(s.AllOf[0], answer, at)
		return
	}
	got := map[bool]string{true: "null"}[answer == nil]
	switch a := answer.(type) {
	case nil:
		if s.Nullable || s.Type == "" {
			return
		}
	case string:
		got = "string"
		if len(s.Enum) > 0 && !slices.Contains(s.Enum, answer) {
			c.fault("%s is %q, which is none of its values", at, a)
		}
	case bool:
		got = "boolean"
	case float64:
		got = "number"
	case []any:
		got = "array"
		for _, item := range a {
			if s.Items != nil {
				c.compare(s.Items, item, at+"[]")
			}
		}
	case map[string]any:
		got = "object"
		c.compareObject(s, a, at)
	}
	if want := strings.Replace(s.Type, "integer", "number", 1); want != "" && got != want {
		c.fault("%s is %s, not %s", at, got, want)
	}
}

func (c *answerCheck) compareObject(s *answerSchema, answer map[string]any, at string) {
	for _, name := range s.Required {
		if _, ok := answer[name]; !ok {
			c.fault("%s.%s is missing", at, name)
		}
	}
	var values answerSchema
	isMap := len(s.Values) > 0
	if isMap {
		_ = json.Unmarshal(s.Values, &values) // it can be true
	}
	for name, value := range answer {
		field := s.Properties[name]
		switch {
		case field != nil:
			c.compare(field, value, at+"."+name)
		case isMap:
			c.compare(&values, value, at+"{}")
		case len(s.Properties) > 0:
			c.fault("%s.%s is not described", at, name)
		}
	}
}
