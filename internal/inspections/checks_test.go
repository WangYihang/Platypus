package inspections

import (
	"slices"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/hostfacts/autostart"
	"github.com/WangYihang/Platypus/internal/hostfacts/containers"
	"github.com/WangYihang/Platypus/internal/hostfacts/credentialfiles"
	"github.com/WangYihang/Platypus/internal/hostfacts/hardware"
	"github.com/WangYihang/Platypus/internal/hostfacts/networksecurity"
	"github.com/WangYihang/Platypus/internal/hostfacts/packageaudit"
	"github.com/WangYihang/Platypus/internal/hostfacts/sshaudit"
	"github.com/WangYihang/Platypus/internal/storage"
)

// restRules are the rules of the checks that take what no other check names.
// A new rule fails TestEveryRuleHasACheck until it is here or in Checks, so
// that somebody decides where it belongs.
var restRules = map[string]string{
	SSHServer: "config_file_permissions gateway_ports host_private_key_permissions log_level_quiet login_grace_time_unlimited max_auth_tries permit_tunnel " +
		"permit_user_environment protocol_1 shared_host_key strict_modes_off weak_ciphers weak_host_key weak_kex weak_macs weak_signature_algorithms x11_forwarding",
	Persistence: "download_and_run encoded_command hidden_path owned_by_other preload reverse_shell root_runs_from_home runs_from_temp " +
		"writable_by_everyone writable_by_group",
	Containers: "confinement_off dangerous_capability docker_api_without_tls host_device host_ipc host_network host_pid net_admin privileged runtime_socket sensitive_mount",
	CredentialFiles: "owned_by_other owner_has_no_account protected_by_directory_only readable_by_everyone readable_by_group writable_by_everyone " +
		"writable_by_group",
	ExposedServices: "cleartext_service_exposed data_service_exposed database_exposed firewall_allows_the_rest ipv6_not_filtered no_firewall " +
		"resolver_file_writable resolver_unknown",
	Hardware: "cpu_vulnerable crash_dump disk_cable_errors disk_failing disk_hot disk_media_errors disk_offline disk_reallocated_sectors disk_unreadable_sectors disk_worn kernel_oops machine_check memory_corrected memory_uncorrected module_unsigned oom_kills pool_degraded raid_degraded " +
		"raid_rebuilding reboot_pending",
	PackageSources: "repository_not_signed repository_over_http repository_writable",
}

// leftOut are the kinds of data with findings that no check is about, and
// why.
var leftOut = map[string]string{
	storage.InventoryKindGitRepositories: "came after the checks were agreed on (#448)",
	storage.InventoryKindServices:        "came after the checks were agreed on (#583)",
	storage.InventoryKindBackups:         "has problems, not findings, and came after the checks were agreed on (#585)",
}

// A new kind of data with findings fails this until it has a check, or is
// left out with a reason.
func TestEveryKindHasACheck(t *testing.T) {
	for _, kind := range storage.InventoryPolicyKinds() {
		if kind != storage.InventoryKindSSHAudit && !storage.HasFindings(kind) {
			continue
		}
		has := slices.ContainsFunc(Checks, func(c Check) bool { return c.Kind == kind && c.onFindings() })
		if has == (leftOut[kind] != "") {
			t.Errorf("%s: has a check: %v; left out because: %q", kind, has, leftOut[kind])
		}
	}
}

