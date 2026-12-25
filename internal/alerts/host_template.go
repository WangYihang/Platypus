package alerts

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"text/template/parse"
	"unicode/utf8"

	"github.com/WangYihang/Platypus/internal/storage"
)

// A channel may have a template of its own for the message about one host. It
// is parsed as those of Go, but only texts, fields, if and the functions of
// conditions are allowed, and it is run here: so it cannot loop or call.

// Limits of a template, and of the text that it makes, in characters.
const (
	MaxTemplateTitle = 200
	MaxTemplateText  = 4_000
)

// What is wrong with a template, by TemplateProblem.Reason.
const (
	TemplateSyntax     = "syntax"
	TemplateNotAllowed = "not_allowed"
	TemplateNoField    = "unknown_field"
	TemplateFieldOff   = "field_off"
	TemplateTooLong    = "too_long"
)

// TemplateProblem is why a template cannot be used.
type TemplateProblem struct {
	Part   string `json:"part" enums:"title,text"`
	Line   int    `json:"line"`
	Reason string `json:"reason" enums:"syntax,not_allowed,unknown_field,field_off,too_long"`
	// What is the field, what is not allowed, the most characters, or for syntax
	// what the parser says, in English.
	What string `json:"what"`
	// Setting is the one that field_off needs.
	Setting string `json:"setting,omitempty" enums:"addresses,people,note"`
}

func (p *TemplateProblem) Error() string {
	why := p.What
	switch p.Reason {
	case TemplateNotAllowed:
		why = p.What + " is not allowed: a template has text, fields, if and else, with and, or, not, eq and ne"
	case TemplateNoField:
		why = "there is no field " + p.What
	case TemplateFieldOff:
		why = "the field " + p.What + " needs the setting " + p.Setting
	case TemplateTooLong:
		why = "it has more than " + p.What + " characters"
	}
	return fmt.Sprintf("host_template: %s, line %d: %s", p.Part, p.Line, why)
}

// templateRun is one use of a template.
type templateRun struct {
	field func(name string) any // a string or a bool
	out   []ownPart
}

type (
	templateStep func(*templateRun)
	templateExpr func(*templateRun) any
)

type compiler struct {
	part, src string
	has       func(setting string) bool
}

// hostTemplate is one that may be used.
type hostTemplate struct{ title, text templateStep }

// compileTemplate checks t for a channel that has the settings.
func compileTemplate(t storage.HostTemplate, has func(setting string) bool) (*hostTemplate, *TemplateProblem) {
	title, problem := (&compiler{"title", t.Title, has}).compile(MaxTemplateTitle)
	if problem != nil {
		return nil, problem
	}
	text, problem := (&compiler{"text", t.Text, has}).compile(MaxTemplateText)
	if problem != nil {
		return nil, problem
	}
	return &hostTemplate{title, text}, nil
}

// CheckTemplate is an error, a *TemplateProblem, when a channel with these
// settings cannot use t.
func CheckTemplate(t storage.HostTemplate, has func(setting string) bool) error {
	if _, problem := compileTemplate(t, has); problem != nil {
		return problem
	}
	return nil
}

// syntaxError is how the parser writes one, "template: text:3: unexpected EOF".
var syntaxError = regexp.MustCompile(`^template: \w+:(\d+)(?::\d+)?: (.*)$`)

func (c *compiler) compile(most int) (templateStep, *TemplateProblem) {
	if utf8.RuneCountInString(c.src) > most {
		return nil, &TemplateProblem{Part: c.part, Line: 1, Reason: TemplateTooLong, What: strconv.Itoa(most)}
	}
	tree := parse.New(c.part)
	tree.Mode = parse.SkipFuncCheck
	set := map[string]*parse.Tree{}
	if _, err := tree.Parse(c.src, "", "", set); err != nil {
		p := &TemplateProblem{Part: c.part, Line: 1, Reason: TemplateSyntax, What: err.Error()}
		if m := syntaxError.FindStringSubmatch(p.What); m != nil {
			p.Line, _ = strconv.Atoi(m[1])
			p.What = m[2]
		}
		return nil, p
	}
	for name := range set {
		if name != c.part {
			return nil, &TemplateProblem{Part: c.part, Line: 1, Reason: TemplateNotAllowed, What: "define"}
		}
	}
	return c.list(tree.Root)
}

func (c *compiler) problem(n parse.Node, reason, what string) *TemplateProblem {
	at := min(int(n.Position()), len(c.src))
	return &TemplateProblem{Part: c.part, Line: 1 + strings.Count(c.src[:at], "\n"), Reason: reason, What: what}
}

func (c *compiler) list(l *parse.ListNode) (templateStep, *TemplateProblem) {
	var steps []templateStep
	if l != nil {
		for _, n := range l.Nodes {
			step, problem := c.node(n)
			if problem != nil {
				return nil, problem
			}
			steps = append(steps, step)
		}
	}
	return func(r *templateRun) {
		for _, step := range steps {
			step(r)
		}
	}, nil
}

