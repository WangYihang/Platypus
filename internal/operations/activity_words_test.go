package operations

import (
	"cmp"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// notOfAHost are the actions, or what they begin with, whose rows never name a
// host as their target, so that no timeline has them.
var notOfAHost = []string{
	"account_link.", "activities.", "backup.", "bulk_task.", "ca.", "cert.", "command.dispatch", "enrollment_preset.",
	"file.hold", "host.relay.set", "inspection.", "inspection_run.", "install.", "inventory.auth.export", "inventory.auth.search",
	"inventory.compare", "inventory.compare.", "inventory.env.export", "inventory.env.search", "inventory.history.export",
	"inventory.history.search", "inventory.machines.", "inventory.policy.update", "inventory.ssh.search", "join_key.", "marketplace.",
	"new_version.", "pat.", "plugin.publisher.", "project.", "project_secret.", "resumable_schedule.create", "role.", "script.",
	"server.", "server_channel.", "server_delivery.", "settings.", "usage_statistics.", "user.",
	// prepare.json has their words.
	"host.prepare_failed", "host.prepare_retry", "host.prepared",
}

// Every activity that the timeline of a host can show has words in the web UI,
// in each language. An action that never is of a host belongs to notOfAHost.
func TestActivitiesOfAHostHaveWords(t *testing.T) {
	need := map[string]bool{}
	svc := New(Deps{})
	leftOut := svc.timelineNotActions()
	for _, spec := range svc.specs {
		if a := spec.Audit; a != nil && a.Target != TargetProject {
			need[a.Action] = true
		}
	}
	for _, methods := range systemPluginRules {
		for _, rule := range methods {
			need[rule.action] = true
		}
	}
	for _, action := range recordedDirectly(t) {
		need[action] = true
	}
	need["file.direct"] = true // internal/api writes it
	delete(need, "")
	for action := range need {
		if kind, _, _ := strings.Cut(action, "."); kind == "shell" && action != "shell.attach" { // a remote desktop ends with its page
			need[desktopRow(action)] = true
		}
	}
	for action := range need {
		if slices.Contains(leftOut, action) || slices.ContainsFunc(notOfAHost, func(p string) bool {
			return p == action || strings.HasSuffix(p, ".") && strings.HasPrefix(action, p)
		}) {
			delete(need, action)
		}
	}
	for _, language := range []string{"en-US", "zh-CN"} {
		raw, err := os.ReadFile("../../desktop/frontend/src/i18n/locales/" + language + "/activities.json")
		if err != nil {
			t.Fatal(err)
		}
		var texts struct {
			Kind map[string]string `json:"kind"`
		}
		if err := json.Unmarshal(raw, &texts); err != nil {
			t.Fatal(err)
		}
		for action := range need {
			if texts.Kind[action] == "" {
				t.Errorf("%s: activities.json has no words for %q", language, action)
			}
		}
		for action := range texts.Kind {
			if !need[action] {
				t.Errorf("%s: no timeline shows %q", language, action)
			}
		}
	}
}

// recordedDirectly are the actions of the rows that the code writes beside those
// of the operations, or gives to an operation in place of its own: Action of an
// activity.Input, what is assigned to an action, and what is passed to a function
// that writes a row.
func recordedDirectly(t *testing.T) (out []string) {
	literals := func(exprs ...ast.Expr) {
		for _, e := range exprs {
			if lit, ok := e.(*ast.BasicLit); ok && lit.Kind == token.STRING {
				if s, _ := strconv.Unquote(lit.Value); strings.Contains(strings.Trim(s, "."), ".") {
					out = append(out, s)
				}
			}
		}
	}
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		parsed, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(parsed, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.CompositeLit:
				if types.ExprString(cmp.Or[ast.Expr](n.Type, ast.NewIdent(""))) != "activity.Input" {
					break
				}
				for _, e := range n.Elts {
					if kv := e.(*ast.KeyValueExpr); types.ExprString(kv.Key) == "Action" {
						literals(kv.Value)
					}
				}
			case *ast.AssignStmt:
				if slices.ContainsFunc(n.Lhs, func(e ast.Expr) bool { return strings.HasSuffix(strings.ToLower(types.ExprString(e)), "action") }) {
					literals(n.Rhs...)
				}
			case *ast.CallExpr:
				f := types.ExprString(n.Fun)
				if slices.Contains([]string{"row", "sessionRow", "record", "setAction"}, f[strings.LastIndex(f, ".")+1:]) {
					literals(n.Args...)
				}
			}
			return true
		})
	}
	return out
}
