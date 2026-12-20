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
// that takes one of them (core.CallAgentRPC), unless the file is on
// handlersNotYetOnOperations. The list may only shrink: a listed file
// that no longer reaches either is an error too, so it is taken off
// as soon as it is migrated. It must be empty when #441 closes.
var handlersNotYetOnOperations = []string{
	"agent_link_capool.go",
	"handler_account_pat_v1.go",
	"handler_activities_v1.go",
	"handler_admin_roles_v1.go",
	"handler_agent_link_v2.go",
	"handler_agent_upgrade_v1.go",
	"handler_auth_v1.go",
	"handler_bulk_exec_v2.go",
	"handler_bulk_plugin_call_v2.go",
	"handler_bulk_sysinfo_v2.go",
	"handler_ca_v1.go",
	"handler_config_audit_v1.go",
	"handler_enroll_v2.go",
	"handler_enrollment_presets_v1.go",
	"handler_enrollment_tokens_v1.go",
	"handler_fleet_upgrades_v1.go",
	"handler_host_logs_v1.go",
	"handler_hosts_v1.go",
	"handler_install_tokens_v1.go",
	"handler_plugins_v1.go",
	"handler_project_secrets_v1.go",
	"handler_projects_v1.go",
	"handler_recordings.go",
	"handler_resumable_jobs_v1.go",
	"handler_rpc_v2.go",
	"handler_security_findings_v1.go",
	"handler_sessions_v2.go",
	"handler_terminal_v2.go",
	"handler_topology_v1.go",
	"handler_users_v1.go",
	"host_control_proof.go",
	"host_cron_reboot.go",
	"host_inventory.go",
	"hosts_list_etag.go",
	"notify_authz.go",
	"plugin_compat.go",
	"rbac.go",
	"token_verifier.go",
	"ws_ticket.go",
}

const modulePath = "github.com/WangYihang/Platypus/internal/"

var backendPackages = []string{modulePath + "storage", modulePath + "core", modulePath + "link"}

// reachesBackend names what a called function reaches directly:
// "storage", "agent link" or "" for neither.
func reachesBackend(fn *types.Func) string {
	sig, _ := fn.Type().(*types.Signature)
	if sig == nil {
		return ""
	}
	if recv := sig.Recv(); recv != nil {
		return backendOf(recv.Type(), true)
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
// core.AgentLinkService and link.Session are the agent link.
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
	}
	return ""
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
	// Keep the guard honest: it must see the calls of a file known to
	// make them.
	if !strings.Contains(calls["handler_rpc_v2.go"], "agent link") {
		t.Fatalf("guard misses core.CallAgentRPC in handler_rpc_v2.go: %q", calls["handler_rpc_v2.go"])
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
			t.Errorf("%s no longer reaches storage or the agent link: remove it from handlersNotYetOnOperations", file)
		}
	}
}
