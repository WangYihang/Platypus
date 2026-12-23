package inventory

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/WangYihang/Platypus/internal/hardware"
	"github.com/WangYihang/Platypus/internal/hostaudit"
	"github.com/WangYihang/Platypus/internal/storage"
)

// hostHardware collects the hardware of one host, time after time.
type hostHardware struct {
	*testing.T
	db   *storage.DB
	host *storage.Host
}

func newHostHardware(t *testing.T) *hostHardware {
	db, host := newInventoryTestDB(t)
	host.AgentID = "agent-hardware"
	return &hostHardware{t, db, host}
}

func (h *hostHardware) collect(items ...item) *hostaudit.Audit {
	h.Helper()
	svc := fakePluginAgent(h.T, h.host.AgentID, auditAgent(hardwareAudit, item{"items": items}))
	audit, err := hardwareAudit.collect(context.Background(), svc, h.db, h.host, hardwareAudit.limits)
	if err != nil {
		h.Fatal(err)
	}
	return audit
}

// stored are the parts of the last collection.
func (h *hostHardware) stored() []*hardware.Part {
	h.Helper()
	items, _, _, err := h.db.HostAudits(storage.InventoryKindHardware).List(context.Background(), storage.AuditItemFilter{HostID: h.host.ID}, storage.PageOpts{})
	if err != nil {
		h.Fatal(err)
	}
	out := make([]*hardware.Part, len(items))
	for i, it := range items {
		if err := json.Unmarshal(it.Item.(json.RawMessage), &out[i]); err != nil {
			h.Fatal(err)
		}
	}
	return out
}

func (h *hostHardware) findings() map[string]string {
	h.Helper()
	found, err := h.db.HostAudits(storage.InventoryKindHardware).Findings(context.Background(), h.host.ID)
	if err != nil {
		h.Fatal(err)
	}
	out := map[string]string{}
	for _, f := range found {
		out[f.CheckID] = f.Evidence
	}
	return out
}

// What version 1.0.0 of the collector returns is stored and judged as
// before, and what it does not collect is named.
func TestOldHardwareCollector(t *testing.T) {
	h := newHostHardware(t)
	old := []item{
		{"item": "disk", "name": "md0", "kind": "raid", "raid_level": "raid1", "raid_missing": 1},
		{"item": "disk", "name": "sda", "kind": "disk", "serial": "S1", "state": "running"},
	}
	audit := h.collect(old...)
	if audit.Incomplete || len(audit.Warnings) != 1 || audit.Warnings[0].Code != "plugin_too_old" || audit.RulesVersion == hardware.RulesVersion {
		t.Errorf("audit = %+v", audit)
	}
	if got := h.findings(); len(got) != 1 || got["hardware.raid_degraded"] != "md0 (raid1): 1 missing" {
		t.Errorf("findings = %v", got)
	}
	if d := h.stored()[1].Disk; d.Health == nil || d.Health.Missing != "old_plugin" {
		t.Errorf("disk = %+v", d)
	}
	old[1]["health"] = item{}
	if audit := h.collect(old...); len(audit.Warnings) != 0 || audit.RulesVersion != hardware.RulesVersion {
		t.Errorf("a newer collector: %+v", audit)
	}
}
