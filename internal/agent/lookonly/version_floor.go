package lookonly

import "golang.org/x/mod/semver"

// A look-only host runs a plugin only at or above the version whose commands
// were audited for the command table (command_table_data.go). An older copy
// might issue arguments the table does not expect — breaking its reads — or,
// worse, arguments that do more than read. So each allowed plugin has a version
// floor here, and a call to, or an install of, a plugin below its floor is
// refused on a look-only host, naming the version.
//
// Every plugin in allowedPluginMethods (gate.go) MUST have an entry: adding a
// plugin to the allowlist is a deliberate decision about which version was
// audited, and TestVersionFloor_CoversAllowed fails until the floor is set.
// The embedded system plugins are at 1.0.0, the version this table was audited
// against; raise a floor when a later version changes what a method runs.
var versionFloors = map[string]string{
	"com.platypus.sys-autostart-linux":        "1.0.0",
	"com.platypus.sys-config-audit":           "1.0.0",
	"com.platypus.sys-containers-linux":       "1.0.0",
	"com.platypus.sys-credential-files-linux": "1.0.0",
	"com.platypus.sys-cron-linux":             "1.0.0",
	"com.platypus.sys-databases-linux":        "1.0.0",
	"com.platypus.sys-devtools-linux":         "1.0.0",
	"com.platypus.sys-disk-darwin":            "1.0.0",
	"com.platypus.sys-disk-linux":             "1.0.0",
	"com.platypus.sys-disk-windows":           "1.0.0",
	"com.platypus.sys-files-read":             "1.0.0",
	"com.platypus.sys-firewall-darwin":        "1.0.0",
	"com.platypus.sys-firewall-linux":         "1.0.0",
	"com.platypus.sys-firewall-windows":       "1.0.0",
	"com.platypus.sys-git-repos-linux":        "1.0.0",
	"com.platypus.sys-hardware-linux":         "1.0.0",
	"com.platypus.sys-info":                   "1.0.0",
	"com.platypus.sys-journald-linux":         "1.0.0",
	"com.platypus.sys-log-darwin":             "1.0.0",
	"com.platypus.sys-log-windows":            "1.0.0",
	"com.platypus.sys-logins-linux":           "1.0.0",
	"com.platypus.sys-mounts-darwin":          "1.0.0",
	"com.platypus.sys-mounts-windows":         "1.0.0",
	"com.platypus.sys-net-darwin":             "1.0.0",
	"com.platypus.sys-net-linux":              "1.0.0",
	"com.platypus.sys-net-security-linux":     "1.0.0",
	"com.platypus.sys-net-windows":            "1.0.0",
	"com.platypus.sys-pkg-audit-linux":        "1.0.0",
	"com.platypus.sys-pkg-audit-windows":      "1.0.0",
	"com.platypus.sys-pkg-darwin":             "1.0.0",
	"com.platypus.sys-pkg-linux":              "1.0.0",
	"com.platypus.sys-pkg-windows":            "1.0.0",
	"com.platypus.sys-procs-darwin":           "1.0.0",
	"com.platypus.sys-procs-linux":            "1.0.0",
	"com.platypus.sys-procs-windows":          "1.0.0",
	"com.platypus.sys-security":               "1.0.0",
	"com.platypus.sys-security-windows":       "1.0.0",
	"com.platypus.sys-services-darwin":        "1.0.0",
	"com.platypus.sys-services-windows":       "1.0.0",
	"com.platypus.sys-ssh-audit-linux":        "1.0.0",
	"com.platypus.sys-systemd-linux":          "1.0.0",
	"com.platypus.sys-tasks-windows":          "1.0.0",
	"com.platypus.sys-users-darwin":           "1.0.0",
	"com.platypus.sys-users-linux":            "1.0.0",
	"com.platypus.sys-users-windows":          "1.0.0",
	"com.platypus.sys-web-servers-linux":      "1.0.0",
}

// VersionFloor returns the lowest version a look-only host runs of this plugin.
func VersionFloor(pluginID string) (string, bool) {
	v, ok := versionFloors[pluginID]
	return v, ok
}

// VersionFloorRefusal returns why a look-only host must not run this version of
// the plugin, or "" if the version is at or above its floor. A plugin with no
// floor entry is not refused here — the method allowlist (gate.go) decides
// whether it may run at all — but every allowed plugin has one (the test keeps
// it so). An unparseable version is refused: the host cannot tell it is new
// enough. Callers apply this only while look-only is active.
func VersionFloorRefusal(pluginID, version string) string {
	floor, ok := versionFloors[pluginID]
	if !ok {
		return ""
	}
	if !semver.IsValid("v"+version) || semver.Compare("v"+version, "v"+floor) < 0 {
		return RefuseCode + ": " + pluginID + " " + version +
			" is older than the version a look-only host allows (" + floor + ")"
	}
	return ""
}
