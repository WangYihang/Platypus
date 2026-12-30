package inventory

import (
	"context"
	"fmt"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/settings"
	"github.com/WangYihang/Platypus/internal/storage"
)

// KindSpec is one inventory kind: what collects it and how. The
// connect-time collection, the scheduler, the collection status and
// the plugin hold-back checks all walk the registry, so adding a kind
// takes:
//
//   - a storage.InventoryKind* constant;
//   - its policy switch: a collect_<kind> column in inventory_policies
//     (migration) and an entry in storage's inventoryPolicyColumns;
//   - an entry in registry below, and one in auditKinds for a kind that
//     has its items in host_audit_items.
type KindSpec struct {
	// Kind is the storage.InventoryKind* name, as stored in
	// host_inventory_status and keyed in the policy.
	Kind string
	// Plugins maps a host OS (storage.Host.OS) to the system plugin
	// that collects the kind there; the "" entry is used for any other
	// or unknown OS. None: the agent itself collects it, on Linux.
	Plugins map[string]string
	// Collect runs one collection on host and returns the collector's
	// warnings, which are kept in the kind's status.
	Collect func(ctx context.Context, svc *core.AgentLinkService, db *storage.DB, host *storage.Host) ([]string, error)
	// Access marks what most alert rules read: the ways into a host, that is
	// who can or did log in and what listens, and the health of its hardware.
	// It is collected at the shorter interval, many hosts at once.
	Access bool
	// Frequent is collected every few minutes, more hosts at once than any other.
	Frequent bool
}

// registry lists the inventory kinds in collection order.
var registry = []KindSpec{
	{
		Kind:    storage.InventoryKindEnv,
		Plugins: envPlugins,
		Collect: func(ctx context.Context, svc *core.AgentLinkService, db *storage.DB, host *storage.Host) ([]string, error) {
			// The snapshot carries its own notes (Snapshot.Errors).
			_, err := CollectEnvironment(ctx, svc, db, host)
			return nil, err
		},
	},
	{
		Kind:    storage.InventoryKindHistory,
		Plugins: historyPlugins,
		Collect: func(ctx context.Context, svc *core.AgentLinkService, db *storage.DB, host *storage.Host) ([]string, error) {
			res, err := CollectCommandHistoryResult(ctx, svc, db, host)
			return res.Warnings, err
		},
	},
	{
		Kind:    storage.InventoryKindSSHAudit,
		Plugins: sshAuditPlugins,
		Access:  true,
		Collect: func(ctx context.Context, svc *core.AgentLinkService, db *storage.DB, host *storage.Host) ([]string, error) {
			audit, err := CollectSSHAudit(ctx, svc, db, host)
			return sshStatusWarnings(audit), err
		},
	},
	{
		Kind:    storage.InventoryKindAuthEvents,
		Plugins: authEventsPlugins,
		Access:  true,
		Collect: func(ctx context.Context, svc *core.AgentLinkService, db *storage.DB, host *storage.Host) ([]string, error) {
			res, err := CollectAuthEvents(ctx, svc, db, host)
			return res.Warnings, err
		},
	},
	{
		Kind:    storage.InventoryKindAutostart,
		Plugins: autostartPlugins,
		Collect: func(ctx context.Context, svc *core.AgentLinkService, db *storage.DB, host *storage.Host) ([]string, error) {
			audit, err := CollectAutostart(ctx, svc, db, host)
			return autostartStatusWarnings(audit), err
		},
	},
	{
		Kind:    storage.InventoryKindContainers,
		Plugins: containersPlugins,
		Collect: func(ctx context.Context, svc *core.AgentLinkService, db *storage.DB, host *storage.Host) ([]string, error) {
			audit, err := CollectContainers(ctx, svc, db, host)
			return containersStatusWarnings(audit), err
		},
	},
	credentialFiles.spec(),
	networkSecurity.spec(),
	packageAudit.spec(),
	hardwareAudit.spec(),
	developerTools.spec(),
	gitRepositories.spec(),
	fileIntegritySpec(),
	hostNeighbours.spec(),
	hostServices.spec(),
	hostBackups.spec(),
	{
		Kind:    storage.InventoryKindVulnerabilities,
		Plugins: map[string]string{"": packagesPluginID},
		// The server compares the stored list within a minute.
		Collect: func(ctx context.Context, svc *core.AgentLinkService, db *storage.DB, host *storage.Host) ([]string, error) {
			if host.OS != "" && host.OS != "linux" {
				return nil, ErrLinuxOnly
			}
			return nil, CollectHostList(ctx, svc, db, host, storage.HostListPackages)
		},
	},
}

