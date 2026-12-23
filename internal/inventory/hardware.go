package inventory

import (
	"encoding/json"

	"github.com/WangYihang/Platypus/internal/hardware"
	"github.com/WangYihang/Platypus/internal/storage"
)

// HardwarePluginID collects the hardware, the kernel modules and the state of
// the kernel (#449), for Linux only.
const HardwarePluginID = "com.platypus.sys-hardware-linux"

var hardwareAudit = &auditKind{
	kind: storage.InventoryKindHardware, plugins: map[string]string{"": HardwarePluginID}, method: "collect_hardware",
	what: "parts", view: "Hardware",
	limits:       auditLimits{gatherLimits: defaultGatherLimits, items: 20_000},
	rulesVersion: hardware.RulesVersion,
	items:        hardwareItems(),
	evaluate:     hardware.Evaluate,
	problems:     hardware.Problems,
}

func hardwareItems() map[string]func(json.RawMessage) (*storage.AuditItem, error) {
	out := map[string]func(json.RawMessage) (*storage.AuditItem, error){}
	for _, t := range hardware.Types() {
		out[t] = func(raw json.RawMessage) (*storage.AuditItem, error) { return hardware.Item(t, raw) }
	}
	return out
}
