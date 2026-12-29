package access

import "testing"

// toolRules is routeRules for the MCP tools.
const toolRules = `
signed in
	list_projects
hosts:read
	get_alert
	get_host
	get_host_annotations
	host_metrics
	list_alert_rules
	list_alerts
	list_host_timeline
	list_hosts
	list_inspection_results
	list_inspection_runs
	list_inspections
	list_processes
activity:read
	list_host_work
hosts:exec
	exec
files:read
	fs_list
	fs_read
	get_host_disk_space
plugins:read
	list_plugins
	plugin_updates
inventory:read
	compare_hosts
	get_host_autostart
	get_host_containers
	get_host_credential_files
	get_host_developer_tools
	get_host_environment_summary
	get_host_file_integrity
	get_host_git_repositories
	get_host_neighbours
	get_host_hardware
	get_host_backups
	get_host_services
	get_host_network_security
	get_host_package_audit
	get_host_ssh_audit
	get_inventory_status
	list_file_changes
	list_host_autostart
	list_host_container_images
	list_host_containers
	list_host_credential_files
	list_host_developer_tools
	list_host_env_variables
	list_host_changes
	list_host_git_repositories
	list_host_neighbours
	list_network_machines
	list_problems
	list_vulnerabilities
	list_vulnerability_hosts
	list_inventory_changes
	list_host_hardware
	list_backup_check_hosts
	list_backup_checks
	list_host_backups
	list_host_services
	list_host_network_security
	list_host_package_audit
	list_host_ssh_keys
	search_environment
	search_ssh_keys
inventory:history
	get_auth_events_summary
	list_auth_events
	list_command_history
	search_auth_events
	search_command_history
inventory:refresh
	refresh_auth_events
	refresh_command_history
	refresh_host_autostart
	refresh_host_containers
	refresh_host_credential_files
	refresh_host_developer_tools
	refresh_host_environment
	refresh_host_file_integrity
	refresh_host_git_repositories
	refresh_host_neighbours
	refresh_host_hardware
	refresh_host_backups
	refresh_host_services
	refresh_host_vulnerabilities
	refresh_host_network_security
	refresh_host_package_audit
	refresh_host_ssh_audit
rpc:invoke
	list_host_listeners
	read_host_lists
`

func parseRules(t *testing.T, rules string) map[string]string {
	t.Helper()
	out, err := parse(rules)
	must(t, err)
	return out
}

// routeBodies are the bodies of routes that refuse {} before they look at
// the caller.
var routeBodies = map[string]string{
	"POST /api/v1/account/confirm":                                                   `{"account_password":"` + accountPassword + `"}`,
	"POST /api/v1/admin/backup/file/link":                                            `{"account_password":"` + accountPassword + `"}`,
	"POST /api/v1/projects/:pid/agents/:agent_id/plugins/:plugin_id/upgrade":         `{"version":"1.0.0"}`,
	"POST /api/v1/projects/:pid/agents/:agent_id/plugins/:plugin_id/upgrade_preview": `{"version":"1.0.0"}`,
	"POST /api/v1/projects/:pid/agents/bulk/install_plugin":                          `{"source":"marketplace","plugin_id":"p","version":"1.0.0","agent_ids":["agent-here"]}`,
	"POST /api/v1/projects/:pid/agents/bulk/upgrade_plugin":                          `{"plugin_id":"p","version":"1.0.0","agent_ids":["agent-here"]}`,
	"POST /api/v1/projects/:pid/package_updates/install":                             `{"check_id":"c"}`,
	"PATCH /api/v1/projects/:pid/scripts/:id":                                        `{"revision":1,"name":"x"}`,
	"POST /api/v1/projects/:pid/tunnels":                                             `{"host":"host-here","mode":"ports"}`,
}
