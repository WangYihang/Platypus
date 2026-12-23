package operations

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/storage"
)

var inventoryOps = []string{
	"get_host_environment", "list_command_history", "refresh_host_environment",
	"refresh_command_history", "get_inventory_policy", "set_inventory_policy",
	"get_inventory_status", "search_environment", "export_environment",
	"search_command_history", "export_command_history", "get_host_environment_summary", "list_host_env_variables",
	"get_host_ssh_audit", "list_host_ssh_keys", "search_ssh_keys", "refresh_host_ssh_audit",
	"list_auth_events", "get_auth_events_summary", "search_auth_events", "export_auth_events", "refresh_auth_events",
	"get_host_autostart", "list_host_autostart", "refresh_host_autostart",
	"get_host_containers", "list_host_containers", "list_host_container_images", "refresh_host_containers",
	"get_host_credential_files", "list_host_credential_files", "refresh_host_credential_files",
	"get_host_network_security", "list_host_network_security", "refresh_host_network_security",
	"get_host_package_audit", "list_host_package_audit", "refresh_host_package_audit",
	"get_host_hardware", "list_host_hardware", "refresh_host_hardware",
	"get_host_developer_tools", "list_host_developer_tools", "refresh_host_developer_tools",
	"get_host_git_repositories", "list_host_git_repositories", "refresh_host_git_repositories",
	"get_host_file_integrity", "list_watched_files", "list_file_changes", "list_file_groups", "get_file_watch",
	"refresh_host_file_integrity", "put_file_watch",
	"get_host_neighbours", "list_host_neighbours", "refresh_host_neighbours", "list_network_machines", "mark_network_machine",
	"list_problems", "expect_problem", "unexpect_problem",
	"list_host_changes", "list_inventory_changes",
	"compare_hosts", "export_host_comparison", "read_host_lists",
}

