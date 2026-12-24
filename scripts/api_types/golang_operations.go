package main

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// goCall collects the parts of one method.
type goCall struct {
	name    string
	args    []string // of the method
	notes   []string // what the text says about them
	path    string   // an expression
	query   []string // the arguments of query()
	request []string // more fields of the request
}

// notInClients are operations that the clients leave out, besides those that
// only the web UI needs, and why.
var notInClients = map[string]string{
	"open_terminal":     "a WebSocket",
	"connect_tunnel":    "a WebSocket",
	"dispatch":          "bulk_exec does more",
	"list_hosts_by_tag": "list_hosts does more",
}

func (w *goWriter) operations() string {
	var b strings.Builder
	for _, o := range w.d.operations {
		if _, out := notInClients[o.ID]; !out && !o.WebUI {
			b.WriteString(w.operation(o))
		}
	}
	return b.String()
}

func (w *goWriter) operation(o *operation) string {
	c := &goCall{name: goName(o.ID), args: []string{"ctx context.Context"}, path: fmt.Sprintf("%q", o.path), query: []string{"nil"}}
	w.claim("Client."+c.name, "the operation "+o.ID)
	before := w.parameters(c, o)
	request := []string{fmt.Sprintf("method: %q", o.method), "path: " + strings.TrimSuffix(c.path, `+""`)}
	if len(c.query) > 1 || c.query[0] != "nil" {
		request = append(request, "query: query("+strings.Join(c.query, ", ")+")")
	}
	request = append(request, c.request...)
	types, returns, body := w.answer(o, c.name, "request{"+strings.Join(request, ", ")+"}")
	text := strings.TrimSpace(c.name + ": " + o.Summary + "\n" + o.Description)
	return fmt.Sprintf("%s%s\n%s%sfunc (c *Client) %s(%s) %s {\n%s\n}\n", before, types,
		goComment(text), goComment(strings.Join(c.notes, "\n")), c.name, strings.Join(c.args, ", "), returns, body)
}

// parameters fills c, and returns the type of the optional questions.
func (w *goWriter) parameters(c *goCall, o *operation) string {
	var optional strings.Builder
	for _, p := range o.Parameters {
		arg := argName(p.Name)
		switch {
		case p.In == "path":
			escaped := "url.PathEscape(" + arg + ")"
			if p.Type == "integer" {
				escaped = "strconv.FormatInt(" + arg + ", 10)"
			}
			c.args = append(c.args, arg+" "+w.typeOf(&p.schema, true))
			c.path = strings.Replace(c.path, "{"+p.Name+"}", `"+`+escaped+`+"`, 1)
		case p.In == "query" && p.Required:
			c.args = append(c.args, arg+" "+w.typeOf(&p.schema, true))
			c.query = append(c.query, fmt.Sprintf("%q, %s", p.Name, arg))
			c.notes = append(c.notes, arg+": "+p.Description)
		case p.In == "query":
			optional.WriteString(goComment(fieldText(&p.schema)))
			typ := w.typeOf(&p.schema, true)
			if typ == "bool" { // false may differ from leaving it out
				typ = "*bool"
			}
			fmt.Fprintf(&optional, "%s %s `url:%q`\n", goName(p.Name), typ, p.Name)
		case p.In == "header" && !p.Required && p.Type == "string":
			optional.WriteString(goComment(fieldText(&p.schema)))
			fmt.Fprintf(&optional, "%s string `header:%q`\n", goName(strings.ToLower(p.Name)), p.Name)
			c.request = []string{"header: header(q)"}
		case p.In != "body":
			w.fail("%s: a parameter in %s", o.ID, p.In)
		}
		if p.Type == "array" && p.CollectionFormat != "multi" {
			w.fail("%s: the list %s is not repeated", o.ID, p.Name)
		}
	}
	questions := ""
	if optional.Len() > 0 {
		name := c.name + "Query"
		w.claim(name, "the questions of "+o.ID)
		questions = fmt.Sprintf("\n// %s is what %s can be asked for.\ntype %s struct {\n%s}\n", name, c.name, name, optional.String())
		c.args, c.query[0] = append(c.args, "q *"+name), "q"
	}
	return questions + w.body(c, o)
}

