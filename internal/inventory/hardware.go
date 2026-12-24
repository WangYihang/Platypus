package inventory

import (
	"context"
	"encoding/json"
	"time"

	"github.com/WangYihang/Platypus/internal/hostaudit"
	"github.com/WangYihang/Platypus/internal/hostfacts/hardware"
	"github.com/WangYihang/Platypus/internal/storage"
)

// HardwarePluginID collects the hardware, the kernel modules and the state of
// the kernel, for Linux only.
const HardwarePluginID = "com.platypus.sys-hardware-linux"

var hardwareAudit = &auditKind{
	kind: storage.InventoryKindHardware, plugins: map[string]string{"": HardwarePluginID}, method: "collect_hardware",
	what: "parts", view: "Hardware",
	limits:       auditLimits{gatherLimits: defaultGatherLimits, items: 20_000},
	rulesVersion: hardware.RulesVersion,
	items:        hardwareItems(),
	evaluate:     hardware.Evaluate,
	problems:     hardware.Problems,
	// Alerts are based on it.
	access:  true,
	carried: []string{"disk"},
	merge: func(old *storage.HostSnapshot, stored, items []*storage.AuditItem) ([]*storage.AuditItem, error) {
		return items, hardware.Compare(items, stored, old.CollectedAtUnix, time.Now().Unix())
	},
	complete: func(_ context.Context, _ askHost, audit *hostaudit.Audit, items []*storage.AuditItem) []*storage.AuditItem {
		hardware.NoteOldCollector(audit, items)
		return items
	},
}

func hardwareItems() map[string]func(json.RawMessage) (*storage.AuditItem, error) {
	out := map[string]func(json.RawMessage) (*storage.AuditItem, error){}
	for _, t := range hardware.Types() {
		out[t] = func(raw json.RawMessage) (*storage.AuditItem, error) { return hardware.Item(t, raw) }
	}
	return out
}