func (f *fixture) callInventory(name string, c *Caller, h *storage.Host) error {
	ctx := context.Background()
	target := HostTarget{Host: h.ID}
	var err error
	switch name {
	case "get_host_environment":
		_, err = f.svc.GetHostEnvironment.Do(ctx, c, &HostEnvironmentRequest{HostTarget: target})
	case "list_command_history":
		_, err = f.svc.ListCommandHistory.Do(ctx, c, &CommandHistoryRequest{HostTarget: target})
	case "refresh_host_environment":
		_, err = f.svc.RefreshHostEnvironment.Do(ctx, c, &RefreshRequest{HostTarget: target})
	case "refresh_command_history":
		_, err = f.svc.RefreshCommandHistory.Do(ctx, c, &RefreshRequest{HostTarget: target})
	case "get_inventory_policy":
		_, err = f.svc.GetInventoryPolicy.Do(ctx, c, &InventoryPolicyRequest{Project: h.ProjectID})
	case "set_inventory_policy":
		_, err = f.svc.SetInventoryPolicy.Do(ctx, c, &SetInventoryPolicyRequest{
			InventoryPolicyRequest: InventoryPolicyRequest{Project: h.ProjectID, HostID: h.ID},
			Mode:                   storage.InventoryModeFull,
		})
	case "get_inventory_status":
		_, err = f.svc.GetInventoryStatus.Do(ctx, c, &InventoryStatusRequest{HostTarget: target})
	case "search_environment":
		_, err = f.svc.SearchEnvironment.Do(ctx, c, &EnvSearchRequest{Project: h.ProjectID})
	case "export_environment":
		_, err = f.svc.ExportEnvironment.Do(ctx, c, &EnvSearchRequest{Project: h.ProjectID})
	case "search_command_history":
		_, err = f.svc.SearchCommandHistory.Do(ctx, c, &HistorySearchRequest{Project: h.ProjectID})
	case "export_command_history":
		_, err = f.svc.ExportCommandHistory.Do(ctx, c, &HistorySearchRequest{Project: h.ProjectID})
	case "get_host_environment_summary":
		_, err = f.svc.GetHostEnvironmentSummary.Do(ctx, c, &HostEnvironmentSummaryRequest{HostTarget: target})
	case "list_host_env_variables":
		_, err = f.svc.ListHostEnvVariables.Do(ctx, c, &HostEnvVariablesRequest{HostTarget: target})
	case "get_host_ssh_audit":
		_, err = f.svc.GetHostSSHAudit.Do(ctx, c, &HostSSHAuditRequest{HostTarget: target})
	case "list_host_ssh_keys":
		_, err = f.svc.ListHostSSHKeys.Do(ctx, c, &HostSSHKeysRequest{HostTarget: target})
	case "search_ssh_keys":
		_, err = f.svc.SearchSSHKeys.Do(ctx, c, &SSHKeySearchRequest{Project: h.ProjectID, Comment: "x"})
	case "refresh_host_ssh_audit":
		_, err = f.svc.RefreshHostSSHAudit.Do(ctx, c, &RefreshRequest{HostTarget: target})
	case "list_auth_events":
		_, err = f.svc.ListAuthEvents.Do(ctx, c, &HostAuthEventsRequest{HostTarget: target})
	case "get_auth_events_summary":
		_, err = f.svc.GetAuthEventsSummary.Do(ctx, c, &AuthEventsSummaryRequest{HostTarget: target})
	case "search_auth_events":
		_, err = f.svc.SearchAuthEvents.Do(ctx, c, &AuthEventSearchRequest{Project: h.ProjectID})
	case "export_auth_events":
		_, err = f.svc.ExportAuthEvents.Do(ctx, c, &AuthEventSearchRequest{Project: h.ProjectID})
	case "refresh_auth_events":
		_, err = f.svc.RefreshAuthEvents.Do(ctx, c, &RefreshRequest{HostTarget: target})
	case "get_host_autostart":
		_, err = f.svc.GetHostAutostart.Do(ctx, c, &HostAutostartRequest{HostTarget: target})
	case "list_host_autostart":
		_, err = f.svc.ListHostAutostart.Do(ctx, c, &AutostartListRequest{HostTarget: target})
	case "refresh_host_autostart":
		_, err = f.svc.RefreshHostAutostart.Do(ctx, c, &RefreshRequest{HostTarget: target})
	case "get_host_containers":
		_, err = f.svc.GetHostContainers.Do(ctx, c, &HostContainersRequest{HostTarget: target})
	case "list_host_containers":
		_, err = f.svc.ListHostContainers.Do(ctx, c, &ContainerListRequest{HostTarget: target})
	case "list_host_container_images":
		_, err = f.svc.ListHostContainerImages.Do(ctx, c, &ContainerImageListRequest{HostTarget: target})
	case "refresh_host_containers":
		_, err = f.svc.RefreshHostContainers.Do(ctx, c, &RefreshRequest{HostTarget: target})
	case "get_host_credential_files":
		_, err = f.svc.GetHostCredentialFiles.Do(ctx, c, &HostAuditRequest{HostTarget: target})
	case "list_host_credential_files":
		_, err = f.svc.ListHostCredentialFiles.Do(ctx, c, &AuditItemsRequest{HostTarget: target})
	case "get_host_hardware":
		_, err = f.svc.GetHostHardware.Do(ctx, c, &HostAuditRequest{HostTarget: target})
	case "list_host_hardware":
		_, err = f.svc.ListHostHardwareItems.Do(ctx, c, &AuditItemsRequest{HostTarget: target})
	case "refresh_host_hardware":
		_, err = f.svc.RefreshHostHardware.Do(ctx, c, &RefreshRequest{HostTarget: target})
	case "get_host_developer_tools":
		_, err = f.svc.GetHostDeveloperTools.Do(ctx, c, &HostAuditRequest{HostTarget: target})
	case "list_host_developer_tools":
		_, err = f.svc.ListHostDeveloperTools.Do(ctx, c, &AuditItemsRequest{HostTarget: target})
	case "refresh_host_developer_tools":
		_, err = f.svc.RefreshHostDeveloperTools.Do(ctx, c, &RefreshRequest{HostTarget: target})
	case "get_host_file_integrity":
		_, err = f.svc.GetHostFileIntegrity.Do(ctx, c, &HostAuditRequest{HostTarget: target})
	case "list_watched_files":
		_, err = f.svc.ListWatchedFiles.Do(ctx, c, &WatchedFilesRequest{HostTarget: target})
	case "list_file_changes":
		_, err = f.svc.ListFileChanges.Do(ctx, c, &FileChangesRequest{HostTarget: target})
	case "refresh_host_file_integrity":
		_, err = f.svc.RefreshHostFileIntegrity.Do(ctx, c, &RefreshRequest{HostTarget: target})
	case "list_file_groups":
		_, err = f.svc.ListFileGroups.Do(ctx, c, &FileGroupsRequest{Project: h.ProjectID})
	case "get_file_watch":
		_, err = f.svc.GetFileWatch.Do(ctx, c, &FileWatchRequest{Project: h.ProjectID})
	case "put_file_watch":
		_, err = f.svc.PutFileWatch.Do(ctx, c, &PutFileWatchRequest{FileWatchRequest: FileWatchRequest{Project: h.ProjectID}})
	case "get_host_git_repositories":
		_, err = f.svc.GetHostGitRepositories.Do(ctx, c, &HostAuditRequest{HostTarget: target})
	case "list_host_git_repositories":
		_, err = f.svc.ListHostGitRepositories.Do(ctx, c, &AuditItemsRequest{HostTarget: target})
	case "refresh_host_git_repositories":
		_, err = f.svc.RefreshHostGitRepositories.Do(ctx, c, &RefreshRequest{HostTarget: target})
	case "get_host_neighbours":
		_, err = f.svc.GetHostNeighbours.Do(ctx, c, &HostAuditRequest{HostTarget: target})
	case "list_host_neighbours":
		_, err = f.svc.ListHostNeighbours.Do(ctx, c, &AuditItemsRequest{HostTarget: target})
	case "refresh_host_neighbours":
		_, err = f.svc.RefreshHostNeighbours.Do(ctx, c, &RefreshRequest{HostTarget: target})
	case "list_network_machines":
		_, err = f.svc.ListNetworkMachines.Do(ctx, c, &NetworkMachinesRequest{Project: h.ProjectID})
	case "list_problems":
		_, err = f.svc.ListProblems.Do(ctx, c, &ProblemsRequest{Project: h.ProjectID})
	case "expect_problem":
		_, _ = f.db.ExecContext(ctx, `INSERT INTO host_problems (id, host_id, project_id, kind, item, problem, severity, severity_rank, name, title, first_seen_unix, seen_at_unix)
			VALUES ('p', ?, ?, 'hardware', 'disk md0', 'raid_degraded', 'high', 1, 'md0', '', 1, 1) ON CONFLICT DO NOTHING`, h.ID, h.ProjectID)
		_, err = f.svc.ExpectProblem.Do(ctx, c, &ExpectProblemRequest{Project: h.ProjectID, ProblemKey: ProblemKey{Kind: "hardware", Item: "disk md0", Problem: "raid_degraded"}})
	case "unexpect_problem":
		_, _ = f.db.ExecContext(ctx, `INSERT INTO expected_problems (project_id, kind, item, problem, severity_rank, marked_at_unix)
			VALUES (?, 'hardware', 'disk md0', 'raid_degraded', 1, 1) ON CONFLICT DO NOTHING`, h.ProjectID)
		_, err = f.svc.UnexpectProblem.Do(ctx, c, &UnexpectProblemRequest{Project: h.ProjectID, ProblemKey: ProblemKey{Kind: "hardware", Item: "disk md0", Problem: "raid_degraded"}})
	case "mark_network_machine":
		if _, err := f.db.NetworkMachines().Record(ctx, h.ProjectID, h.ID, []storage.SeenMachine{{MAC: "52:54:00:00:00:01", SeenUnix: 1}}); err != nil {
			return err
		}
		_, err = f.svc.MarkNetworkMachine.Do(ctx, c, &MarkNetworkMachineRequest{Project: h.ProjectID, MAC: "52:54:00:00:00:01"})
	case "refresh_host_credential_files":
		_, err = f.svc.RefreshHostCredentialFiles.Do(ctx, c, &RefreshRequest{HostTarget: target})
	case "get_host_network_security":
		_, err = f.svc.GetHostNetworkSecurity.Do(ctx, c, &HostAuditRequest{HostTarget: target})
	case "list_host_network_security":
		_, err = f.svc.ListHostNetworkSecurity.Do(ctx, c, &AuditItemsRequest{HostTarget: target})
	case "refresh_host_network_security":
		_, err = f.svc.RefreshHostNetworkSecurity.Do(ctx, c, &RefreshRequest{HostTarget: target})
	case "get_host_package_audit":
		_, err = f.svc.GetHostPackageAudit.Do(ctx, c, &HostAuditRequest{HostTarget: target})
	case "list_host_package_audit":
		_, err = f.svc.ListHostPackageAudit.Do(ctx, c, &AuditItemsRequest{HostTarget: target})
	case "refresh_host_package_audit":
		_, err = f.svc.RefreshHostPackageAudit.Do(ctx, c, &RefreshRequest{HostTarget: target})
	case "list_host_changes":
		_, err = f.svc.ListHostChanges.Do(ctx, c, &HostChangesRequest{HostTarget: target})
	case "list_inventory_changes":
		_, err = f.svc.ListInventoryChanges.Do(ctx, c, &ProjectChangesRequest{Project: h.ProjectID})
	case "compare_hosts":
		_, err = f.svc.CompareHosts.Do(ctx, c, &CompareHostsRequest{Project: h.ProjectID, Section: "environment", HostIDs: f.hostIDs(h.ProjectID)})
	case "export_host_comparison":
		_, err = f.svc.ExportHostComparison.Do(ctx, c, &CompareHostsRequest{Project: h.ProjectID, Section: "facts", HostIDs: f.hostIDs(h.ProjectID)})
	case "read_host_lists":
		_, err = f.svc.ReadHostLists.Do(ctx, c, &ReadHostListsRequest{Project: h.ProjectID, Section: "packages", HostIDs: []string{h.ID}})
	default:
		panic(name)
	}
	return err
}