// Kinds lists the inventory kinds in collection order.
var Kinds = kindNames()

func kindNames() []string {
	out := make([]string, len(registry))
	for i, k := range registry {
		out[i] = k.Kind
	}
	return out
}

// kindSpec returns kind's registry entry, nil for an unknown kind.
func kindSpec(kind string) *KindSpec {
	for i := range registry {
		if registry[i].Kind == kind {
			return &registry[i]
		}
	}
	return nil
}

// Collects says whether kind can be collected on a host running os: there
// is a collector for it, or, with an unknown OS, for Linux.
func Collects(kind, os string) bool {
	k := kindSpec(kind)
	return k != nil && (os == "" || os == "linux" || k.Plugins[os] != "")
}

// Wanted says whether a host has something to collect of kind: backups are looked
// at only where a check of the project applies, and packages are compared with
// known vulnerabilities only where an admin turned that on.
func Wanted(ctx context.Context, db *storage.DB, hostID, kind string) bool {
	switch kind {
	case storage.InventoryKindBackups:
		hosts, err := db.Backups().Hosts(ctx, hostID)
		_, ok := hosts[hostID]
		return ok && err == nil
	case storage.InventoryKindVulnerabilities:
		return settings.New(db, nil).VulnerabilitiesEnabled()
	}
	return true
}

// canAsk is false for a host whose agent never collects kind itself. A missing
// plugin is found out by asking: one for another OS may come.
func canAsk(kind, os string) bool { return PluginFor(kind, os) != "" || Collects(kind, os) }

// refusedByLookOnly reports whether a host that is set to look only (#710)
// refuses the collector of kind, so asking would fail for ever. Of the files it
// gives no contents, and nothing yet on Windows (docs/design/look-only.md).
func refusedByLookOnly(kind, os string) bool {
	return os == "windows" || kind == storage.InventoryKindFileIntegrity || lookOnlySupport.RefusesPlugin(PluginFor(kind, os))
}

var lookOnlySupport = plugincompat.Resolve(&plugincompat.Advertisement{Features: []string{plugincompat.FeatureLookOnly}})

// PluginFor is the system plugin that collects kind on a host running
// os; "" for an unknown kind.
func PluginFor(kind, os string) string {
	k := kindSpec(kind)
	if k == nil {
		return ""
	}
	return pluginForOS(k.Plugins, os)
}

// collectorPlugins are every inventory collector, all kinds and OSes.
var collectorPlugins = func() map[string]bool {
	out := map[string]bool{}
	for _, k := range registry {
		for _, id := range k.Plugins {
			out[id] = true
		}
	}
	return out
}()

// Refresh collects one kind and records the attempt, with the
// collector's warnings, in host_inventory_status. A panic
// counts as a failed collection.
func Refresh(
	ctx context.Context, svc *core.AgentLinkService, db *storage.DB, host *storage.Host, kind, trigger string,
) error {
	k := kindSpec(kind)
	if k == nil {
		return fmt.Errorf("unknown inventory kind %q", kind)
	}
	var warnings []string
	err := log.Guard("the collection of "+kind, func() (err error) {
		warnings, err = k.Collect(ctx, svc, db, host)
		return err
	})
	if err == nil || !givenUp(ctx) {
		recordAttempt(db, host, kind, trigger, err, warnings)
	}
	return err
}
