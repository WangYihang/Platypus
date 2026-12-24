package inventory

import (
	"context"
	"encoding/json"
	"maps"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/cryptobox"
	"github.com/WangYihang/Platypus/internal/hostaudit"
	"github.com/WangYihang/Platypus/internal/hostfacts/hardware"
	"github.com/WangYihang/Platypus/internal/storage"
)

// hostHardware collects the hardware of one host, time after time.
type hostHardware struct {
	*testing.T
	db   *storage.DB
	host *storage.Host
}

func newHostHardware(t *testing.T) *hostHardware {
	t.Helper()
	t.Setenv(cryptobox.EnvVar, strings.Repeat("ab", 32))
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

func sata(name, serial string, health item) item {
	return item{"item": "disk", "name": name, "kind": "disk", "model": "Samsung 870", "serial": serial, "health": health}
}

func reached(pending, reallocated int) item {
	return item{"passed": true, "temperature_c": 31, "pending_sectors": pending, "reallocated_sectors": reallocated}
}

// Counters are compared with the last collection that had them, whatever the
// disk is called now.
func TestDiskCountersGrow(t *testing.T) {
	h := newHostHardware(t)
	h.collect(sata("sda", "S1", reached(0, 8)), sata("sdb", "S2", reached(0, 0)))
	if got := h.findings(); len(got) != 0 {
		t.Fatalf("the first collection has nothing to compare with: %v", got)
	}
	h.collect(sata("sdb", "S1", reached(24, 136)), sata("sda", "S2", reached(0, 0)))
	want := map[string]string{
		"hardware.disk_unreadable_sectors":  "sdb Samsung 870: 24 sectors cannot be read (0 before)",
		"hardware.disk_reallocated_sectors": "sdb Samsung 870: 136 sectors replaced (8 before)",
	}
	if got := h.findings(); !maps.Equal(got, want) {
		t.Errorf("findings = %v", got)
	}
	// An hour later nothing is new, but it is still true.
	h.collect(sata("sdb", "S1", reached(24, 136)), sata("sda", "S2", reached(0, 0)))
	if got := h.findings(); !maps.Equal(got, want) {
		t.Errorf("findings an hour later = %v", got)
	}
}

// A disk that sleeps or does not answer keeps its last values, with their age,
// and what they say.
func TestSleepingDisk(t *testing.T) {
	h := newHostHardware(t)
	first := h.collect(sata("sda", "S1", reached(24, 8))).CollectedAtUnix
	for _, missing := range []string{"standby", "no_answer", "not_installed"} {
		h.collect(sata("sda", "S1", item{"missing": missing}))
		disk := h.stored()[0].Disk.Health
		if disk.Missing != missing || disk.ReadAtUnix != first || disk.Pending == nil || *disk.Pending != 24 || disk.Temperature != nil {
			t.Errorf("%s: %+v", missing, disk)
		}
		if got := h.findings(); len(got) != 1 {
			t.Errorf("%s: findings = %v", missing, got)
		}
	}
	h.collect(sata("sda", "S1", reached(0, 9)))
	if disk := h.stored()[0].Disk.Health; disk.ReadAtUnix != 0 || disk.Missing != "" || len(disk.Grew) != 1 || disk.Grew[0].From != 8 {
		t.Errorf("awake: %+v", disk)
	}
	h.collect(sata("sda", "S9", item{"missing": "standby"}))
	if disk := h.stored()[0].Disk.Health; disk.ReadAtUnix != 0 || disk.Passed != nil {
		t.Errorf("another disk has its values: %+v", disk)
	}
}