func TestInventoryAuthorizationMatrix(t *testing.T) {
	f := newFixture(t)
	want := map[string][]string{
		"viewer": {
			"get_host_environment", "get_inventory_policy", "get_inventory_status", "search_environment", "export_environment",
			"get_host_environment_summary", "list_host_env_variables",
			"get_host_ssh_audit", "list_host_ssh_keys", "search_ssh_keys", "get_host_autostart", "list_host_autostart",
			"get_host_containers", "list_host_containers", "list_host_container_images",
			"get_host_credential_files", "list_host_credential_files",
			"get_host_network_security", "list_host_network_security",
			"get_host_package_audit", "list_host_package_audit",
			"get_host_hardware", "list_host_hardware",
			"get_host_developer_tools", "list_host_developer_tools",
			"get_host_git_repositories", "list_host_git_repositories",
			"get_host_file_integrity", "list_watched_files", "list_file_changes", "list_file_groups", "get_file_watch",
			"get_host_neighbours", "list_host_neighbours", "list_network_machines", "list_problems",
			"list_host_changes", "list_inventory_changes",
			"compare_hosts", "export_host_comparison",
		},
		"operator": {
			"get_host_environment", "get_inventory_policy", "get_inventory_status", "list_command_history", "refresh_host_environment",
			"refresh_command_history", "search_environment", "export_environment", "search_command_history", "export_command_history",
			"get_host_environment_summary", "list_host_env_variables",
			"get_host_ssh_audit", "list_host_ssh_keys", "search_ssh_keys", "refresh_host_ssh_audit",
			"list_auth_events", "get_auth_events_summary", "search_auth_events", "export_auth_events", "refresh_auth_events",
			"get_host_autostart", "list_host_autostart", "refresh_host_autostart",
			"get_host_containers", "list_host_containers", "list_host_container_images", "refresh_host_containers",
			"get_host_credential_files", "list_host_credential_files", "refresh_host_credential_files",
			"get_host_network_security", "list_host_network_security", "refresh_host_network_security",
			"get_host_package_audit", "list_host_package_audit", "refresh_host_package_audit",
			"get_host_hardware", "list_host_hardware", "refresh_host_hardware",
			"get_host_developer_tools", "list_host_developer_tools", "refresh_host_developer_tools",
			"get_host_git_repositories", "list_host_git_repositories", "refresh_host_git_repositories",
			"get_host_file_integrity", "list_watched_files", "list_file_changes", "list_file_groups", "get_file_watch",
			"refresh_host_file_integrity",
			"get_host_neighbours", "list_host_neighbours", "refresh_host_neighbours", "list_network_machines", "list_problems", "expect_problem", "unexpect_problem",
			"list_host_changes", "list_inventory_changes",
			"compare_hosts", "export_host_comparison", "read_host_lists",
		},
		"admin":        inventoryOps,
		"global-admin": inventoryOps,
		"non-member":   nil,
	}
	for role, allowedOps := range want {
		for _, op := range inventoryOps {
			err := f.callInventory(op, f.callers[role], f.dbA)
			if got, exp := allowed(err), slices.Contains(allowedOps, op); got != exp {
				t.Errorf("%s %s: allowed=%v want %v (err %v)", role, op, got, exp, err)
			}
			if !allowed(err) && KindOf(err) != apierror.CodeForbidden && KindOf(err) != apierror.CodeNotFound {
				t.Errorf("%s %s: denial kind %s (%v)", role, op, KindOf(err), err)
			}
		}
	}
	// A host of another project stays out of reach even for its
	// project's policy.
	if err := f.callInventory("get_host_environment", f.callers["admin"], f.dbB); allowed(err) {
		t.Error("project A admin read the environment of a host in B")
	}
}

