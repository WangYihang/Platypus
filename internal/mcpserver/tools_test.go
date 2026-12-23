package mcpserver

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/storage"
)

func testOps(t *testing.T) *operations.Service {
	t.Helper()
	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return operations.New(operations.Deps{DB: db})
}

// TestToolTable checks the invariants of the tool table: every tool
// writes an activity row, every tool with side effects is behind a
// flag, and no fan-out operation is exposed.
func TestToolTable(t *testing.T) {
	seen := map[string]bool{}
	for _, tl := range Tools(testOps(t)) {
		name := tl.Spec.Name
		if seen[name] {
			t.Errorf("%s listed twice", name)
		}
		seen[name] = true
		if tl.Spec.Audit == nil {
			t.Errorf("%s has no AuditSpec: MCP calls must be recorded", name)
		}
		if tl.Spec.SideEffect != operations.ReadOnly && (tl.Gate == "" || tl.Enabled == nil) {
			t.Errorf("%s has side effects but no gate", name)
		}
		if strings.HasPrefix(name, "bulk_") {
			t.Errorf("fan-out operation %s exposed", name)
		}
		if tl.Description == "" {
			t.Errorf("%s has no description", name)
		}
		// Hosts and users write into nearly every answer.
		if name != "list_projects" && !strings.Contains(tl.Description, "untrusted data") {
			t.Errorf("%s does not say that what it returns is untrusted data", name)
		}
	}
	for _, want := range []string{
		"get_inventory_status", "get_host_environment_summary", "list_host_env_variables", "search_environment",
		"list_command_history", "search_command_history", "get_host_annotations",
		"refresh_host_environment", "refresh_command_history",
		"get_host_ssh_audit", "list_host_ssh_keys", "search_ssh_keys", "refresh_host_ssh_audit",
		"get_host_autostart", "list_host_autostart", "refresh_host_autostart",
		"get_host_containers", "list_host_containers", "list_host_container_images", "refresh_host_containers",
		"get_host_credential_files", "list_host_credential_files", "refresh_host_credential_files",
		"get_host_network_security", "list_host_network_security", "refresh_host_network_security",
		"get_host_package_audit", "list_host_package_audit", "refresh_host_package_audit",
		"get_host_hardware", "list_host_hardware", "refresh_host_hardware",
		"get_host_services", "list_host_services", "refresh_host_services",
		"get_host_backups", "list_host_backups", "refresh_host_backups", "list_backup_checks", "list_backup_check_hosts",
		"get_host_developer_tools", "list_host_developer_tools", "refresh_host_developer_tools",
		"get_host_git_repositories", "list_host_git_repositories", "refresh_host_git_repositories",
		"get_host_file_integrity", "list_file_changes", "refresh_host_file_integrity",
		"get_host_neighbours", "list_host_neighbours", "refresh_host_neighbours", "list_network_machines", "list_problems", "list_vulnerabilities", "list_vulnerability_hosts", "refresh_host_vulnerabilities",
		"compare_hosts", "read_host_lists",
		"list_auth_events", "get_auth_events_summary", "search_auth_events", "refresh_auth_events",
		"list_plugins", "plugin_updates", "host_metrics", "get_host_disk_space",
		"list_alerts", "get_alert", "list_alert_rules",
		"list_inspections", "list_inspection_runs", "list_inspection_results",
	} {
		if !seen[want] {
			t.Errorf("tool %s missing", want)
		}
	}
	for _, never := range []string{
		"search_host_disk_space", "get_host_environment", "export_environment", "export_command_history", "set_host_note", "set_host_tag", "mark_network_machine", "expect_problem", "unexpect_problem", "bulk_tag_hosts", "set_inventory_policy",
		"install_plugin", "upgrade_plugin", "uninstall_plugin", "enable_plugin", "plugin_upgrade_preview",
		"list_plugin_publishers", "trust_plugin_publisher", "untrust_plugin_publisher",
		"acknowledge_alerts", "update_alert_rule", "create_alert_rule", "delete_alert_rule", "preview_alert_rule",
		"list_alert_channels", "create_alert_channel", "update_alert_channel", "delete_alert_channel", "test_alert_channel", "retry_alert_delivery",
		"create_inspection", "update_inspection", "delete_inspection", "run_inspection", "export_inspection_results",
		"open_tunnel", "connect_tunnel", "list_tunnels", "end_tunnel", "get_tunnel_policy", "set_tunnel_policy",
	} {
		if seen[never] {
			t.Errorf("tool %s must not be exposed", never)
		}
	}
}

// Stored bulk tasks (#533) stay out of reach of AI agents: neither
// starting one nor reading its output, cancelling or retrying it is a
// tool, whatever the server's flags allow.
func TestBulkTasksNotExposed(t *testing.T) {
	never := map[string]bool{}
	for _, spec := range testOps(t).Specs() {
		if spec.Name == "bulk_exec" || strings.HasPrefix(spec.Name, "bulk_task_") {
			never[spec.Name] = true
		}
	}
	if len(never) != 7 {
		t.Fatalf("bulk task operations = %v, want 7", never)
	}
	for _, tl := range Tools(testOps(t)) {
		if never[tl.Spec.Name] || strings.Contains(tl.Description, "bulk task") {
			t.Errorf("bulk task operation %s exposed", tl.Spec.Name)
		}
	}
	for name := range listTools(t, Options{AllowExec: true, AllowActions: true, AllowSecretValues: true}) {
		if never[name] {
			t.Errorf("tool %s served", name)
		}
	}
}

