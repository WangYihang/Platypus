package finding_texts

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const hostaudit = "hostaudit"

// goPackage is one directory of the server with rules in it.
type goPackage struct {
	t      *testing.T
	files  []*ast.File
	consts map[string]ast.Expr
	// shared are the constants of hostaudit.
	shared map[string]ast.Expr
}

// goTexts adds the rules (hostaudit.Rule) of every package of the server, by
// the prefix of their ruleset, and its notes.
func goTexts(t *testing.T, into texts) {
	base := parseGo(t, root+"internal/"+hostaudit)
	base.shared = base.consts
	dirs, err := filepath.Glob(root + "internal/*")
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range dirs {
		p := base
		if filepath.Base(dir) != hostaudit {
			if p = parseGo(t, dir); !p.uses(hostaudit) {
				continue
			}
			p.shared = base.consts
		}
		p.add(into)
	}
}

func parseGo(t *testing.T, dir string) *goPackage {
	p := &goPackage{t: t, consts: map[string]ast.Expr{}}
	names, err := filepath.Glob(dir + "/*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		p.files = append(p.files, f)
		ast.Inspect(f, func(n ast.Node) bool {
			d, ok := n.(*ast.GenDecl)
			if !ok || d.Tok != token.CONST {
				return true
			}
			for _, s := range d.Specs {
				v := s.(*ast.ValueSpec)
				for i, value := range v.Values {
					p.consts[v.Names[i].Name] = value
				}
			}
			return false
		})
	}
	return p
}

func (p *goPackage) uses(name string) bool {
	for _, f := range p.files {
		for _, i := range f.Imports {
			if strings.HasSuffix(i.Path.Value, "/"+name+`"`) {
				return true
			}
		}
	}
	return false
}

func (p *goPackage) add(into texts) {
	prefix := ""
	// The rule that hostaudit itself has is added to every ruleset of flags.
	shared := p.files[0].Name.Name == hostaudit
	if shared {
		prefix = "*."
	}
	var rules []map[string]ast.Expr
	var notes ast.Expr
	for _, f := range p.files {
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.CallExpr:
				if name(n.Fun) == "NewFlagRules" {
					prefix, notes = p.text(n.Args[0]), n.Args[2]
				}
			case *ast.CompositeLit:
				fields := fieldsOf(n)
				switch {
				case (n.Type == nil || name(n.Type) == "Rule") && fields["ID"] != nil && fields["Remediation"] != nil:
					rules = append(rules, fields)
				case name(n.Type) == "Ruleset" && fields["Prefix"] != nil && !shared:
					prefix, notes = p.text(fields["Prefix"]), fields["Notes"]
				}
			}
			return true
		})
	}
	if len(rules) == 0 {
		return
	}
	if prefix == "" {
		p.t.Fatalf("package %s has rules and no ruleset", p.files[0].Name)
	}
	for _, r := range rules {
		into.add("finding", prefix+p.text(r["ID"]), map[string]string{
			"title": p.text(r["Title"]), "description": p.text(r["Description"]), "remediation": p.text(r["Remediation"]),
		})
	}
	if lit, ok := notes.(*ast.CompositeLit); ok {
		for _, e := range lit.Elts {
			kv := e.(*ast.KeyValueExpr)
			into.add("note", prefix+p.text(kv.Key), map[string]string{"text": p.text(kv.Value)})
		}
	}
}

func fieldsOf(lit *ast.CompositeLit) map[string]ast.Expr {
	out := map[string]ast.Expr{}
	for _, e := range lit.Elts {
		if kv, ok := e.(*ast.KeyValueExpr); ok {
			if key, ok := kv.Key.(*ast.Ident); ok {
				out[key.Name] = kv.Value
			}
		}
	}
	return out
}

// name is the last part of a name such as hostaudit.Rule.
func name(e ast.Expr) string {
	switch e := e.(type) {
	case *ast.Ident:
		return e.Name
	case *ast.SelectorExpr:
		return e.Sel.Name
	}
	return ""
}

// text is the value of a string expression.
func (p *goPackage) text(e ast.Expr) string {
	switch e := e.(type) {
	case *ast.BasicLit:
		s, err := strconv.Unquote(e.Value)
		if err != nil {
			p.t.Fatal(err)
		}
		return s
	case *ast.BinaryExpr:
		return p.text(e.X) + p.text(e.Y)
	case *ast.Ident:
		if v := p.consts[e.Name]; v != nil {
			return p.text(v)
		}
	case *ast.SelectorExpr:
		if v := p.shared[e.Sel.Name]; v != nil && name(e.X) == hostaudit {
			return p.text(v)
		}
	case *ast.CallExpr:
		if name(e.Fun) == "TrimSpace" {
			return strings.TrimSpace(p.text(e.Args[0]))
		}
	}
	p.t.Fatalf("package %s: this test cannot read the text %#v; extend goPackage.text", p.files[0].Name, e)
	return ""
}
