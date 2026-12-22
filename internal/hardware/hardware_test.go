package hardware

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/hostaudit"
)

func parse(t *testing.T, kind, raw string) Item {
	t.Helper()
	it, err := Parse(kind, json.RawMessage(raw))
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
		"offline disk":       {"disk", `{"name":"sda","kind":"disk","state":"offline"}`, []string{"disk_offline high"}},
		"running disk":       {"disk", `{"name":"sda","kind":"disk","state":"running"}`, nil},
		"unsigned module":    {"module", `{"name":"wl","taints":"POE"}`, []string{"module_unsigned low"}},
		"proprietary module": {"module", `{"name":"nvidia","taints":"PO"}`, nil},
	} {
		t.Run(name, func(t *testing.T) {
			var got []string
			for _, f := range Evaluate([]Item{parse(t, c.kind, c.raw)}) {
				got = append(got, strings.TrimPrefix(f.CheckID, "hardware.")+" "+f.Severity)
			}
			if !slices.Equal(got, c.want) {
				t.Errorf("findings = %q; want %q", got, c.want)
			}
		})
	}
}

// TestPrivate fills every text with a mark and looks for values that
// identify a machine or may be secret among those that are not private.
func TestPrivate(t *testing.T) {
	raw := map[string]string{
		"system": `{"product":"R740","serial":"MARK","uuid":"MARK","board_serial":"MARK","chassis_serial":"MARK"}`,
		"dimm":   `{"locator":"A1","serial":"MARK"}`,
		"usb":    `{"address":"1-1","serial":"MARK"}`,
		"disk":   `{"name":"sda","serial":"MARK"}`,
		"module": `{"name":"wl","parameters":[{"name":"a","value":"MARK"},{"name":"b","value":"MARK"}]}`,
		"boot":   `{"kernel":"6.1","command_line":"MARK"}`,
	}
	for kind, text := range raw {
		it := parse(t, kind, text)
		for _, p := range it.Private() {
			*p = ""
		}
		out, err := json.Marshal(it)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(out), "MARK") || it.Name() == "" {
			t.Errorf("%s = %s, name %q", kind, out, it.Name())
		}
	}
}

func TestParse(t *testing.T) {
	for _, kind := range Types() {
		it := parse(t, kind, `{}`)
		if it.Private(); len(Evaluate([]Item{it})) > 0 {
			t.Errorf("%s: an empty one has findings", kind)
		}
	}
	if _, err := Parse("fan", json.RawMessage(`{}`)); err == nil {
		t.Error("an unknown type was read")
	}
	if _, err := Parse("disk", json.RawMessage(`{"size_bytes":"x"}`)); err == nil {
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
		"disk":   `{"raid_missing":1,"state":"dead"}`,
		"module": `{"taints":"E"}`,
	} {
		parse(t, kind, raw).judge(h)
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
