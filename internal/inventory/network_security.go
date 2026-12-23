package inventory

import (
	"context"
	"time"

	"github.com/WangYihang/Platypus/internal/hostaudit"
	"github.com/WangYihang/Platypus/internal/networksecurity"
	"github.com/WangYihang/Platypus/internal/storage"
)

// NetworkSecurityPluginID collects listeners, resolvers and certificates
// (#477), for Linux only.
const NetworkSecurityPluginID = "com.platypus.sys-net-security-linux"

// firewallPluginID says what the firewall does. It is also installed on
// every host.
const firewallPluginID = "com.platypus.sys-firewall-linux"

var networkSecurity = &auditKind{
	kind: storage.InventoryKindNetworkSecurity, plugins: map[string]string{"": NetworkSecurityPluginID}, method: "collect_network_security",
	what: "items", view: "Network security", access: true,
	limits:       auditLimits{gatherLimits: defaultGatherLimits, items: 5000},
	rulesVersion: networksecurity.RulesVersion,
	items:        networksecurity.Items,
	complete:     completeNetworkSecurity,
	evaluate:     networksecurity.Evaluate,
}

// completeNetworkSecurity adds the state of the firewall, which another
// plugin knows, and flags the items.
func completeNetworkSecurity(
	ctx context.Context, ask askHost, cover *hostaudit.Coverage, items []*storage.AuditItem,
) []*storage.AuditItem {
	var got struct {
		Families []networksecurity.Firewall `json:"families"`
	}
	if err := ask(ctx, firewallPluginID, "firewall_state", &got); err != nil {
		cover.Missing("the state of the firewall is not known: " + hostaudit.OneLine(err.Error()))
	}
	return networksecurity.Complete(items, got.Families, time.Now())
}
