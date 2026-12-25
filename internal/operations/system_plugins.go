package operations

import (
	"slices"

	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// MandatorySystemPlugins is what every host gets, whatever was chosen for it:
// the plugins behind the pages of a host. The manifest's os_targets decide
// which of them fit a system. One that is missing from the bundle is skipped,
// and the collection status says so. They are installed in this order.
var MandatorySystemPlugins = []string{
	// Terminals, commands and files: people wait for these on a new host.
	"com.platypus.sys-process",
	"com.platypus.sys-files-read",
	"com.platypus.sys-files-write",

	// Core host info, inventory and bootstrap persistence.
	"com.platypus.sys-info",
	inventory.EnvPluginID,
	inventory.HistoryPluginID,
	inventory.SSHAuditPluginID,
	inventory.AutostartPluginID,
	inventory.ContainersPluginID,
	inventory.CredentialFilesPluginID,
	inventory.NetworkSecurityPluginID,
	inventory.PackageAuditPluginID,
	inventory.PackageAuditWindowsPluginID,
	inventory.HardwarePluginID,
	inventory.DeveloperToolsPluginID,
	inventory.GitRepositoriesPluginID,
	inventory.AuthEventsPluginID,
	SysHomeProofPluginID,
	SysCronRebootPluginID,

	// Process list.
	"com.platypus.sys-procs-linux",
	"com.platypus.sys-procs-darwin",
	"com.platypus.sys-procs-windows",

	// Host inspection: disks, network, mounts, users, services, cron,
	// logs, packages, firewall and file capabilities.
	"com.platypus.sys-disk-linux",
	"com.platypus.sys-disk-darwin",
	"com.platypus.sys-disk-windows",
	"com.platypus.sys-net-linux",
	"com.platypus.sys-net-darwin",
	"com.platypus.sys-net-windows",
	"com.platypus.sys-mounts-linux",
	"com.platypus.sys-mounts-darwin",
	"com.platypus.sys-mounts-windows",
	"com.platypus.sys-users-linux",
	"com.platypus.sys-users-darwin",
	"com.platypus.sys-users-windows",
	"com.platypus.sys-systemd-linux",
	"com.platypus.sys-services-darwin",
	"com.platypus.sys-services-windows",
	"com.platypus.sys-cron-linux",
	"com.platypus.sys-tasks-windows",
	"com.platypus.sys-journald-linux",
	"com.platypus.sys-log-darwin",
	"com.platypus.sys-log-windows",
	"com.platypus.sys-pkg-linux",
	"com.platypus.sys-pkg-darwin",
	"com.platypus.sys-pkg-windows",
	"com.platypus.sys-firewall-linux",
	"com.platypus.sys-firewall-darwin",
	"com.platypus.sys-firewall-windows",
	"com.platypus.sys-file-caps-linux",

	// Security scan and configuration audit.
	"com.platypus.sys-security",
	"com.platypus.sys-security-windows",
	"com.platypus.sys-config-audit",
}

// ChosenPlugin reports whether a host has the plugin only if somebody chose
// it. What it may do was approved then, so more has to be approved again, also
// when the system publisher signed it.
func ChosenPlugin(id string) bool { return !slices.Contains(MandatorySystemPlugins, id) }

// UpdateOfChosen is the grant with which an installed plugin that somebody
// chose is brought to the build with manifest, signed by keyID, and whether
// that needs no approval: the build asks for nothing that the installed one
// did not. An agent older than v2.0.0 does not say what that asked for: there
// the update goes on as it always did, and grants no family that is new.
func UpdateOfChosen(installed *v2pb.PluginInfo, manifest []byte, keyID string) (granted []string, free bool, err error) {
	m, err := pluginbundle.ParseManifest(manifest)
	if err != nil {
		return nil, false, err
	}
	if granted, err = upgradeGrants(installed.GetCapabilities(), nil, m); err != nil {
		return nil, false, err
	}
	ch := computeScopeChange(installed, m, keyID, granted)
	if !ch.Known {
		return granted, !ch.PublisherChanged, nil
	}
	return granted, !ch.Widens && len(ch.NewlyDeclared) == 0, nil
}
