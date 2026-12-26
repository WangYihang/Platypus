package operations

import (
	"context"
	"errors"
	"slices"

	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// PluginGroup is a part of what a host can do. A new host gets the groups one
// after another, and its page says when one is complete.
type PluginGroup struct {
	Name    string
	Plugins []string
}

// Names of the groups.
const (
	GroupTerminal = "terminal"
	GroupFiles    = "files"
	GroupSystem   = "system"
	GroupServices = "services"
	GroupSecurity = "security"
)

// SystemPluginGroups is what every host gets, whatever was chosen for it: the
// plugins behind the pages of a host. The manifest's os_targets decide which
// of them fit a system. One that is missing from the bundle is skipped, and
// the collection status says so. They are installed in this order; what was
// chosen for a host comes at the end of GroupServices.
var SystemPluginGroups = []PluginGroup{
	// People wait for these two on a new host.
	{GroupTerminal, []string{
		"com.platypus.sys-process",
	}},
	{GroupFiles, []string{
		"com.platypus.sys-files-read",
		"com.platypus.sys-files-write",
	}},
	{GroupSystem, []string{
		"com.platypus.sys-info",
		"com.platypus.sys-procs-linux",
		"com.platypus.sys-procs-darwin",
		"com.platypus.sys-procs-windows",
		"com.platypus.sys-disk-linux",
		"com.platypus.sys-disk-darwin",
		"com.platypus.sys-disk-windows",
		"com.platypus.sys-mounts-linux",
		"com.platypus.sys-mounts-darwin",
		"com.platypus.sys-mounts-windows",
		"com.platypus.sys-users-linux",
		"com.platypus.sys-users-darwin",
		"com.platypus.sys-users-windows",
		inventory.HardwarePluginID,
		SysHomeProofPluginID,
		"com.platypus.sys-journald-linux",
		"com.platypus.sys-log-darwin",
		"com.platypus.sys-log-windows",
		inventory.HistoryPluginID,
	}},
	{GroupServices, []string{
		"com.platypus.sys-systemd-linux",
		"com.platypus.sys-services-darwin",
		"com.platypus.sys-services-windows",
		"com.platypus.sys-cron-linux",
		SysCronRebootPluginID,
		"com.platypus.sys-tasks-windows",
		inventory.ContainersPluginID,
		"com.platypus.sys-pkg-linux",
		"com.platypus.sys-pkg-darwin",
		"com.platypus.sys-pkg-windows",
		inventory.PackageAuditPluginID,
		inventory.PackageAuditWindowsPluginID,
		inventory.DeveloperToolsPluginID,
		inventory.GitRepositoriesPluginID,
		inventory.EnvPluginID,
	}},
	{GroupSecurity, []string{
		"com.platypus.sys-security",
		"com.platypus.sys-security-windows",
		"com.platypus.sys-config-audit",
		inventory.SSHAuditPluginID,
		inventory.AuthEventsPluginID,
		inventory.AutostartPluginID,
		inventory.CredentialFilesPluginID,
		inventory.NetworkSecurityPluginID,
		"com.platypus.sys-net-linux",
		"com.platypus.sys-net-darwin",
		"com.platypus.sys-net-windows",
		"com.platypus.sys-firewall-linux",
		"com.platypus.sys-firewall-darwin",
		"com.platypus.sys-firewall-windows",
		"com.platypus.sys-file-caps-linux",
	}},
}

// MandatorySystemPlugins are those of SystemPluginGroups.
var MandatorySystemPlugins = func() (out []string) {
	for _, g := range SystemPluginGroups {
		out = append(out, g.Plugins...)
	}
	return out
}()

// PluginGroupOf is the group of a plugin and its place among the groups.
func PluginGroupOf(id string) (name string, place int) {
	other := 0
	for i, g := range SystemPluginGroups {
		if slices.Contains(g.Plugins, id) {
			return g.Name, i
		}
		if g.Name == GroupServices {
			other = i
		}
	}
	return GroupServices, other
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

type firstPlugins struct{}

// WithFirstPlugins marks a round that installs only what people wait for.
func WithFirstPlugins(ctx context.Context) context.Context {
	return context.WithValue(ctx, firstPlugins{}, true)
}

// ForLater reports whether the round of ctx leaves the plugin to the next one.
func ForLater(ctx context.Context, id string) bool {
	group, _ := PluginGroupOf(id)
	return ctx.Value(firstPlugins{}) != nil && group != GroupTerminal && group != GroupFiles
}

// lacksFirstPlugins reports whether the host never had the last of those that
// people wait for.
func (s *Service) lacksFirstPlugins(ctx context.Context, hostID string) bool {
	_, err := s.db.HostPlugins().Get(ctx, hostID, "com.platypus.sys-files-write")
	return errors.Is(err, storage.ErrNotFound)
}
