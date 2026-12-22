package inventory

import (
	"context"
	"time"

	"github.com/WangYihang/Platypus/internal/hostaudit"
	"github.com/WangYihang/Platypus/internal/packageaudit"
	"github.com/WangYihang/Platypus/internal/storage"
)

// PackageAuditPluginID collects repositories, keys and what updates by
// itself (#451), for Linux only.
const PackageAuditPluginID = "com.platypus.sys-pkg-audit-linux"

// packagesPluginID asks the package manager. It is also installed on every
// host; before 1.2.0 it cannot say what is a security update.
const packagesPluginID = "com.platypus.sys-pkg-linux"

var packageAudit = &auditKind{
	kind: storage.InventoryKindPackageAudit, plugins: map[string]string{"": PackageAuditPluginID}, method: "collect_package_audit",
	what: "items", view: "Updates & trust",
	limits:       auditLimits{gatherLimits: defaultGatherLimits, items: 5000},
	rulesVersion: packageaudit.RulesVersion,
	items:        packageaudit.Items,
	complete:     completePackageAudit,
	evaluate:     packageaudit.Evaluate,
}

// completePackageAudit adds what the package manager says and flags the items.
func completePackageAudit(
	ctx context.Context, ask askHost, cover *hostaudit.Coverage, items []*storage.AuditItem,
) []*storage.AuditItem {
	var got packageaudit.Pending
	if err := ask(ctx, packagesPluginID, "pending_updates", &got); err != nil {
		got = packageaudit.Pending{Unknown: "the plugin sys-pkg-linux did not answer: " + hostaudit.OneLine(err.Error())}
	}
	if got.Unknown != "" {
		cover.Missing("the pending updates are not known: " + got.Unknown)
	}
	if got.KeysUnknown != "" {
		cover.Missing("the keys in the RPM database are not known: " + got.KeysUnknown)
	}
	return packageaudit.Complete(items, got, time.Now())
}
