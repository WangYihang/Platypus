// Package inspections judges the hosts of a project against a set of checks
// (docs/design/inspections.md). It reads what is stored already and
// asks no agent.
package inspections

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/hostaudit"
	"github.com/WangYihang/Platypus/internal/hostfacts/autostart"
	"github.com/WangYihang/Platypus/internal/hostfacts/networksecurity"
	"github.com/WangYihang/Platypus/internal/hostfacts/packageaudit"
	"github.com/WangYihang/Platypus/internal/hostfacts/sshaudit"
	"github.com/WangYihang/Platypus/internal/storage"
)

// The checks.
const (
	SSHLogins       = "ssh_logins"
	SSHKeys         = "ssh_keys"
	SSHServer       = "ssh_server"
	Sudo            = "sudo"
	Persistence     = "persistence"
	Containers      = "containers"
	CredentialFiles = "credential_files" //nolint:gosec // G101: a check
	ExposedServices = "exposed_services"
	Certificates    = "certificates"
	AllowedPorts    = "allowed_ports"
	Disk            = "disk"
	Hardware        = "hardware"
	Updates         = "updates"
	PackageSources  = "package_sources"
	ChangedFiles    = "changed_files"
)

const (
	defaultMaxAgeHours = 48
	// Somebody has to ask for the check of the files each time.
	changedFilesMaxAge = 30 * 24
	maxMaxAgeHours     = 24 * 365
	defaultPercent     = 90
	maxPorts           = 100
)

// Check is one that an inspection can have.
type Check struct {
	ID string
	// Kind of the data it judges, an inventory kind or
	// storage.PolicyKindMetrics.
	Kind string
	// Reads is what the caller needs for its results, besides hosts:read:
	// what a list of the same data needs.
	Reads authz.Action
	// rules are the ids of the findings that it is about, others that it is
	// about those of its kind that no other check names. Neither is set for
	// a check that judges something else.
	rules  []string
	others bool
	// items is the type of the kind's items that it reads, "" for none.
	items string
	// maxAge is the default of max_age_hours, 0 for the usual one.
	maxAge int
}

// Checks lists them in the order they are shown.
var Checks = []Check{
	{ID: SSHLogins, Kind: storage.InventoryKindSSHAudit, Reads: authz.HostsRead, rules: prefixed(sshaudit.CheckPrefix,
		"root_login", "root_password_login", "password_authentication", "keyboard_interactive", "permit_empty_passwords", "hostbased_authentication")},
	{ID: SSHKeys, Kind: storage.InventoryKindSSHAudit, Reads: authz.HostsRead, rules: prefixed(sshaudit.CheckPrefix,
		"authorized_keys_permissions", "cert_authority_without_principals", "external_key_sources", "home_dir_permissions", "invalid_key_lines",
		"key_from_matches_everyone", "key_sets_environment", "private_key_in_config", "private_key_permissions", "root_key_unrestricted",
		"shared_authorized_key_hosts", "shared_authorized_key_users", "ssh_dir_permissions", "unencrypted_private_key", "unknown_key_option",
		"weak_authorized_key")},
	{ID: SSHServer, Kind: storage.InventoryKindSSHAudit, Reads: authz.HostsRead, others: true},
	{ID: Sudo, Kind: storage.InventoryKindAutostart, Reads: authz.HostsRead, rules: prefixed(autostart.CheckPrefix,
		"sudo_all_without_password", "sudo_command_without_password", "sudo_everyone", "sudo_negated_command", "sudo_no_authentication")},
	{ID: Persistence, Kind: storage.InventoryKindAutostart, Reads: authz.HostsRead, others: true},
	{ID: Containers, Kind: storage.InventoryKindContainers, Reads: authz.HostsRead, others: true},
	{ID: CredentialFiles, Kind: storage.InventoryKindCredentialFiles, Reads: authz.HostsRead, others: true},
	{ID: ExposedServices, Kind: storage.InventoryKindNetworkSecurity, Reads: authz.HostsRead, others: true},
	{ID: Certificates, Kind: storage.InventoryKindNetworkSecurity, Reads: authz.HostsRead, rules: prefixed(networksecurity.Category+".",
		"certificate_expired", "certificate_expires_soon", "weak_certificate")},
	{ID: AllowedPorts, Kind: storage.InventoryKindNetworkSecurity, Reads: authz.InventoryRead, items: networksecurity.TypeListener},
	{ID: Disk, Kind: storage.PolicyKindMetrics, Reads: authz.HostsRead},
	{ID: Hardware, Kind: storage.InventoryKindHardware, Reads: authz.InventoryRead, others: true},
	{ID: Updates, Kind: storage.InventoryKindPackageAudit, Reads: authz.InventoryRead, items: packageaudit.TypeUpdates, rules: prefixed(packageaudit.Category+".",
		"security_updates_pending", "lists_outdated", "restart_needed")},
	{ID: PackageSources, Kind: storage.InventoryKindPackageAudit, Reads: authz.InventoryRead, others: true},
	{ID: ChangedFiles, Kind: storage.InventoryKindPackageAudit, Reads: authz.InventoryRead, items: packageaudit.TypeFileCheck, maxAge: changedFilesMaxAge,
		rules: prefixed(packageaudit.Category+".", "files_changed")},
}