func (c *compiler) node(n parse.Node) (templateStep, *TemplateProblem) {
	switch n := n.(type) {
	case *parse.TextNode:
		text := string(n.Text)
		return func(r *templateRun) { r.out = append(r.out, ownPart{Text: text, authors: true}) }, nil
	case *parse.ActionNode:
		get, problem := c.pipe(n.Pipe)
		if problem != nil {
			return nil, problem
		}
		return func(r *templateRun) { r.out = append(r.out, ownPart{Text: fmt.Sprint(get(r))}) }, nil
	case *parse.IfNode:
		return c.ifNode(n)
	}
	return nil, c.problem(n, TemplateNotAllowed, keyword(n))
}

// keyword is what an action begins with, such as "range".
func keyword(n parse.Node) string {
	word, _, _ := strings.Cut(strings.Trim(n.String(), "{} "), " ")
	return word
}

func (c *compiler) ifNode(n *parse.IfNode) (templateStep, *TemplateProblem) {
	when, problem := c.pipe(n.Pipe)
	if problem != nil {
		return nil, problem
	}
	then, problem := c.list(n.List)
	if problem != nil {
		return nil, problem
	}
	otherwise, problem := c.list(n.ElseList)
	return func(r *templateRun) {
		if isTrue(when(r)) {
			then(r)
		} else {
			otherwise(r)
		}
	}, problem
}

func isTrue(v any) bool { return v != "" && v != false }

func (c *compiler) pipe(p *parse.PipeNode) (templateExpr, *TemplateProblem) {
	switch {
	case len(p.Decl) > 0:
		return nil, c.problem(p, TemplateNotAllowed, p.Decl[0].String())
	case len(p.Cmds) != 1:
		return nil, c.problem(p, TemplateNotAllowed, "|")
	}
	args := p.Cmds[0].Args
	name, called := args[0].(*parse.IdentifierNode)
	if !called {
		if len(args) > 1 {
			return nil, c.problem(args[1], TemplateNotAllowed, args[1].String())
		}
		return c.arg(args[0])
	}
	call, known := templateFuncs[name.Ident]
	if !known {
		return nil, c.problem(name, TemplateNotAllowed, name.Ident)
	}
	if n := len(args) - 1; n < call.least || n > call.most {
		return nil, c.problem(name, TemplateSyntax, "wrong number of arguments for "+name.Ident)
	}
	var values []templateExpr
	for _, a := range args[1:] {
		value, problem := c.arg(a)
		if problem != nil {
			return nil, problem
		}
		values = append(values, value)
	}
	return func(r *templateRun) any { return call.of(r, values) }, nil
}

func (c *compiler) arg(n parse.Node) (templateExpr, *TemplateProblem) {
	switch n := n.(type) {
	case *parse.PipeNode:
		return c.pipe(n)
	case *parse.StringNode:
		return func(*templateRun) any { return n.Text }, nil
	case *parse.BoolNode:
		return func(*templateRun) any { return n.True }, nil
	case *parse.FieldNode:
		name := n.Ident[0]
		field, known := templateFields[name]
		switch {
		case !known || len(n.Ident) > 1:
			return nil, c.problem(n, TemplateNoField, n.String())
		case field.needs != "" && !c.has(field.needs):
			problem := c.problem(n, TemplateFieldOff, n.String())
			problem.Setting = field.needs
			return nil, problem
		}
		return func(r *templateRun) any { return r.field(name) }, nil
	}
	return nil, c.problem(n, TemplateNotAllowed, n.String())
}

type templateFunc struct {
	least, most int
	of          func(*templateRun, []templateExpr) any
}

const manyArgs = 100

// templateFuncs are as in text/template: and and or return one of their
// arguments, eq compares the first with each other.
var templateFuncs = map[string]templateFunc{
	"and": {1, manyArgs, func(r *templateRun, args []templateExpr) any { return shortCircuit(r, args, false) }},
	"or":  {1, manyArgs, func(r *templateRun, args []templateExpr) any { return shortCircuit(r, args, true) }},
	"not": {1, 1, func(r *templateRun, args []templateExpr) any { return !isTrue(args[0](r)) }},
	"ne":  {2, 2, func(r *templateRun, args []templateExpr) any { return args[0](r) != args[1](r) }},
	"eq": {2, manyArgs, func(r *templateRun, args []templateExpr) any {
		first := args[0](r)
		return slices.ContainsFunc(args[1:], func(a templateExpr) bool { return a(r) == first })
	}},
}

// shortCircuit is the first that is true, or false, else the last.
func shortCircuit(r *templateRun, args []templateExpr, is bool) any {
	var v any
	for _, a := range args {
		if v = a(r); isTrue(v) == is {
			break
		}
	}
	return v
}
