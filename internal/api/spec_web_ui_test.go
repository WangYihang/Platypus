package api

import (
	"testing"

	"github.com/WangYihang/Platypus/internal/mcpserver"
	"github.com/WangYihang/Platypus/internal/operations"
)

// webUIOnly are the operations with the mark x-web-ui, and what they are for.
// The API guide promises nothing about them (What stays stable). To add one
// here takes back a promise: after v2.0.0 that is only for new operations.
var webUIOnly = map[string]string{
	"auth_info":               "signing in with a browser",
	"change_password":         "signing in with a browser",
	"passkey_sign_in_options": "passkeys belong to a browser",
	"passkey_sign_in":         "passkeys belong to a browser",
	"list_passkeys":           "passkeys belong to a browser",
	"new_passkey":             "passkeys belong to a browser",
	"add_passkey":             "passkeys belong to a browser",
	"rename_passkey":          "passkeys belong to a browser",
	"remove_passkey":          "passkeys belong to a browser",
	"passkey_confirm_options": "passkeys belong to a browser",
	"list_auth_sessions":      "signing in with a browser",
	"revoke_auth_session":     "signing in with a browser",
	"issue_ws_ticket":         "signing in with a browser",
	"issue_cli_code":          "the page that signs a command line in",
	"issue_terminal_code":     "the same page",
	"get_mcp_setup":           "the page that connects an AI client",

	"host_filters":              "filters of a page",
	"host_places":               "the map of the hosts",
	"host_summary":              "figures of a page",
	"count_pending_hosts":       "figures of a page",
	"alerts_summary":            "figures of a page",
	"security_findings_summary": "figures of a page",
	"upgrade_summary":           "figures of a page",
	"session_stats":             "figures of a page",
	"link_traffic":              "figures of a page",
	"get_backup_job":            "a backup, which asks for the password of the account",
	"start_backup":              "a backup, which asks for the password of the account",
	"delete_backup":             "a backup, which asks for the password of the account",
	"link_backup":               "a backup, which asks for the password of the account",
	"start_restore":             "a backup on a new server, where nobody can sign in",
	"get_restore":               "a backup on a new server, where nobody can sign in",
	"upload_restore_part":       "a backup on a new server, where nobody can sign in",
	"unlock_restore":            "a backup on a new server, where nobody can sign in",
	"confirm_restore":           "a backup on a new server, where nobody can sign in",
	"cancel_restore":            "a backup on a new server, where nobody can sign in",
	"open_backup_download":      "a backup, which asks for the password of the account",
	"lookup_ip":                 "a hint beside an address",

	"fs_preview_token":         "previews of files",
	"recording_download_url":   "the player of recordings",
	"preview_alert_rule":       "preview in a dialog",
	"preview_backup_check":     "preview in a dialog",
	"get_host_report_contents": "preview in a dialog",

	"list_enrollment_presets":  "saved choices of a dialog",
	"create_enrollment_preset": "saved choices of a dialog",
	"seed_enrollment_presets":  "saved choices of a dialog",
	"get_enrollment_preset":    "saved choices of a dialog",
	"update_enrollment_preset": "saved choices of a dialog",
	"delete_enrollment_preset": "saved choices of a dialog",
}

// TestSpec_WebUIOnly: exactly the operations in webUIOnly have the mark, and
// none of them is offered to programs as an MCP tool.
func TestSpec_WebUIOnly(t *testing.T) {
	marked := map[string]bool{}
	for route, op := range specOperations(t) {
		if op.WebUI {
			marked[op.ID] = true
		}
		if _, listed := webUIOnly[op.ID]; listed != op.WebUI {
			t.Errorf("%s (%s): mark %v, in webUIOnly %v", op.ID, route, op.WebUI, listed)
		}
	}
	for id := range webUIOnly {
		if !marked[id] {
			t.Errorf("webUIOnly has %s, which has no mark in docs/swagger.json", id)
		}
	}
	for _, tool := range mcpserver.Tools(operations.New(operations.Deps{})) {
		if marked[tool.Spec.Name] {
			t.Errorf("%s is an MCP tool: programs use it, so it cannot have the mark", tool.Spec.Name)
		}
	}
}
