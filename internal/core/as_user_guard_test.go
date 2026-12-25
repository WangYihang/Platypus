package core

import (
	"go/ast"
	"go/types"
	"slices"
	"strings"
	"testing"

	"golang.org/x/tools/go/packages"
)

const module = "github.com/WangYihang/Platypus/internal/"

// goAround are the packages that may use a link directly: those that make it,
// the CLI, the agent, and the links between replicas of the server.
var goAround = []string{module + "core", module + "link", module + "agent", module + "cmd/cli", module + "cmd/agent", module + "cluster"}

// TestAgentsAreCalledThroughCore holds the server to Streams and CallAgentRPC,
// which ask as whom to call: a stream that is opened on the link itself is done
// with the rights of the agent, whatever the role says.
func TestAgentsAreCalledThroughCore(t *testing.T) {
	if testing.Short() {
		t.Skip("type-checks the server")
	}
	// It must see each way around in a file that takes them all.
	if got := waysAround(t, module+"core/testdata/goaround"); len(got) != 4 {
		t.Fatalf("the guard finds %d of 4 in testdata/goaround: %v", len(got), got)
	}
	for _, where := range waysAround(t, module+"...") {
		t.Errorf("%s: use core.Streams or core.CallAgentRPC and say as whom (docs/design/run-as-user.md)", where)
	}
}

func waysAround(t *testing.T, pattern string) []string {
	t.Helper()
	pkgs, err := packages.Load(&packages.Config{
		Mode: packages.NeedName | packages.NeedFiles | packages.NeedImports | packages.NeedDeps | packages.NeedSyntax | packages.NeedTypes | packages.NeedTypesInfo,
	}, pattern)
	if err != nil || packages.PrintErrors(pkgs) > 0 || len(pkgs) == 0 {
		t.Fatalf("load %s: %v", pattern, err)
	}
	var found []string
	for _, pkg := range pkgs {
		if len(pkgs) > 1 && slices.ContainsFunc(goAround, func(p string) bool { return pkg.PkgPath == p || strings.HasPrefix(pkg.PkgPath, p+"/") }) {
			continue
		}
		for _, f := range pkg.Syntax {
			ast.Inspect(f, func(n ast.Node) bool {
				if what := opensDirectly(pkg.TypesInfo, n); what != "" {
					found = append(found, pkg.Fset.Position(n.Pos()).String()+": "+what)
				}
				return true
			})
		}
	}
	return found
}

// opensDirectly says how n opens a stream without core, or "".
func opensDirectly(info *types.Info, n ast.Node) string {
	switch n := n.(type) {
	case *ast.SelectorExpr:
		fn, _ := info.Uses[n.Sel].(*types.Func)
		if fn == nil || fn.Pkg() == nil || fn.Pkg().Path() != module+"link" {
			return ""
		}
		sig, _ := fn.Type().(*types.Signature)
		if recv := sig.Recv(); recv != nil && isSession(recv.Type()) && strings.HasPrefix(fn.Name(), "Open") || strings.HasPrefix(fn.Name(), "CallRPC") {
			return fn.FullName()
		}
	case *ast.CallExpr:
		sig, _ := info.TypeOf(n.Fun).(*types.Signature)
		if sig == nil {
			return ""
		}
		for i, arg := range n.Args {
			if i < sig.Params().Len() && isSession(info.TypeOf(arg)) && opens(sig.Params().At(i).Type()) {
				return "a link.Session is passed as something that opens streams"
			}
		}
	}
	return ""
}

func isSession(t types.Type) bool {
	p, _ := t.(*types.Pointer)
	if p == nil {
		return false
	}
	named, _ := p.Elem().(*types.Named)
	return named != nil && named.Obj().Pkg() != nil && named.Obj().Pkg().Path() == module+"link" && named.Obj().Name() == "Session"
}

func opens(t types.Type) bool {
	i, _ := t.Underlying().(*types.Interface)
	if i == nil {
		return false
	}
	for m := range i.Methods() {
		if strings.HasPrefix(m.Name(), "Open") {
			return true
		}
	}
	return false
}