func listTools(t *testing.T, opts Options) map[string]*mcp.Tool {
	t.Helper()
	ctx := context.Background()
	server := NewServer(testOps(t), opts)
	st, ct := mcp.NewInMemoryTransports()
	ss, err := server.Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ss.Close() })
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "t", Version: "1"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	res, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]*mcp.Tool{}
	for _, tl := range res.Tools {
		out[tl.Name] = tl
	}
	return out
}

func TestActionsGate(t *testing.T) {
	refresh := []string{"refresh_host_environment", "refresh_command_history", "refresh_host_ssh_audit", "refresh_auth_events", "refresh_host_autostart", "refresh_host_containers", "refresh_host_credential_files", "refresh_host_network_security", "refresh_host_package_audit", "refresh_host_hardware", "refresh_host_developer_tools", "refresh_host_git_repositories", "refresh_host_file_integrity", "refresh_host_neighbours", "read_host_lists"}
	off := listTools(t, Options{})
	for _, name := range refresh {
		if off[name] != nil {
			t.Errorf("%s offered without --mcp-allow-actions", name)
		}
	}
	if off["get_host_environment_summary"] == nil || !off["get_host_environment_summary"].Annotations.ReadOnlyHint {
		t.Fatalf("read-only inventory tool missing: %v", off["get_host_environment_summary"])
	}
	// The plugin tools are read-only and need no flag (#475).
	for _, name := range []string{"list_plugins", "plugin_updates", "get_host_ssh_audit", "list_host_ssh_keys", "search_ssh_keys", "list_auth_events", "search_auth_events", "list_host_autostart", "list_host_containers", "list_host_container_images", "list_host_credential_files", "list_host_network_security", "list_host_package_audit", "list_host_hardware", "list_host_developer_tools", "list_host_git_repositories", "list_file_changes", "list_host_neighbours", "list_network_machines", "list_problems", "list_vulnerabilities", "list_vulnerability_hosts", "compare_hosts"} {
		if tl := off[name]; tl == nil || !tl.Annotations.ReadOnlyHint || !strings.Contains(schemaKeys(tl.InputSchema), `"cursor"`) {
			t.Errorf("%s: %+v, want a read-only paged tool", name, tl)
		}
	}
	if s := schemaKeys(off["plugin_updates"].OutputSchema); !strings.Contains(s, `"next_cursor"`) {
		t.Errorf("plugin_updates output schema: %s", s)
	}
	on := listTools(t, Options{AllowActions: true})
	for _, name := range refresh {
		tl := on[name]
		if tl == nil {
			t.Fatalf("%s missing with --mcp-allow-actions", name)
		}
		if tl.Annotations.ReadOnlyHint || tl.Annotations.DestructiveHint == nil || *tl.Annotations.DestructiveHint {
			t.Errorf("%s annotations = %+v, want additive (not read-only, not destructive)", name, tl.Annotations)
		}
	}
	if on["exec"] != nil {
		t.Error("--mcp-allow-actions offered exec")
	}
	// refresh_host_environment answers with the summary, not the
	// snapshot.
	if props := on["refresh_host_environment"].OutputSchema; props == nil || !strings.Contains(schemaKeys(props), "processes_truncated") || strings.Contains(schemaKeys(props), `"snapshot"`) {
		t.Fatalf("refresh_host_environment output schema: %v", schemaKeys(props))
	}
}

func schemaKeys(s any) string {
	if s == nil {
		return ""
	}
	var b strings.Builder
	if m, ok := s.(map[string]any); ok {
		if props, ok := m["properties"].(map[string]any); ok {
			for k := range props {
				b.WriteString(`"` + k + `" `)
			}
		}
	}
	return b.String()
}

func TestSecretValuesFlag(t *testing.T) {
	base := &operations.Caller{Principal: authz.Principal{UserID: "u1"}, Origin: operations.OriginREST}
	req := &mcp.CallToolRequest{Extra: &mcp.RequestExtra{TokenInfo: &auth.TokenInfo{Extra: map[string]any{callerExtra: base}}}}
	if c := callerOf(req, Options{}); c.Origin != operations.OriginMCP || !c.MaskInventoryValues {
		t.Fatalf("default caller = %+v, want MCP origin with values masked", c)
	}
	if c := callerOf(req, Options{AllowSecretValues: true}); c.MaskInventoryValues {
		t.Fatal("--mcp-allow-secret-values still masks values")
	}
	if base.MaskInventoryValues || base.Origin != operations.OriginREST {
		t.Fatal("callerOf changed the authenticated caller")
	}
}