func seedInventory(t *testing.T, f *fixture, h *storage.Host) {
	t.Helper()
	ctx := context.Background()
	payload := `{"collected_at_unix":5,"processes":[{"pid":7,"cmdline":["app","--token=abc"],"environment":{"API_TOKEN":"raw-secret","LANG":"C"}}],"files":[]}`
	if err := f.db.EnvSnapshots().Save(ctx, &storage.EnvSnapshot{
		HostID: h.ID, ProjectID: h.ProjectID, CollectedAtUnix: 5, UpdatedAtUnix: 6, Payload: []byte(payload),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.CommandHistory().UpsertEntries(ctx, h.ID, h.ProjectID, []*storage.CommandHistoryEntry{
		{SourcePath: "/root/.bash_history", EntryIndex: 0, Command: "export API_TOKEN=raw-secret"},
	}, 10); err != nil {
		t.Fatal(err)
	}
}

func envVars(t *testing.T, res *HostEnvironmentResult) map[string]string {
	t.Helper()
	var snap inventory.Snapshot
	if err := json.Unmarshal(res.Snapshot, &snap); err != nil {
		t.Fatalf("decode snapshot %s: %v", res.Snapshot, err)
	}
	return snap.Processes[0].Environment
}

func TestInventoryRedactionByRoleAndPolicy(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	seedInventory(t, f, f.dbA)
	get := func(role string) *HostEnvironmentResult {
		res, err := f.svc.GetHostEnvironment.Do(ctx, f.callers[role], &HostEnvironmentRequest{HostTarget: HostTarget{Host: f.dbA.ID}})
		if err != nil {
			t.Fatalf("%s: %v", role, err)
		}
		return res
	}

	// Default policy: the operator sees the stored payload verbatim,
	// the viewer sees names only.
	op := get("operator")
	if op.Redaction != inventory.RedactNone || op.PolicyMode != storage.InventoryModeFull || !strings.Contains(string(op.Snapshot), `"API_TOKEN":"raw-secret"`) {
		t.Fatalf("operator: %+v %s", op, op.Snapshot)
	}
	v := get("viewer")
	if vars := envVars(t, v); v.Redaction != inventory.RedactAll || vars["API_TOKEN"] != inventory.Mask || vars["LANG"] != inventory.Mask || v.MaskedValues != 2 {
		t.Fatalf("viewer: %+v %v", v, vars)
	}
	if strings.Contains(string(v.Snapshot), "raw-secret") {
		t.Fatal("viewer snapshot leaks a value")
	}

	// Masked policy on the project: secrets are masked for everyone,
	// other values stay readable to those allowed to see them.
	if _, err := f.svc.SetInventoryPolicy.Do(ctx, f.callers["admin"], &SetInventoryPolicyRequest{
		InventoryPolicyRequest: InventoryPolicyRequest{Project: "A"}, Mode: storage.InventoryModeMasked,
	}); err != nil {
		t.Fatal(err)
	}
	op = get("operator")
	vars := envVars(t, op)
	if op.Redaction != inventory.RedactPolicy || vars["API_TOKEN"] != inventory.Mask || vars["LANG"] != "C" {
		t.Fatalf("operator under masked policy: %+v %v", op, vars)
	}
	if strings.Contains(string(op.Snapshot), "raw-secret") || strings.Contains(string(op.Snapshot), "--token=abc") {
		t.Fatalf("masked snapshot leaks: %s", op.Snapshot)
	}
	hist, err := f.svc.ListCommandHistory.Do(ctx, f.callers["operator"], &CommandHistoryRequest{HostTarget: HostTarget{Host: f.dbA.ID}})
	if err != nil {
		t.Fatal(err)
	}
	if hist.Redaction != inventory.RedactPolicy || hist.Entries[0].Command != "export API_TOKEN="+inventory.Mask {
		t.Fatalf("history under masked policy: %+v", hist)
	}

	// A host override back to full wins over the project's policy.
	if _, err := f.svc.SetInventoryPolicy.Do(ctx, f.callers["admin"], &SetInventoryPolicyRequest{
		InventoryPolicyRequest: InventoryPolicyRequest{Project: "A", HostID: f.dbA.ID}, Mode: storage.InventoryModeFull,
	}); err != nil {
		t.Fatal(err)
	}
	if op = get("operator"); op.Redaction != inventory.RedactNone {
		t.Fatalf("host override ignored: %+v", op)
	}
	pv, err := f.svc.GetInventoryPolicy.Do(ctx, f.callers["viewer"], &InventoryPolicyRequest{Project: "A", HostID: f.dbA.ID})
	if err != nil || pv.Inherited || pv.Mode != storage.InventoryModeFull {
		t.Fatalf("host policy view = %+v, %v", pv, err)
	}
	// Inherit drops the override.
	if pv, err = f.svc.SetInventoryPolicy.Do(ctx, f.callers["admin"], &SetInventoryPolicyRequest{
		InventoryPolicyRequest: InventoryPolicyRequest{Project: "A", HostID: f.dbA.ID}, Inherit: true,
	}); err != nil || !pv.Inherited || pv.Mode != storage.InventoryModeMasked {
		t.Fatalf("inherit = %+v, %v", pv, err)
	}
}

func TestInventoryPolicyValidation(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	for _, req := range []*SetInventoryPolicyRequest{
		{InventoryPolicyRequest: InventoryPolicyRequest{Project: "A"}, Mode: "open"},
		{InventoryPolicyRequest: InventoryPolicyRequest{Project: "A"}, Mode: storage.InventoryModeMasked, RedactPatterns: []string{"[bad"}},
	} {
		if _, err := f.svc.SetInventoryPolicy.Do(ctx, f.callers["admin"], req); KindOf(err) != apierror.CodeInvalidArgument {
			t.Errorf("%+v: %v, want invalid argument", req, err)
		}
	}
}

func TestInventoryRefreshRespectsPolicyAndAgent(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	svc := New(Deps{DB: f.db, Links: core.NewAgentLinkService()})
	op := f.callers["operator"]
	target := &RefreshRequest{HostTarget: HostTarget{Host: f.dbA.ID}}
	// No agent connected.
	if _, err := svc.RefreshHostEnvironment.Do(ctx, op, target); KindOf(err) != apierror.CodeOffline {
		t.Fatalf("offline refresh: %v", err)
	}
	if err := f.db.InventoryPolicies().Put(ctx, &storage.InventoryPolicy{ProjectID: "A", Mode: storage.InventoryModeDisabled, UpdatedAtUnix: 1}); err != nil {
		t.Fatal(err)
	}
	for name, do := range map[string]func() error{
		"env":         func() error { _, err := svc.RefreshHostEnvironment.Do(ctx, op, target); return err },
		"history":     func() error { _, err := svc.RefreshCommandHistory.Do(ctx, op, target); return err },
		"ssh":         func() error { _, err := svc.RefreshHostSSHAudit.Do(ctx, op, target); return err },
		"logins":      func() error { _, err := svc.RefreshAuthEvents.Do(ctx, op, target); return err },
		"autostart":   func() error { _, err := svc.RefreshHostAutostart.Do(ctx, op, target); return err },
		"containers":  func() error { _, err := svc.RefreshHostContainers.Do(ctx, op, target); return err },
		"hardware":    func() error { _, err := svc.RefreshHostHardware.Do(ctx, op, target); return err },
		"devtools":    func() error { _, err := svc.RefreshHostDeveloperTools.Do(ctx, op, target); return err },
		"git":         func() error { _, err := svc.RefreshHostGitRepositories.Do(ctx, op, target); return err },
		"credentials": func() error { _, err := svc.RefreshHostCredentialFiles.Do(ctx, op, target); return err },
		"network":     func() error { _, err := svc.RefreshHostNetworkSecurity.Do(ctx, op, target); return err },
		"packages":    func() error { _, err := svc.RefreshHostPackageAudit.Do(ctx, op, target); return err },
	} {
		if err := do(); KindOf(err) != apierror.CodeConflict || !strings.Contains(err.Error(), "disabled by policy") {
			t.Errorf("%s refresh under disabled policy: %v", name, err)
		}
	}
}

func TestInventoryAuditRows(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	seedInventory(t, f, f.dbA)
	prev := activity.GetRecorder()
	rec := activity.New(f.db)
	activity.SetRecorder(rec)
	t.Cleanup(func() { activity.SetRecorder(prev) })

	rest := func(role string) *Caller {
		c := *f.callers[role]
		c.Origin = OriginREST
		return &c
	}
	// As the REST routes address hosts: project and host id.
	target := HostTarget{Project: "A", HostID: f.dbA.ID}
	_, _ = f.svc.GetHostEnvironment.Do(ctx, rest("operator"), &HostEnvironmentRequest{HostTarget: target})
	_, _ = f.svc.ListCommandHistory.Do(ctx, rest("viewer"), &CommandHistoryRequest{HostTarget: target})
	_, _ = f.svc.RefreshHostEnvironment.Do(ctx, rest("viewer"), &RefreshRequest{HostTarget: target})
	_, _ = f.svc.SetInventoryPolicy.Do(ctx, rest("admin"), &SetInventoryPolicyRequest{
		InventoryPolicyRequest: InventoryPolicyRequest{Project: "A"}, Mode: storage.InventoryModeMasked,
	})
	rec.Close()
	// A REST denial names the missing permission.
	_, err := f.svc.ListCommandHistory.Do(ctx, rest("viewer"), &CommandHistoryRequest{HostTarget: target})
	if KindOf(err) != apierror.CodeForbidden || authz.PermissionOf(err) != authz.InventoryHistory {
		t.Fatalf("viewer history denial: %v (permission %q)", err, authz.PermissionOf(err))
	}

	rows, err := f.db.QueryContext(ctx, `SELECT action, outcome, actor_user, COALESCE(project_id, '') FROM activities ORDER BY action`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var action, outcome, actor, project string
		if err := rows.Scan(&action, &outcome, &actor, &project); err != nil {
			t.Fatal(err)
		}
		got = append(got, strings.Join([]string{action, outcome, actor, project}, " "))
	}
	want := []string{
		"inventory.env.refresh denied u-a-viewer A",
		"inventory.env.view success u-a-operator A",
		"inventory.history.view denied u-a-viewer A",
		"inventory.policy.update success u-a-admin A",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("audit rows:\n got  %v\n want %v", got, want)
	}
}

func TestInventoryStatusAndCollectSwitches(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	admin := f.callers["admin"]
	target := HostTarget{Host: f.dbA.ID}

	res, err := f.svc.GetInventoryStatus.Do(ctx, f.callers["viewer"], &InventoryStatusRequest{HostTarget: target})
	if err != nil {
		t.Fatal(err)
	}
	if res.ScheduleIntervalSeconds != 86400 || len(res.Kinds) != len(inventory.Kinds) || res.PolicyMode != storage.InventoryModeFull {
		t.Fatalf("status = %+v", res)
	}
	for _, k := range res.Kinds {
		if on := !storage.OptIn(k.Kind); k.AutoCollect != on || k.LastAttemptUnix != 0 || (k.NextRunUnix != 0) != (on && k.Kind != storage.InventoryKindBackups && k.Kind != storage.InventoryKindVulnerabilities) {
			t.Fatalf("fresh kind = %+v", k)
		}
	}

	if err := f.db.InventoryStatuses().Record(ctx, f.dbA.ID, "A", storage.InventoryKindEnv,
		storage.InventoryTriggerSchedule, 1000, "plugin_not_installed", nil); err != nil {
		t.Fatal(err)
	}
	off := false
	pv, err := f.svc.SetInventoryPolicy.Do(ctx, admin, &SetInventoryPolicyRequest{
		InventoryPolicyRequest: InventoryPolicyRequest{Project: "A"},
		Mode:                   storage.InventoryModeFull, CollectHistory: &off,
	})
	if err != nil || !pv.CollectEnv || pv.CollectHistory ||
		!pv.Collect[storage.InventoryKindEnv] || pv.Collect[storage.InventoryKindHistory] {
		t.Fatalf("set switches = %+v, %v", pv, err)
	}
	// The per-kind map wins over the older field; unknown kinds are
	// refused.
	on := true
	pv, err = f.svc.SetInventoryPolicy.Do(ctx, admin, &SetInventoryPolicyRequest{
		InventoryPolicyRequest: InventoryPolicyRequest{Project: "A"}, Mode: storage.InventoryModeFull,
		Collect: map[string]bool{storage.InventoryKindEnv: false}, CollectEnv: &on, CollectHistory: &off,
	})
	if err != nil || pv.Collect[storage.InventoryKindEnv] || pv.CollectHistory {
		t.Fatalf("set by kind = %+v, %v", pv, err)
	}
	if _, err := f.svc.SetInventoryPolicy.Do(ctx, admin, &SetInventoryPolicyRequest{
		InventoryPolicyRequest: InventoryPolicyRequest{Project: "A"}, Mode: storage.InventoryModeFull,
		Collect: map[string]bool{"bogus": true},
	}); KindOf(err) != apierror.CodeInvalidArgument {
		t.Fatalf("unknown kind: %v", err)
	}
	if _, err := f.svc.SetInventoryPolicy.Do(ctx, admin, &SetInventoryPolicyRequest{
		InventoryPolicyRequest: InventoryPolicyRequest{Project: "A"}, Mode: storage.InventoryModeFull, CollectHistory: &off,
	}); err != nil {
		t.Fatal(err)
	}
	res, err = f.svc.GetInventoryStatus.Do(ctx, admin, &InventoryStatusRequest{HostTarget: target})
	if err != nil {
		t.Fatal(err)
	}
	env, hist := res.Kinds[0], res.Kinds[1]
	if env.Kind != storage.InventoryKindEnv || env.LastError != "plugin_not_installed" || env.ConsecutiveFailures != 1 || env.NextRunUnix == 0 {
		t.Fatalf("env = %+v", env)
	}
	for _, k := range res.Kinds {
		want := int64(86400)
		if slices.Contains([]string{storage.InventoryKindSSHAudit, storage.InventoryKindAuthEvents, storage.InventoryKindNetworkSecurity, storage.InventoryKindFileIntegrity, storage.InventoryKindHardware}, k.Kind) {
			want = 3600
		}
		if k.Kind == storage.InventoryKindServices {
			want = 300
		}
		if k.Kind == storage.InventoryKindBackups || k.Kind == storage.InventoryKindVulnerabilities {
			want = 0 // no check applies, turned off
		}
		if k.IntervalSeconds != want {
			t.Errorf("%s is collected every %d s, want %d", k.Kind, k.IntervalSeconds, want)
		}
	}
	if hist.AutoCollect || hist.NextRunUnix != 0 {
		t.Fatalf("history switched off = %+v", hist)
	}
	// What the last successful history collection could not read
	// (#512) is part of its status.
	warn := []string{"/var/lib/postgresql (user postgres): permission denied, history not collected"}
	if err := f.db.InventoryStatuses().Record(ctx, f.dbA.ID, "A", storage.InventoryKindHistory,
		storage.InventoryTriggerManual, 1000, "", warn); err != nil {
		t.Fatal(err)
	}
	res, _ = f.svc.GetInventoryStatus.Do(ctx, admin, &InventoryStatusRequest{HostTarget: target})
	if got := res.Kinds[1].Warnings; len(got) != 1 || got[0] != warn[0] || res.Kinds[0].Warnings != nil {
		t.Fatalf("warnings = env %q, history %q", res.Kinds[0].Warnings, got)
	}
	// Scheduling off: nothing has a next run.
	if err := f.db.AdminSettings().Upsert(ctx, "inventory.schedule_interval_hours", "0", "u-a-admin", time.Now()); err != nil {
		t.Fatal(err)
	}
	res, _ = f.svc.GetInventoryStatus.Do(ctx, admin, &InventoryStatusRequest{HostTarget: target})
	if res.ScheduleIntervalSeconds != 0 {
		t.Fatalf("scheduling off = %+v", res)
	}
	for _, k := range res.Kinds {
		if k.NextRunUnix != 0 || k.IntervalSeconds != 0 {
			t.Fatalf("scheduling off, %s = %+v", k.Kind, k)
		}
	}
}

func TestInventoryHeldBackCollector(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	if _, err := f.db.PluginInstallBlocks().Record(ctx, storage.PluginInstallBlock{
		AgentID: f.dbA.AgentID, PluginID: inventory.HistoryPluginID, Version: "1.0.0",
		Reason: "needs agent upgrade: missing host_fs_listdir_page", Missing: []string{"host_fs_listdir_page"},
		Source: storage.BlockSourceReconcile,
	}, time.Now()); err != nil {
		t.Fatal(err)
	}
	res, err := f.svc.GetInventoryStatus.Do(ctx, f.callers["viewer"], &InventoryStatusRequest{HostTarget: HostTarget{Host: f.dbA.ID}})
	if err != nil {
		t.Fatal(err)
	}
	env, hist := res.Kinds[0], res.Kinds[1]
	if env.HeldBack != nil || env.PluginID != inventory.EnvPluginID {
		t.Fatalf("env = %+v", env)
	}
	if hist.HeldBack == nil || !hist.HeldBack.NeedsAgentUpgrade || hist.HeldBack.Version != "1.0.0" ||
		hist.NextRunUnix != 0 || hist.PluginID != inventory.HistoryPluginID {
		t.Fatalf("history = %+v (held %+v)", hist, hist.HeldBack)
	}
	// A refresh that finds the collector missing says why.
	c := &Call{Host: f.dbA}
	err = f.svc.collectFailure(ctx, c, storage.InventoryKindHistory, errors.New("plugin_not_installed: "+inventory.HistoryPluginID))
	if KindOf(err) != apierror.CodeNeedsAgentUpgrade || !strings.Contains(err.Error(), "needs agent upgrade") || !strings.Contains(err.Error(), "upgrade the agent") {
		t.Fatalf("held back refresh error = %v", err)
	}
	err = f.svc.collectFailure(ctx, c, storage.InventoryKindEnv, errors.New("plugin_not_installed: "+inventory.EnvPluginID))
	if KindOf(err) != apierror.CodeConflict || strings.Contains(err.Error(), "upgrade") {
		t.Fatalf("plain missing plugin error = %v", err)
	}
}
