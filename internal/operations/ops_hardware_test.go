package operations

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/hostaudit"
	"github.com/WangYihang/Platypus/internal/hostfacts/hardware"
	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/storage"
)

// hardwareSecret is in every private value of the seeded hardware.
const hardwareSecret = "MARK"

func seedHardware(t *testing.T, f *fixture, h *storage.Host) {
	t.Helper()
	var items []*storage.AuditItem
	for _, p := range [][2]string{
		{"boot", `{"kernel":"6.1","taint":144,"command_line":"root=/dev/sda api_token=MARK quiet"}`},
		{"system", `{"product":"R740","serial":"MARK","uuid":"MARK"}`},
		{"disk", `{"name":"sda","kind":"disk","serial":"MARK","state":"offline"}`},
		{"module", `{"name":"wl","taints":"E","parameters":[{"name":"wep_key","value":"MARK"},{"name":"debug","value":"0"}]}`},
	} {
		it, err := hardware.Item(p[0], json.RawMessage(p[1]))
		if err != nil {
			t.Fatal(err)
		}
		items = append(items, it)
	}
	payload, err := json.Marshal(&hostaudit.Audit{ItemsTotal: len(items), Types: map[string]int{"disk": 1}})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.db.HostAudits(storage.InventoryKindHardware).Save(context.Background(), &storage.HostSnapshot{
		HostID: h.ID, ProjectID: h.ProjectID, CollectedAtUnix: 5, UpdatedAtUnix: 5, ContentHash: h.ID, Payload: payload,
	}, items, hardware.Evaluate(items)); err != nil {
		t.Fatal(err)
	}
}

// Serial numbers and what may hold a credential are for callers with
// inventory:secrets, whatever way they ask.
func TestHardwarePrivateValues(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	seedHardware(t, f, f.hostA)
	list := func(c *Caller, req AuditItemsRequest) *HostHardwareItems {
		t.Helper()
		req.HostTarget = HostTarget{Host: f.hostA.ID}
		page, err := f.svc.ListHostHardwareItems.Do(ctx, c, &req)
		if err != nil {
			t.Fatal(err)
		}
		return page
	}
	const line = "root=/dev/sda api_token=%s quiet"
	check := func(name string, c *Caller, level inventory.Redaction, masked int, want ...string) {
		t.Helper()
		page := list(c, AuditItemsRequest{})
		it := page.Items
		got := []string{it[0].Boot.CommandLine, it[1].System.Serial, it[2].Disk.Serial, it[3].Module.Parameters[0].Value, it[3].Module.Parameters[1].Value}
		if !slices.Equal(got, want) || page.Redaction != level || page.MaskedValues != masked || page.ValuesHiddenByMCP != c.MaskInventoryValues {
			t.Errorf("%s: %q, %+v; want %q, %s, %d", name, got, page.Redaction, want, level, masked)
		}
		// Searching for a value says nothing about it, not even to those
		// who may see it.
		if page := list(c, AuditItemsRequest{Query: hardwareSecret}); page.Total != 0 || len(page.Items) != 0 {
			t.Errorf("%s: %d parts found by a private value", name, page.Total)
		}
		head, err := f.svc.GetHostHardware.Do(ctx, c, &HostAuditRequest{HostTarget: HostTarget{Host: f.hostA.ID}})
		if err != nil || len(head.Findings) != 4 || strings.Contains(asJSON(head), hardwareSecret) {
			t.Errorf("%s: head = %s, %v", name, asJSON(head), err)
		}
	}
	mask := inventory.Mask
	shown := []string{fmt.Sprintf(line, hardwareSecret), hardwareSecret, hardwareSecret, hardwareSecret, "0"}
	hidden := []string{mask, mask, mask, mask, mask}
	check("operator", f.callers["operator"], inventory.RedactNone, 0, shown...)
	check("viewer", f.callers["viewer"], inventory.RedactAll, 6, hidden...)
	check("MCP without the flag", masking(f.callers["operator"]), inventory.RedactAll, 6, hidden...)
	if err := f.db.InventoryPolicies().Put(ctx, &storage.InventoryPolicy{ProjectID: "A", Mode: storage.InventoryModeMasked}); err != nil {
		t.Fatal(err)
	}
	check("masked policy", f.callers["operator"], inventory.RedactPolicy, 2, fmt.Sprintf(line, mask), hardwareSecret, hardwareSecret, mask, "0")

	if page := list(f.callers["viewer"], AuditItemsRequest{Types: []string{"disk", "module"}, Flag: "disk_offline"}); page.Total != 1 || page.Items[0].Disk.Device != "sda" {
		t.Errorf("filters: %+v", page)
	}
}

// Reports, comparisons and the list of security findings have no hardware.
func TestHardwareStaysInItsView(t *testing.T) {
	f := reportFixture(t)
	ctx := context.Background()
	seedHardware(t, f, f.hostA)
	seedHardware(t, f, f.dbA)
	admin := f.callers["admin"]
	report := asJSON(f.report(t, admin, CreateHostReportRequest{Values: true, Commands: true}))
	for _, section := range slices.Sorted(maps.Keys(compareSections)) {
		res, err := f.svc.ExportHostComparison.Do(ctx, admin, &CompareHostsRequest{Project: "A", Section: section, HostIDs: f.hostIDs("A")})
		if err != nil {
			t.Fatalf("%s: %v", section, err)
		}
		report += asJSON(res)
	}
	for _, s := range []string{hardwareSecret, "disk_offline"} {
		if strings.Contains(report, s) {
			t.Errorf("a report or comparison has %q", s)
		}
	}
}
