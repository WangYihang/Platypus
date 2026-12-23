package hardware

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/hostaudit"
	"github.com/WangYihang/Platypus/internal/storage"
)

func parse(t *testing.T, kind, raw string) *storage.AuditItem {
	t.Helper()
	it, err := Item(kind, json.RawMessage(raw))
	if err != nil {
		t.Fatal(err)
	}
	return it
}

func TestRules(t *testing.T) {
	for name, c := range map[string]struct {
		kind, raw string
		want      []string
	}{
		"healthy boot":       {"boot", `{"kernel":"6.1","installed_kernels":["6.0","6.1"],"taint":4096}`, nil},
		"no kernels listed":  {"boot", `{"kernel":"6.1"}`, nil},
		"tainted":            {"boot", `{"taint":144}`, []string{"machine_check high", "kernel_oops high"}},
		"dumps and kills":    {"boot", `{"oom_kills":2,"crash_dumps":[{"path":"/var/crash/x"}]}`, []string{"crash_dump medium", "oom_kills low"}},
		"reboot required":    {"boot", `{"reboot_required_unix":1700000000,"kernel":"a","installed_kernels":["b"]}`, []string{"reboot_pending low"}},
		"kernel is gone":     {"boot", `{"kernel":"6.1","installed_kernels":["6.2"]}`, []string{"reboot_pending low"}},
		"cpu":                {"cpu", `{"vulnerabilities":[{"name":"mds","state":"Vulnerable: no microcode"},{"name":"l1tf","state":"Not affected"},{"name":"srbds","state":"Unknown: Dependent on hypervisor status"}]}`, []string{"cpu_vulnerable medium"}},
		"memory":             {"memory", `{"errors_counted":true,"corrected_errors":1,"uncorrected_errors":1}`, []string{"memory_uncorrected high", "memory_corrected medium"}},
		"sound memory":       {"memory", `{"errors_counted":true}`, nil},
		"raid":               {"disk", `{"name":"md0","kind":"raid","raid_level":"raid1","raid_missing":1}`, []string{"raid_degraded high"}},
		"broken raid0":       {"array", `{"name":"md1","kind":"md","level":"raid0","state":"broken"}`, []string{"raid_degraded high"}},
		"rebuilding raid":    {"array", `{"name":"md0","kind":"md","state":"clean","missing":1,"action":"recover","progress_percent":40}`, []string{"raid_rebuilding low"}},
		"checked raid":       {"array", `{"name":"md0","kind":"md","state":"clean","action":"check","progress_percent":40}`, nil},
		"btrfs":              {"array", `{"name":"data","kind":"btrfs","devices":2}`, nil},
		"btrfs, one missing": {"array", `{"name":"data","kind":"btrfs","devices":2,"missing":1}`, []string{"pool_degraded high"}},
		"zfs":                {"array", `{"name":"tank","kind":"zfs","state":"ONLINE"}`, nil},
		"degraded zfs":       {"array", `{"name":"tank","kind":"zfs","state":"DEGRADED"}`, []string{"pool_degraded high"}},
		"hot disk":           {"disk", `{"name":"nvme0n1","kind":"disk","health":{"temperature_c":81,"temperature_limit_c":80}}`, []string{"disk_hot low"}},
		"warm disk":          {"disk", `{"name":"nvme0n1","kind":"disk","health":{"temperature_c":80,"temperature_limit_c":80}}`, nil},
		"offline disk":       {"disk", `{"name":"sda","kind":"disk","state":"offline"}`, []string{"disk_offline high"}},
		"running disk":       {"disk", `{"name":"sda","kind":"disk","state":"running"}`, nil},
		"unsigned module":    {"module", `{"name":"wl","taints":"POE"}`, []string{"module_unsigned low"}},
		"proprietary module": {"module", `{"name":"nvidia","taints":"PO"}`, nil},
	} {
		t.Run(name, func(t *testing.T) {
			it := parse(t, c.kind, c.raw)
			var got, flags []string
			for _, f := range Evaluate([]*storage.AuditItem{it}) {
				got = append(got, strings.TrimPrefix(f.CheckID, "hardware.")+" "+f.Severity)
			}
			for _, f := range it.Flags {
				flags = append(flags, f.Flag+" "+f.Severity)
			}
			if !slices.Equal(got, c.want) || !slices.Equal(flags, c.want) {
				t.Errorf("findings = %q, flags = %q; want %q", got, flags, c.want)
			}
		})
	}
}