// body adds the argument for the body, and returns its type if that has no
// name in the description.
func (w *goWriter) body(c *goCall, o *operation) string {
	i := slices.IndexFunc(o.Parameters, func(p *parameter) bool { return p.In == "body" })
	if i < 0 {
		return ""
	}
	s, typ, define := o.Parameters[i].Schema, "", ""
	switch {
	case w.d.typeName(s) != "":
		typ = "*" + w.d.typeName(s)
	case s.Type == "string": // the bytes of a file
		typ = "io.Reader"
	default:
		typ = "*" + c.name + "Body"
		w.claim(typ[1:], "the body of "+o.ID)
		define = fmt.Sprintf("\n// %s is what %s sends.\ntype %s %s\n", typ[1:], c.name, typ[1:], w.typeOf(s, true))
	}
	c.args = append(c.args, "body "+typ)
	c.request = append(c.request, "body: body")
	return define
}

// answer returns the types an answer needs, what the method returns and its
// body.
func (w *goWriter) answer(o *operation, name, request string) (types, returns, body string) {
	byType := map[string]string{} // the first status with this type
	var first *schema
	for _, status := range slices.Sorted(maps.Keys(o.Responses)) {
		s := o.Responses[status].Schema
		if status >= "300" || s == nil {
			continue
		}
		if s.Type == "file" || slices.Contains(o.Produces, "text/csv") {
			return "", "(*http.Response, error)", "return c.send(ctx, " + request + ")"
		}
		if first == nil {
			first = s
		}
		if typ := w.typeOf(s, false); byType[typ] == "" {
			byType[typ] = status
		}
	}
	switch {
	case first == nil:
		return "", "error", "return c.none(ctx, " + request + ")"
	case len(byType) > 1:
		return w.severalAnswers(o, name, request, byType)
	}
	typ := w.typeOf(first, false)
	if w.d.typeName(first) == "" {
		typ = name + "Answer"
		w.claim(typ, "the answer of "+o.ID)
		types = fmt.Sprintf("\n// %s is the answer of %s.\ntype %s %s\n%s", typ, name, typ, w.typeOf(first, false), nextCursor(typ, first))
	}
	return types, "(*" + typ + ", error)", "return call[" + typ + "](ctx, c, " + request + ")"
}

// severalAnswers is for an operation whose type depends on the status: one
// struct with a field for each, of which one is set.
func (w *goWriter) severalAnswers(o *operation, name, request string, byType map[string]string) (types, returns, body string) {
	answer := name + "Answer"
	w.claim(answer, "the answer of "+o.ID)
	var fields, cases strings.Builder
	for _, typ := range slices.Sorted(maps.Keys(byType)) {
		if w.d.types[typ] == nil {
			w.fail("%s: one of several answers has no name", o.ID)
		}
		if text := o.Responses[byType[typ]].Description; text != "OK" {
			fields.WriteString(goComment(text))
		}
		fmt.Fprintf(&fields, "%s *%s\n", typ, typ)
		fmt.Fprintf(&cases, "case %s:\nreturn &answer.%s\n", byType[typ], typ)
	}
	types = fmt.Sprintf("\n// %s has one of its fields set.\ntype %s struct {\n%s}\n", answer, answer, fields.String())
	body = fmt.Sprintf("answer := &%s{}\nerr := c.read(ctx, %s, func(status int) any {\nswitch status {\n%s}\nreturn nil\n})\nif err != nil {\nreturn nil, err\n}\nreturn answer, nil",
		answer, request, cases.String())
	return types, "(*" + answer + ", error)", body
}

// argName makes agentID of agent_id, and from_ of a word that Go or the method
// itself needs.
func argName(s string) string {
	first, rest, _ := strings.Cut(strings.ToLower(notInName.ReplaceAllString(s, "_")), "_")
	name := first + goName(rest)
	if slices.Contains([]string{"body", "c", "ctx", "q", "query", "request", "answer", "url", "type", "range", "func"}, name) {
		name += "_"
	}
	return name
}