func TestEveryRuleHasACheck(t *testing.T) {
	var ssh []string
	for _, r := range sshaudit.Rules {
		ssh = append(ssh, r.ID)
	}
	seen, kinds := map[string]bool{}, map[string]bool{}
	for _, src := range []struct {
		kind, prefix string
		rules        []string
	}{
		{storage.InventoryKindSSHAudit, sshaudit.CheckPrefix, ssh},
		{storage.InventoryKindAutostart, autostart.CheckPrefix, autostart.Flags()},
		{storage.InventoryKindContainers, containers.CheckPrefix, append(containers.Flags(), "docker_api_without_tls")},
		{storage.InventoryKindCredentialFiles, credentialfiles.Category + ".", credentialfiles.Flags()},
		{storage.InventoryKindHardware, hardware.Category + ".", hardware.Flags()},
		{storage.InventoryKindNetworkSecurity, networksecurity.Category + ".", networksecurity.Flags()},
		{storage.InventoryKindPackageAudit, packageaudit.Category + ".", packageaudit.Flags()},
	} {
		kinds[src.kind] = true
		rest := map[string][]string{}
		for _, rule := range src.rules {
			id := src.prefix + rule
			seen[id] = true
			var in []string
			for _, c := range Checks {
				if c.Kind == src.kind && c.covers(id) {
					in = append(in, c.ID)
				}
			}
			if len(in) != 1 {
				t.Errorf("%s belongs to %v, want one check", id, in)
				continue
			}
			if CheckOf(in[0]).others {
				rest[in[0]] = append(rest[in[0]], rule)
			}
		}
		for check, rules := range rest {
			slices.Sort(rules)
			if got := strings.Join(slices.Compact(rules), " "); got != restRules[check] {
				t.Errorf("%s has the rules\n%s\nwant\n%s", check, got, restRules[check])
			}
		}
	}
	for _, c := range Checks {
		if c.onFindings() && !kinds[c.Kind] {
			t.Errorf("%s: add the rules of %s to this test", c.ID, c.Kind)
		}
		for _, id := range c.rules {
			if !seen[id] {
				t.Errorf("%s names %s, which is no rule", c.ID, id)
			}
		}
	}
}

func TestNormalize(t *testing.T) {
	got, err := Normalize([]storage.InspectionCheck{{Check: Disk}, {Check: AllowedPorts, Ports: []string{"22", "53/udp", "8000-8100/tcp"}}, {Check: Sudo, MaxAgeHours: 5}})
	want := []storage.InspectionCheck{
		{Check: Sudo, MaxAgeHours: 5, Severity: "medium"},
		{Check: AllowedPorts, MaxAgeHours: 48, Ports: []string{"22", "53/udp", "8000-8100/tcp"}},
		{Check: Disk, MaxAgeHours: 48, Percent: 90},
	}
	if err != nil || !slices.EqualFunc(got, want, func(a, b storage.InspectionCheck) bool {
		return a.Check == b.Check && a.MaxAgeHours == b.MaxAgeHours && a.Severity == b.Severity && a.Percent == b.Percent && slices.Equal(a.Ports, b.Ports)
	}) {
		t.Errorf("got %+v, %v", got, err)
	}
	for name, bad := range map[string][]storage.InspectionCheck{
		"none":             nil,
		"unknown":          {{Check: "nope"}},
		"twice":            {{Check: Disk}, {Check: Disk}},
		"severity":         {{Check: Sudo, Severity: "awful"}},
		"no severity":      {{Check: Disk, Severity: "high"}},
		"age":              {{Check: Sudo, MaxAgeHours: -1}},
		"percent":          {{Check: Disk, Percent: 101}},
		"percent of sudo":  {{Check: Sudo, Percent: 5}},
		"ports of sudo":    {{Check: Sudo, Ports: []string{"22"}}},
		"port 0":           {{Check: AllowedPorts, Ports: []string{"0"}}},
		"port 65536":       {{Check: AllowedPorts, Ports: []string{"65536"}}},
		"backwards":        {{Check: AllowedPorts, Ports: []string{"9-8"}}},
		"protocol":         {{Check: AllowedPorts, Ports: []string{"22/sctp"}}},
		"without protocol": {{Check: AllowedPorts, Ports: []string{"22/"}}},
	} {
		if got, err := Normalize(bad); err == nil {
			t.Errorf("%s: %+v is accepted", name, got)
		}
	}
}
