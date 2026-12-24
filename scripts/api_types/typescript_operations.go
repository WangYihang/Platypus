package main

import (
	"fmt"
	"go/token"
	"maps"
	"regexp"
	"slices"
	"strings"
)

// typescriptOperations are the methods of the TypeScript client, the same as
// those of the Go client. What they take and return keeps the names of the API.
func typescriptOperations(d *description) (string, error) {
	w := &tsWriter{names: qualified(d.names), open: true}
	var methods, queries strings.Builder
	owners := map[string]string{}
	for _, o := range d.operations {
		if !o.inClients() {
			continue
		}
		name := camel(o.ID)
		if owners[name] != "" {
			return "", fmt.Errorf("%s and %s are both %s", o.ID, owners[name], name)
		}
		owners[name] = o.ID
		method, query, err := w.operation(o, name)
		if err != nil {
			return "", fmt.Errorf("%s: %w", o.ID, err)
		}
		methods.WriteString(method)
		queries.WriteString(query)
	}
	return tsHeader + "\nimport type { Answer, Http } from \"./http.ts\";\nimport type * as t from \"./types.gen.ts\";\n" +
		"\n/** Every operation of the REST API, with the name of its operationId. */\nexport class Operations {\n" +
		"    readonly #http: Http;\n\n    constructor(http: Http) {\n        this.#http = http;\n    }\n" +
		methods.String() + "}\n" + queries.String(), nil
}

// qualified puts the module of the types in front of their names.
func qualified(names map[string]string) map[string]string {
	out := map[string]string{}
	for full, name := range names {
		out[full] = "t." + name
	}
	return out
}

// operation returns the method, and the interface of its optional questions.
func (w *tsWriter) operation(o *operation, name string) (method, query string, err error) {
	c := &tsCall{path: o.path, notes: []string{o.Summary, o.Description}, optional: tsWriter{names: w.names, open: true}}
	for _, p := range o.Parameters {
		if err := c.add(p, w.typeOf(&p.schema)); err != nil {
			return "", "", err
		}
	}
	if c.body != nil {
		typ := "Uint8Array" // the bytes of a file
		if c.body.Schema.Type != "string" {
			typ = w.typeOf(c.body.Schema)
		}
		c.args = append(c.args, "body"+optionalMark(c.body.Required)+": "+typ)
	}
	if c.optional.out.Len() > 0 {
		typ := upperFirst(name) + "Query"
		query = fmt.Sprintf("\n/** What %s can be asked for. */\nexport interface %s {\n%s}\n", name, typ, c.optional.out.String())
		c.args = append(c.args, "query?: "+typ)
	}
	how, returns := w.answer(o)
	text := &tsWriter{}
	text.comment("    ", strings.TrimSpace(strings.Join(c.notes, "\n")))
	return fmt.Sprintf("\n%s    %s(%s): Promise<%s> {\n        return this.#http.%s(\"%s\", `%s`%s);\n    }\n",
		text.out.String(), name, strings.Join(c.args, ", "), returns, how, o.method, c.path, c.sent()), query, nil
}

// tsCall is what a method takes and sends.
type tsCall struct {
	path                    string
	args, required, headers []string
	notes                   []string
	body                    *parameter
	optional                tsWriter // the fields of query
}

// tsReserved are words that TypeScript keeps for itself and Go does not.
var tsReserved = []string{
	"class", "delete", "enum", "export", "extends", "function", "implements", "in", "let", "new", "private", "protected",
	"public", "static", "this", "typeof", "void", "with", "yield",
}

func (c *tsCall) add(p *parameter, typ string) error {
	if p.Type == "array" && p.CollectionFormat != "multi" {
		return fmt.Errorf("the list %s is not repeated", p.Name)
	}
	arg := camel(p.Name)
	if token.IsKeyword(arg) || slices.Contains(tsReserved, arg) {
		arg += "_"
	}
	switch {
	case p.In == "path":
		c.args = append(c.args, arg+": "+typ)
		c.path = strings.Replace(c.path, "{"+p.Name+"}", "${encodeURIComponent("+arg+")}", 1)
	case p.In == "body":
		c.body = p
	case p.In == "query" && p.Required:
		c.args = append(c.args, arg+": "+typ)
		c.required = append(c.required, tsKey(p.Name)+": "+arg)
		c.notes = append(c.notes, "@param "+arg+" "+p.Description)
	case p.In == "query", p.In == "header" && !p.Required:
		c.optional.comment("    ", p.Description)
		fmt.Fprintf(&c.optional.out, "    %s?: %s;\n", tsKey(p.Name), typ)
		if p.In == "header" {
			c.headers = append(c.headers, fmt.Sprintf("%q", p.Name))
		}
	default:
		return fmt.Errorf("a parameter in %s", p.In)
	}
	return nil
}

// sent is the last argument of the call of Http, if it needs one.
func (c *tsCall) sent() string {
	var fields []string
	if c.body != nil {
		fields = append(fields, "body")
	}
	hasOptional := c.optional.out.Len() > 0
	switch {
	case len(c.required) > 0 && hasOptional:
		fields = append(fields, "query: { "+strings.Join(c.required, ", ")+", ...query }")
	case len(c.required) > 0:
		fields = append(fields, "query: { "+strings.Join(c.required, ", ")+" }")
	case hasOptional:
		fields = append(fields, "query")
	}
	if len(c.headers) > 0 {
		fields = append(fields, "headers: ["+strings.Join(c.headers, ", ")+"]")
	}
	if len(fields) == 0 {
		return ""
	}
	return ", { " + strings.Join(fields, ", ") + " }"
}

// answer is how the answer is read, and its type: one of several if that
// depends on the status.
func (w *tsWriter) answer(o *operation) (how, returns string) {
	var types []string
	for _, status := range slices.Sorted(maps.Keys(o.Responses)) {
		s := o.Responses[status].Schema
		if status >= "300" || s == nil {
			continue
		}
		if s.isFile(o) {
			return "send", "Answer"
		}
		if typ := w.typeOf(s); !slices.Contains(types, typ) {
			types = append(types, typ)
		}
	}
	if len(types) == 0 {
		return "none", "void"
	}
	return "json", strings.Join(types, " | ")
}

var plainKey = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func tsKey(name string) string {
	if plainKey.MatchString(name) {
		return name
	}
	return fmt.Sprintf("%q", name)
}

// camel makes agentId of agent_id.
func camel(s string) string {
	parts := strings.FieldsFunc(s, func(r rune) bool { return r == '_' || r == '-' || r == '.' })
	for i := range parts {
		parts[i] = strings.ToLower(parts[i])
		if i > 0 {
			parts[i] = upperFirst(parts[i])
		}
	}
	return strings.Join(parts, "")
}
