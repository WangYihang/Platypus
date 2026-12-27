package inventory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/hostaudit"
	"github.com/WangYihang/Platypus/internal/hostfacts/packageaudit"
	"github.com/WangYihang/Platypus/internal/storage"
)

// PackageAuditPluginID collects repositories, keys and what updates by
// itself on Linux, the other one all about updates on Windows.
const (
	PackageAuditPluginID        = "com.platypus.sys-pkg-audit-linux"
	PackageAuditWindowsPluginID = "com.platypus.sys-pkg-audit-windows"
)

// packagesPluginID asks the package manager. It is also installed on every
// host; before 1.2.0 it cannot say what is a security update.
const packagesPluginID = "com.platypus.sys-pkg-linux"

var packageAudit = &auditKind{
	kind: storage.InventoryKindPackageAudit, plugins: map[string]string{"": PackageAuditPluginID, "windows": PackageAuditWindowsPluginID}, method: "collect_package_audit",
	what: "items", view: "Updates & trust",
	limits:       auditLimits{gatherLimits: defaultGatherLimits, items: 5000},
	rulesVersion: packageaudit.RulesVersion,
	items:        packageaudit.Items,
	complete:     completePackageAudit,
	evaluate:     packageaudit.Evaluate,
	carried:      packageaudit.OnDemand,
	merge: func(_ *storage.HostSnapshot, stored, items []*storage.AuditItem) ([]*storage.AuditItem, error) {
		return append(items, stored...), packageaudit.Restore(stored)
	},
}

// completePackageAudit adds what the package manager says and flags the items.
func completePackageAudit(
	ctx context.Context, ask askHost, audit *hostaudit.Audit, items []*storage.AuditItem,
) []*storage.AuditItem {
	if got := packageaudit.Answered(items); got != nil {
		return completeWith(audit, items, *got)
	}
	var got packageaudit.Pending
	if err := ask(ctx, packagesPluginID, "pending_updates", &got); err != nil {
		got = packageaudit.Pending{Unknown: "the plugin sys-pkg-linux did not answer: " + hostaudit.OneLine(err.Error())}
	}
	return completeWith(audit, items, got)
}

func completeWith(audit *hostaudit.Audit, items []*storage.AuditItem, got packageaudit.Pending) []*storage.AuditItem {
	if got.Unknown != "" {
		audit.Missing("the pending updates are not known: " + got.Unknown)
	}
	if got.KeysUnknown != "" {
		audit.Missing("the keys in the RPM database are not known: " + got.KeysUnknown)
	}
	return packageaudit.Complete(items, got, time.Now())
}

// Why a check of the installed files cannot be made.
var (
	ErrNotCollected = errors.New("the packages were not collected yet; collect them first")
	ErrNoFileCheck  = errors.New("the check needs the plugin sys-pkg-linux 1.2.0 or newer on the host")
)

// The check reads every installed file. FileCheckTimeout bounds all of it, and
// fileCheckCall the call, which ends after the command in the plugin.
const (
	FileCheckTimeout = 5 * time.Minute
	fileCheckCall    = 275 * time.Second
)

// CheckPackageFiles compares the installed programs and libraries with their
// packages and stores the result with the package audit. One that failed
// changes nothing there: not known is not the same as unchanged.
func CheckPackageFiles(
	ctx context.Context, svc *core.AgentLinkService, db *storage.DB, host *storage.Host,
) (*packageaudit.FileCheck, error) {
	check, err := checkPackageFiles(ctx, svc, db, host)
	recordAttempt(db, host, ReadPackageFiles, storage.InventoryTriggerManual, err, nil)
	return check, err
}

func checkPackageFiles(
	ctx context.Context, svc *core.AgentLinkService, db *storage.DB, host *storage.Host,
) (*packageaudit.FileCheck, error) {
	var got packageaudit.Changed
	cctx, cancel, timeout := callTimeout(ctx, fileCheckCall)
	defer cancel()
	err := callPluginJSON(cctx, svc, host.AgentID, packagesPluginID, "changed_files", timeout, struct{}{}, &got)
	switch {
	case err != nil && strings.Contains(err.Error(), "method_not_declared"):
		return nil, ErrNoFileCheck
	case err != nil:
		return nil, err
	case got.Unknown != "":
		return nil, fmt.Errorf("the files could not be checked: %s", hostaudit.OneLine(got.Unknown))
	}
	if err := storage.AskWriteCheck(ctx, db); err != nil { // minutes have passed
		return nil, err
	}
	check, items := got.Items(time.Now())
	others := slices.DeleteFunc(slices.Clone(packageaudit.Types), func(t string) bool { return slices.Contains(packageaudit.OnDemand, t) })
	return check, db.HostAudits(packageAudit.kind).Rebuild(ctx, host.ID, others,
		func(old *storage.HostSnapshot, stored []*storage.AuditItem) (*storage.AuditSave, error) {
			if old == nil {
				return nil, ErrNotCollected
			}
			var audit hostaudit.Audit
			if err := json.Unmarshal(old.Payload, &audit); err != nil {
				return nil, fmt.Errorf("read the package audit: %w", err)
			}
			if err := packageaudit.Restore(stored); err != nil {
				return nil, err
			}
			return packageAudit.head(host, &audit, append(stored, items...))
		})
}