// TestPrivate: a value that identifies a machine or may be secret is private,
// also after a round through the database, and not in the item's name or in
// a finding.
func TestPrivate(t *testing.T) {
	raw := map[string]string{
		"system": `{"product":"R740","serial":"MARK","uuid":"MARK","board_serial":"MARK","chassis_serial":"MARK"}`,
		"dimm":   `{"locator":"A1","serial":"MARK"}`,
		"usb":    `{"address":"1-1","serial":"MARK"}`,
		"disk":   `{"name":"sda","serial":"MARK","state":"offline"}`,
		"module": `{"name":"wl","taints":"E","parameters":[{"name":"a","value":"MARK"},{"name":"b","value":"MARK"}]}`,
		"boot":   `{"kernel":"6.1","taint":144,"command_line":"MARK"}`,
	}
	for kind, text := range raw {
		it := parse(t, kind, text)
		var stored Part
		raw, err := json.Marshal(it.Item)
		if err != nil || json.Unmarshal(raw, &stored) != nil {
			t.Fatalf("%s: %v", raw, err)
		}
		for _, p := range stored.PrivateValues() {
			*p.Value = ""
		}
		out, err := json.Marshal([]any{it.Type, it.User, it.Name, stored, Evaluate([]*storage.AuditItem{it})})
		if err != nil || strings.Contains(string(out), "MARK") || it.Name == "" {
			t.Errorf("%s = %s, %v", kind, out, err)
		}
	}
}

func TestParse(t *testing.T) {
	for _, kind := range Types() {
		it := parse(t, kind, `{"kind":"md"}`)
		if it.Item.(*Part).PrivateValues(); len(Evaluate([]*storage.AuditItem{it})) > 0 {
			t.Errorf("%s: an empty one has findings", kind)
		}
	}
	if (&Part{Type: "fan"}).PrivateValues() != nil {
		t.Error("an unknown type has private values")
	}
	if _, err := Item("fan", json.RawMessage(`{}`)); err == nil {
		t.Error("an unknown type was read")
	}
	if _, err := Item("disk", json.RawMessage(`{"size_bytes":"x"}`)); err == nil {
		t.Error("a bad item was read")
	}
}

// TestRulesAreComplete: a rule that judge names but the ruleset has not
// would be lost.
func TestRulesAreComplete(t *testing.T) {
	h := hits{}
	for kind, raw := range map[string]string{
		"boot":   `{"taint":144,"oom_kills":1,"crash_dumps":[{}],"reboot_required_unix":1}`,
		"cpu":    `{"vulnerabilities":[{"state":"Vulnerable"}]}`,
		"memory": `{"corrected_errors":1,"uncorrected_errors":1}`,
		"disk":   `{"raid_missing":1,"state":"dead","health":{"temperature_c":81,"temperature_limit_c":80}}`,
		"module": `{"taints":"E"}`,
		"array":  `{"kind":"zfs","state":"FAULTED","action":"resync"}`,
	} {
		parse(t, kind, raw).Item.(*Part).item().judge(h)
	}
	known := func(id string) bool {
		return slices.ContainsFunc(ruleset.Rules, func(r hostaudit.Rule) bool { return r.ID == id })
	}
	for id := range h {
		if !known(id) {
			t.Errorf("no rule %q", id)
		}
	}
	if len(h) != len(ruleset.Rules) {
		t.Errorf("%d rules hit; want all %d", len(h), len(ruleset.Rules))
	}
}

// Each part has findings of its own, and a disk keeps its when it gets
// another name.
func TestItemFindings(t *testing.T) {
	items := []*storage.AuditItem{
		parse(t, "boot", `{"kernel":"6.1","taint":128}`),
		parse(t, "disk", `{"name":"md0","kind":"raid","raid_level":"raid1","raid_missing":1}`),
		parse(t, "disk", `{"name":"md1","kind":"raid","raid_level":"raid1","raid_missing":1}`),
		parse(t, "disk", `{"name":"sda","kind":"disk","model":"WD","serial":"S1","state":"offline"}`),
		parse(t, "disk", `{"name":"sdb","kind":"disk","model":"WD","serial":"S1","state":"offline"}`),
		parse(t, "array", `{"name":"md0","kind":"md","missing":1,"action":"recover"}`),
		parse(t, "array", `{"name":"data","kind":"btrfs","uuid":"7109","missing":1}`),
		parse(t, "module", `{"name":"wl","taints":"E"}`),
	}
	var got []string
	for _, f := range ItemFindings(items, func(s string) string { return "<" + s + ">" }) {
		if strings.Contains(f.Evidence, "\n") || f.Title == "" || strings.Contains(f.Evidence, "S1") {
			t.Errorf("%+v", f)
		}
		got = append(got, strings.Join([]string{f.CheckID, f.Severity, f.Item, f.Name}, "|"))
	}
	want := []string{
		"hardware.kernel_oops|high||",
		"hardware.raid_degraded|high|name:md0|md0",
		"hardware.raid_degraded|high|name:md1|md1",
		"hardware.disk_offline|high|serial:<S1>|sda WD",
		"hardware.raid_rebuilding|low|name:md0|md0",
		"hardware.pool_degraded|high|uuid:7109|data",
		"hardware.module_unsigned|low|name:wl|wl",
	}
	if !slices.Equal(got, want) {
		t.Errorf("findings = %q\nwant %q", got, want)
	}
}
