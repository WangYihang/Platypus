package api

import (
	"go/ast"
	"go/constant"
	"go/types"
	"slices"
	"strings"
	"testing"

	"golang.org/x/tools/go/packages"
)

// ownErrors are the functions that answer errors in another format,
// because no client of the API reads them.
var ownErrors = map[string]string{
	"Enroll":                 "read by agents, which show the text",
	"serveInstallScriptWith": "piped into a shell",
	"writeInstallResponse":   "the install script again",
	"serveFile":              "a missing file of the web UI",
}

// statusHelpers write a success with the status they are given. Their
// calls are checked like those of c.JSON.
var statusHelpers = []string{"writeOpResult", "writePreset"}

// ginWriters are the methods of gin.Context and http.ResponseWriter that
// take a status first.
var ginWriters = []string{
	"JSON", "IndentedJSON", "SecureJSON", "JSONP", "PureJSON", "AsciiJSON", "XML", "YAML", "TOML", "ProtoBuf", "HTML",
	"String", "Data", "DataFromReader", "Render", "Negotiate", "Status",
	"AbortWithStatus", "AbortWithStatusJSON", "AbortWithStatusPureJSON", "AbortWithError", "WriteHeader",
}

// errorWriters lists the functions of the package at pattern that may
// answer an error by themselves: function name to "file:line: how".
func errorWriters(t *testing.T, pattern string) map[string]string {
	t.Helper()
	pkgs, err := packages.Load(&packages.Config{
		Mode: packages.NeedName | packages.NeedFiles | packages.NeedSyntax | packages.NeedTypes | packages.NeedTypesInfo,
	}, pattern)
	if err != nil {
		t.Fatalf("load package: %v", err)
	}
	if packages.PrintErrors(pkgs) > 0 || len(pkgs) != 1 {
		t.Fatal("package does not type-check")
	}
	pkg := pkgs[0]
	out := map[string]string{}
	for _, f := range pkg.Syntax {
		for _, d := range f.Decls {
			name := "(package level)"
			if fd, ok := d.(*ast.FuncDecl); ok {
				name = fd.Name.Name
			}
			if slices.Contains(statusHelpers, name) {
				continue
			}
			ast.Inspect(d, func(n ast.Node) bool {
				if call, ok := n.(*ast.CallExpr); ok {
					if how := errorAnswer(pkg.TypesInfo, call); how != "" {
						out[name] = pkg.Fset.Position(call.Pos()).String() + ": " + how
					}
				}
				return true
			})
		}
	}
	return out
}

// errorAnswer says how call may answer an error, or "".
func errorAnswer(info *types.Info, call *ast.CallExpr) string {
	var id *ast.Ident
	switch f := ast.Unparen(call.Fun).(type) {
	case *ast.SelectorExpr:
		id = f.Sel
	case *ast.Ident:
		id = f
	default:
		return ""
	}
	fn, ok := info.Uses[id].(*types.Func)
	if !ok || fn.Pkg() == nil {
		return ""
	}
	status := -1
	recv := fn.Signature().Recv()
	switch path := fn.Pkg().Path(); {
	case path == "net/http" && recv == nil && (fn.Name() == "Error" || fn.Name() == "NotFound"):
		return "http." + fn.Name()
	case recv != nil && (path == "net/http" || path == "github.com/gin-gonic/gin") && slices.Contains(ginWriters, fn.Name()):
		status = 0
	case recv == nil && slices.Contains(statusHelpers, fn.Name()):
		status = 1
	}
	if status < 0 || len(call.Args) <= status {
		return ""
	}
	v := info.Types[call.Args[status]].Value
	if v == nil {
		return fn.Name() + " with a status that is not a constant"
	}
	if n, ok := constant.Int64Val(v); ok && n < 400 {
		return ""
	}
	return fn.Name() + " with status " + v.String()
}

// TestErrorsHaveOneWriter: every error answer is written by writeError or
// apierror.Write, which give it a code (#547).
func TestErrorsHaveOneWriter(t *testing.T) {
	if testing.Short() {
		t.Skip("type-checks packages")
	}
	fixture := errorWriters(t, "./testdata/errorfixture")
	for _, name := range []string{"JSON", "Abort", "Text", "Status", "Bare", "Data", "Header", "Plain", "Unknown"} {
		if fixture[name] == "" {
			t.Errorf("the guard misses errorfixture.%s", name)
		}
	}
	if fixture["Good"] != "" {
		t.Errorf("the guard refuses a success: %s", fixture["Good"])
	}
	seen := map[string]bool{}
	for _, pattern := range []string{".", "../core", "../webui"} {
		for name, where := range errorWriters(t, pattern) {
			if ownErrors[name] != "" {
				seen[name] = true
				continue
			}
			t.Errorf("%s: %s\n\tuse writeError (outside this package apierror.Write); see docs/design/error-codes.md", name, strings.TrimSpace(where))
		}
	}
	for name := range ownErrors {
		if !seen[name] {
			t.Errorf("%s answers no error of its own any more: drop it from ownErrors", name)
		}
	}
}
