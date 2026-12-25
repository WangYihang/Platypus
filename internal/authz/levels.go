package authz

import "slices"

// Level is what the form for a role or a token offers for one kind of
// thing: nothing, View, or View and Change.
type Level struct {
	Kind   string
	View   []Action
	Change []Action
}

// Levels are the rows of that form. A new permission goes into one of them,
// into OneByOne if it needs a decision of its own, or into serverActions.
var Levels = []Level{
	{"projects", []Action{ProjectsRead}, []Action{ProjectsSettings}},
	{"hosts", []Action{HostsRead}, []Action{HostsAnnotate, HostsEnroll, HostsManage, HostsUpgrade}},
	{"files", []Action{FilesRead}, []Action{FilesWrite, FilesDelete}},
	{"inventory", []Action{InventoryRead}, []Action{InventoryRefresh, InventoryAccept, InventoryPolicy}},
	{"alerts", nil, []Action{AlertsAck, AlertsManage, HostsScan}},
	{"plugins", []Action{PluginsRead, HostsLogs}, []Action{PluginsManage}},
	{"recordings", []Action{RecordingsRead}, []Action{RecordingsManage}},
	{"activity", []Action{ActivityRead, ActivityExport}, nil},
}

// OneByOne are the permissions that no level gives: they run something,
// open a way in, or show secrets.
var OneByOne = []Action{HostsExec, RPCInvoke, DesktopsOpen, TunnelsOpen, InventorySecrets, InventoryHistory, RecordingsReadInput, ProjectsSecrets, ProjectsPKI}

// Unused permissions are still in the database and in older roles, but
// nothing asks for them.
var Unused = []Action{"enrollment:issue", "enrollment:revoke"}

// serverActions are the server permissions: the global role must hold
// them, whatever the project.
var serverActions = []Action{ProjectsCreate, ProjectsDelete, AdminUsers, AdminRoles, AdminSettings}

// ServerPermissions are the permissions that only a global role gives.
func ServerPermissions() []Action { return slices.Clone(serverActions) }

// knownPermissions keeps the notes of what tokens use free of other names: a
// request can grant any text, and one that the database cannot store would
// keep all notes from being written.
var knownPermissions = func() map[string]bool {
	known := map[string]bool{}
	for _, perm := range Permissions() {
		known[perm] = true
	}
	return known
}()

// Permissions are the slugs of all permissions, sorted.
func Permissions() []string {
	var out []string
	add := func(list []Action) {
		for _, a := range list {
			out = append(out, string(a))
		}
	}
	for _, l := range Levels {
		add(l.View)
		add(l.Change)
	}
	add(OneByOne)
	add(serverActions)
	add(Unused)
	slices.Sort(out)
	return out
}
