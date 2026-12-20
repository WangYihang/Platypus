package api

import (
	"go/ast"
	"go/types"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"

	"golang.org/x/tools/go/packages"
)

// The operation-layer ratchet (#441). A handler in internal/api is a
// thin adapter: it parses the request, calls an operation
// (internal/operations) and maps its error. It does not reach storage
// or the agent link itself; the operation does, behind its
// authorization.
//
// TestHandlersGoThroughOperations fails when a non-test file of this
// package calls a method of storage.DB or of a storage repository,
// a method of core.AgentLinkService or link.Session, or a function
// that takes one of them (core.CallAgentRPC), or writes the activity
// log itself (activity.Record and friends, an activity.Recorder, or
// this package's RecordActivity / TimeActivity /
// RecordSystemActivity), unless the file is on
// handlersNotYetOnOperations. The list may only shrink: a listed file
// that no longer reaches either is an error too, so it is taken off
// as soon as it is migrated. It must be empty when #441 closes.
var handlersNotYetOnOperations = []string{
	"activity_recorder.go",
	"agent_link_capool.go",
	"handler_account_pat_v1.go",
	"handler_agent_link_v2.go",
	"handler_auth_v1.go",
	"handler_ca_v1.go",
	"handler_enroll_v2.go",
	"handler_enrollment_presets_v1.go",
	"handler_enrollment_tokens_v1.go",
	"handler_install_tokens_v1.go",
	"notify_authz.go",
	"rbac.go",
	"token_verifier.go",
	"ws_ticket.go",
}

const modulePath = "github.com/WangYihang/Platypus/internal/"

var backendPackages = []string{modulePath + "storage", modulePath + "core", modulePath + "link"}

// activityWriters are the functions that write the activity log
// directly, by package: an operation's audit interceptor does that for
// handlers that go through it.
var activityWriters = map[string][]string{
	modulePath + "activity": {"Record", "RecordWithContext", "Time"},
	modulePath + "api":      {"RecordActivity", "TimeActivity", "RecordSystemActivity"},
}

// reachesBackend names what a called function reaches directly:
// "storage", "agent link", "activity recorder" or "" for none.
func reachesBackend(fn *types.Func) string {
	sig, _ := fn.Type().(*types.Signature)
	if sig == nil {
		return ""
	}
	if recv := sig.Recv(); recv != nil {
		return backendOf(recv.Type(), true)
	}
	if fn.Pkg() != nil && slices.Contains(activityWriters[fn.Pkg().Path()], fn.Name()) {
		return "activity recorder"
	}
	// Package functions of storage, core and link that take the DB,
	// the link service or a session (core.CallAgentRPC). Passing one
	// to a constructor elsewhere is wiring, not a use.
	if fn.Pkg() == nil || !slices.Contains(backendPackages, fn.Pkg().Path()) {
		return ""
	}
	for i := range sig.Params().Len() {
		if b := backendOf(sig.Params().At(i).Type(), false); b != "" {
			return b
		}
	}
	return ""
}

// backendOf classifies a type: storage.DB and its repositories are
// storage (repositories only as a receiver: functions take the DB),
// core.AgentLinkService and link.Session are the agent link, an
// activity.Recorder (as a receiver) the activity recorder.
func backendOf(t types.Type, receiver bool) string {
	if p, ok := t.(*types.Pointer); ok {
		t = p.Elem()
	}
	named, ok := t.(*types.Named)
	if !ok || named.Obj().Pkg() == nil {
		return ""
	}
	pkg, name := named.Obj().Pkg().Path(), named.Obj().Name()
	switch {
	case pkg == modulePath+"storage" && (name == "DB" || (receiver && strings.HasSuffix(name, "Repo"))):
		return "storage"
	case pkg == modulePath+"core" && name == "AgentLinkService", pkg == modulePath+"link" && name == "Session":
		return "agent link"
	case receiver && pkg == modulePath+"activity" && name == "Recorder":
		return "activity recorder"
	}
	return ""
}

// linkMethod is the named method of core.AgentLinkService.
func linkMethod(t *testing.T, name string) *types.Func {
	t.Helper()
	pkgs, err := packages.Load(&packages.Config{Mode: packages.NeedName | packages.NeedTypes}, modulePath+"core")
	if err != nil || len(pkgs) != 1 || pkgs[0].Types == nil {
		t.Fatalf("load core: %v", err)
	}
	obj := pkgs[0].Types.Scope().Lookup("AgentLinkService")
	if obj == nil {
		t.Fatal("core.AgentLinkService not found")
	}
	m, _, _ := types.LookupFieldOrMethod(types.NewPointer(obj.Type()), true, obj.Pkg(), name)
	fn, ok := m.(*types.Func)
	if !ok {
		t.Fatalf("core.AgentLinkService.%s not found", name)
	}
	return fn
}

// backendCalls maps each non-test file of this package to the first
// backend use found in it, "file:line: storage via X.Hosts".
func backendCalls(t *testing.T) map[string]string {
	t.Helper()
	cfg := &packages.Config{Mode: packages.NeedName | packages.NeedFiles | packages.NeedSyntax | packages.NeedTypes | packages.NeedTypesInfo}
	pkgs, err := packages.Load(cfg, ".")
	if err != nil {
		t.Fatalf("load package: %v", err)
	}
	if packages.PrintErrors(pkgs) > 0 || len(pkgs) != 1 {
		t.Fatal("package does not type-check")
	}
	pkg := pkgs[0]
	out := map[string]string{}
	for _, f := range pkg.Syntax {
		name := filepath.Base(pkg.Fset.File(f.Pos()).Name())
		ast.Inspect(f, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok || out[name] != "" {
				return out[name] == ""
			}
			fn, ok := pkg.TypesInfo.Uses[sel.Sel].(*types.Func)
			if !ok {
				return true
			}
			if b := reachesBackend(fn); b != "" {
				pos := pkg.Fset.Position(sel.Pos())
				out[name] = pos.String() + ": " + b + " via " + fn.FullName()
			}
			return true
		})
	}
	return out
}

func TestHandlersGoThroughOperations(t *testing.T) {
	if testing.Short() {
		t.Skip("type-checks the package")
	}
	calls := backendCalls(t)
	// Keep the guard honest: it must recognise the agent link's
	// methods, and see the calls of a file known to make them.
	if got := reachesBackend(linkMethod(t, "Get")); got != "agent link" {
		t.Fatalf("guard misses core.AgentLinkService.Get: %q", got)
	}
	if !strings.Contains(calls["activity_recorder.go"], "activity recorder") {
		t.Fatalf("guard misses the activity recorder in activity_recorder.go: %q", calls["activity_recorder.go"])
	}
	var offenders []string
	for file, where := range calls {
		if !slices.Contains(handlersNotYetOnOperations, file) {
			offenders = append(offenders, where)
		}
	}
	sort.Strings(offenders)
	for _, o := range offenders {
		t.Errorf("%s\n\tgo through an operation (internal/operations) instead; see docs/contributing/operations.md", o)
	}
	for _, file := range handlersNotYetOnOperations {
		if calls[file] == "" {
			t.Errorf("%s no longer reaches storage, the agent link or the activity recorder: remove it from handlersNotYetOnOperations", file)
		}
	}
}