func prefixed(prefix string, ids ...string) []string {
	for i := range ids {
		ids[i] = prefix + ids[i]
	}
	return ids
}

// CheckOf returns the check with this id, nil when there is none.
func CheckOf(id string) *Check {
	if i := slices.IndexFunc(Checks, func(c Check) bool { return c.ID == id }); i >= 0 {
		return &Checks[i]
	}
	return nil
}

// onFindings: the check judges findings.
func (c *Check) onFindings() bool { return c.others || len(c.rules) > 0 }

// covers says whether a finding of the check's kind belongs to it.
func (c *Check) covers(finding string) bool {
	if !c.others {
		return slices.Contains(c.rules, finding)
	}
	return !slices.ContainsFunc(Checks, func(o Check) bool { return slices.Contains(o.rules, finding) })
}

// Normalize checks the parameters of an inspection's checks and fills in
// what is left out. The order is that of Checks.
func Normalize(checks []storage.InspectionCheck) ([]storage.InspectionCheck, error) {
	if len(checks) == 0 {
		return nil, fmt.Errorf("an inspection needs at least one check")
	}
	out := make([]storage.InspectionCheck, 0, len(checks))
	for _, p := range checks {
		c := CheckOf(p.Check)
		if c == nil {
			return nil, fmt.Errorf("check %q is not one of %s", p.Check, strings.Join(IDs(), ", "))
		}
		if slices.ContainsFunc(out, func(o storage.InspectionCheck) bool { return o.Check == p.Check }) {
			return nil, fmt.Errorf("check %s is there twice", p.Check)
		}
		if err := c.normalize(&p); err != nil {
			return nil, fmt.Errorf("check %s: %w", p.Check, err)
		}
		out = append(out, p)
	}
	ids := IDs()
	slices.SortFunc(out, func(a, b storage.InspectionCheck) int { return slices.Index(ids, a.Check) - slices.Index(ids, b.Check) })
	return out, nil
}

// IDs are the ids of Checks.
func IDs() []string {
	out := make([]string, len(Checks))
	for i, c := range Checks {
		out[i] = c.ID
	}
	return out
}

func (c *Check) normalize(p *storage.InspectionCheck) error {
	switch {
	case p.Severity != "" && !c.onFindings():
		return fmt.Errorf("it has no severity")
	case p.Severity == "" && c.onFindings():
		p.Severity = storage.SeverityMedium
	case p.Severity != "" && !slices.Contains(hostaudit.Severities, p.Severity):
		return fmt.Errorf("severity %q is not one of %s", p.Severity, strings.Join(hostaudit.Severities, ", "))
	}
	if p.MaxAgeHours == 0 {
		p.MaxAgeHours = cmp.Or(c.maxAge, defaultMaxAgeHours)
	}
	if p.MaxAgeHours < 1 || p.MaxAgeHours > maxMaxAgeHours {
		return fmt.Errorf("max_age_hours must be 1 to %d", maxMaxAgeHours)
	}
	if err := c.normalizePercent(p); err != nil {
		return err
	}
	if c.ID != AllowedPorts && len(p.Ports) > 0 {
		return fmt.Errorf("it has no ports")
	}
	if len(p.Ports) > maxPorts {
		return fmt.Errorf("ports has more than %d entries", maxPorts)
	}
	_, err := parsePorts(p.Ports)
	return err
}

func (c *Check) normalizePercent(p *storage.InspectionCheck) error {
	switch {
	case c.ID != Disk && p.Percent != 0:
		return fmt.Errorf("it has no percent")
	case c.ID == Disk && p.Percent == 0:
		p.Percent = defaultPercent
	case p.Percent < 0 || p.Percent > 100:
		return fmt.Errorf("percent must be 1 to 100")
	}
	return nil
}

// ports is an entry of InspectionCheck.Ports.
type ports struct {
	from, to uint64
	// proto is tcp or udp, "" for both.
	proto string
}

func parsePorts(list []string) ([]ports, error) {
	out := make([]ports, len(list))
	for i, s := range list {
		number, proto, _ := strings.Cut(s, "/")
		from, to, isRange := strings.Cut(number, "-")
		if !isRange {
			to = from
		}
		p := ports{proto: proto}
		var err, err2 error
		p.from, err = strconv.ParseUint(from, 10, 16)
		p.to, err2 = strconv.ParseUint(to, 10, 16)
		if err != nil || err2 != nil || p.from == 0 || p.to < p.from || strings.Contains(s, "/") && proto != "tcp" && proto != "udp" {
			return nil, fmt.Errorf("port %q is not like 22, 8000-8100 or 53/udp", s)
		}
		out[i] = p
	}
	return out, nil
}

func (p ports) has(proto string, port uint16) bool {
	return p.from <= uint64(port) && uint64(port) <= p.to && (p.proto == "" || p.proto == proto)
}
