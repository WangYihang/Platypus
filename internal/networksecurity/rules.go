package networksecurity

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/hostaudit"
	"github.com/WangYihang/Platypus/internal/storage"
)

// RulesVersion changes when a rule is added or judges differently. A host's
// findings follow at its next collection.
const RulesVersion = 1

// Category is the findings' SecurityFinding.Category; with a dot it precedes
// a flag in SecurityFinding.CheckID.
const Category = "network_security"

const (
	high   = storage.SeverityHigh
	medium = storage.SeverityMedium
	low    = storage.SeverityLow
	sure   = hostaudit.ConfidenceHigh
	likely = hostaudit.ConfidenceMedium
)

// Flags that need more than their name.
const (
	noFirewall             = "no_firewall"
	ipv6NotFiltered        = "ipv6_not_filtered"
	firewallAllowsRest     = "firewall_allows_the_rest"
	certificateExpired     = "certificate_expired"
	certificateExpiresSoon = "certificate_expires_soon"
	weakCertificate        = "weak_certificate"
	resolverFileWritable   = "resolver_file_writable"
	resolverUnknown        = "resolver_unknown"
)

const closeIt = " Let it listen on 127.0.0.1 if only this host uses it, or allow only the hosts that need it in the firewall."

var rules = hostaudit.NewFlagRules(Category+".", Category,
	map[string]string{
		likely: "Confidence: medium. A port says what usually runs there, and a firewall outside this host may be in between.",
	},
	hostaudit.FlagRule{Rule: hostaudit.Rule{
		ID:          data,
		Title:       "A service that often has no login can be reached from other hosts",
		Description: "Services such as Redis, etcd or the Docker API answer everyone who reaches them unless a login was set up. With the Docker API that means root on this host.",
		Remediation: "Check whether it asks for a login." + closeIt,
	}, Severity: high, Confidence: likely},
	hostaudit.FlagRule{Rule: hostaudit.Rule{
		ID:          resolverFileWritable,
		Title:       "Any user can change who answers this host's DNS questions",
		Description: "Every user can write to the file. Who changes it can send the host's connections elsewhere.",
		Remediation: "Remove the write permission with `chmod o-w`, and check that the servers in it are the ones you expect.",
	}, Severity: high, Confidence: sure},
	hostaudit.FlagRule{Rule: hostaudit.Rule{
		ID:          database,
		Title:       "A database can be reached from other hosts",
		Description: "Passwords can be tried, and flaws in the database used, from every host that reaches the port.",
		Remediation: strings.TrimSpace(closeIt),
	}, Severity: medium, Confidence: likely},
	hostaudit.FlagRule{Rule: hostaudit.Rule{
		ID:          clear,
		Title:       "A service that sends passwords unencrypted can be reached",
		Description: "Telnet, FTP and the r-commands send logins as plain text, and TFTP asks for none. Whoever is on the way can read and change it.",
		Remediation: "Use SSH, SFTP or HTTPS instead, and turn the service off once that works.",
	}, Severity: medium, Confidence: likely},
	hostaudit.FlagRule{Rule: hostaudit.Rule{
		ID:          noFirewall,
		Title:       "No firewall on this host filters what comes in",
		Description: "The kernel drops nothing, so every service that listens can be reached. A firewall in front of the host, such as a security group, is not seen here.",
		Remediation: "Set a default of drop for what comes in, and allow what is needed. Allow SSH first, or you lock yourself out.",
	}, Severity: medium, Confidence: likely},
	hostaudit.FlagRule{Rule: hostaudit.Rule{
		ID:          ipv6NotFiltered,
		Title:       "The firewall filters IPv4 but not IPv6",
		Description: "The host has a public IPv6 address. What the firewall closes over IPv4 can be reached over IPv6.",
		Remediation: "Set the same rules for IPv6, and allow ICMPv6 too: IPv6 does not work without it. Or turn IPv6 off, if nobody reaches the host over it. Allow SSH first, or you may lock yourself out.",
	}, Severity: medium, Confidence: likely},
	hostaudit.FlagRule{Rule: hostaudit.Rule{
		ID:          certificateExpired,
		Title:       "A certificate has expired",
		Description: "Clients refuse it. Whether something still uses it is not known.",
		Remediation: "Renew it and reload the service, or delete the file if it is not used.",
	}, Severity: medium, Confidence: sure},
	hostaudit.FlagRule{Rule: hostaudit.Rule{
		ID:          certificateExpiresSoon,
		Title:       "A certificate expires soon",
		Description: "Less than a quarter of its lifetime is left, and at most 30 days. A certificate that is renewed by itself is usually renewed before. Whether something uses it is not known.",
		Remediation: "Renew it, or check why it was not renewed by itself.",
	}, Severity: medium, Confidence: sure},
	hostaudit.FlagRule{Rule: hostaudit.Rule{
		ID:          weakCertificate,
		Title:       "A certificate uses weak cryptography",
		Description: "RSA keys under 2048 bits, and signatures with MD5 or SHA-1, can be forged with enough effort. Current clients refuse them. Whether something uses it is not known.",
		Remediation: "Issue a new one with RSA 2048 or ECDSA P-256 and SHA-256.",
	}, Severity: medium, Confidence: sure},
	hostaudit.FlagRule{Rule: hostaudit.Rule{
		ID:          firewallAllowsRest,
		Title:       "The firewall only blocks some of what comes in",
		Description: "What no rule names is let in, so a new service can be reached at once.",
		Remediation: "Set a default of drop for what comes in, and allow what is needed. Allow SSH first, or you lock yourself out.",
	}, Severity: low, Confidence: likely},
	hostaudit.FlagRule{Rule: hostaudit.Rule{
		ID:          resolverUnknown,
		Title:       "The host asks a public DNS server that is not a well-known one",
		Description: "Whoever runs the server sees every name the host looks up, and can answer with an address of their own. It may well be your provider's.",
		Remediation: "Check who runs it.",
	}, Severity: low, Confidence: sure},
)

// Complete adds the firewall, flags what the rules are about and puts what
// matters first.
func Complete(items []*storage.AuditItem, firewall []Firewall, now time.Time) []*storage.AuditItem {
	j := judge{families: map[string]string{}, now: now}
	for _, f := range firewall {
		j.families[f.Family] = f.State
		items = append(items, stored(f.Family, &Item{Type: TypeFirewall, Firewall: &f}))
	}
	for _, it := range items {
		switch v := it.Item.(*Item); v.Type {
		case TypeListener:
			j.waits = j.waits || v.Listener.Waits()
		case TypeSetting:
			j.publicIPv6 = j.publicIPv6 || v.Setting.Name == "ipv6"
		}
	}
	for _, it := range items {
		v := it.Item.(*Item)
		v.Flags = j.flags(v)
		it.Flags = v.Flags
	}
	sortItems(items)
	return items
}

// judge knows of the host what a rule about one item needs.
type judge struct {
	// families has the state of the firewall by family.
	families map[string]string
	// waits: something listens for other hosts.
	waits, publicIPv6 bool
	now               time.Time
}

func (j judge) flags(it *Item) []storage.AuditFlag {
	out := []storage.AuditFlag{}
	add := func(flag, severity string) {
		if flag != "" {
			out = append(out, storage.AuditFlag{Flag: flag, Severity: severity})
		}
	}
	of := func(flag string) string { r, _ := rules.For(flag); return r.Severity }
	switch it.Type {
	case TypeFirewall:
		add(j.firewall(it.Firewall), of(j.firewall(it.Firewall)))
	case TypeListener:
		add(j.listener(it.Listener))
	case TypeResolver:
		if it.Resolver.Scope == ScopePublic && it.Resolver.Operator == "" {
			add(resolverUnknown, of(resolverUnknown))
		}
	case TypeResolverFile:
		if it.ResolverFile.Mode&0o002 != 0 {
			add(resolverFileWritable, of(resolverFileWritable))
		}
	case TypeCertificate:
		add(it.Certificate.expiry(j.now))
		if it.Certificate.weak != "" {
			add(weakCertificate, of(weakCertificate))
		}
	}
	return out
}

func (j judge) firewall(f *Firewall) string {
	open := f.State == Open || f.State == NoTool
	switch {
	case !j.waits:
		return ""
	case f.Family == "ipv6":
		if j.publicIPv6 && j.families["ipv4"] == DefaultDeny && (open || f.State == Partial) {
			return ipv6NotFiltered
		}
		return ""
	case open:
		return noFirewall
	case f.State == Partial:
		return firewallAllowsRest
	}
	return ""
}

// lower is the severity of a service that the firewall drops unless a rule
// allows it.
var lower = map[string]string{high: medium, medium: low}

func (j judge) listener(l *Listener) (flag, severity string) {
	flag = services[l.key()].flag
	if flag == plain || !l.exposed() {
		return "", ""
	}
	r, _ := rules.For(flag)
	if j.filtered(l) {
		return flag, lower[r.Severity]
	}
	return flag, r.Severity
}

// filtered: only what a rule allows gets to l. What Docker publishes does not
// pass the rules for what comes in, and [::] is there for IPv4 as well.
func (j judge) filtered(l *Listener) bool {
	if slices.ContainsFunc(l.Programs, func(p Program) bool { return p.Name == "docker-proxy" }) {
		return false
	}
	v4, v6 := j.families["ipv4"] == DefaultDeny, j.families["ipv6"] == DefaultDeny
	switch {
	case l.Address == "::":
		return v4 && v6
	case strings.Contains(l.Address, ":"):
		return v6
	}
	return v4
}

// Evaluate returns a finding for each flag, with what has it as evidence.
func Evaluate(items []*storage.AuditItem) []*storage.AuditFinding {
	hits := hostaudit.Hits{}
	for _, it := range items {
		for _, flag := range it.Flags {
			r, _ := rules.For(flag.Flag)
			hits.Add(r.ID, flag.Severity, r.Confidence, "%s", it.Item.(*Item).evidence())
		}
	}
	return rules.Findings(hits)
}

func (it *Item) evidence() string {
	switch it.Type {
	case TypeFirewall:
		f := it.Firewall
		return fmt.Sprintf("%s: %s, %d rules", f.Family, cmp.Or(f.Backend, f.Reason), f.Rules)
	case TypeListener:
		l := it.Listener
		line := fmt.Sprintf("%s %s, the port of %s", l.Proto, l.At(), l.Service)
		if len(l.Programs) > 0 {
			line += ", open in " + strings.Join(l.programs(func(p Program) string { return p.Name + " as " + p.User }), ", ")
		}
		return line
	case TypeResolver:
		return fmt.Sprintf("%s in %s:%d", it.Resolver.Address, it.Resolver.Path, it.Resolver.Line)
	case TypeResolverFile:
		return fmt.Sprintf("%s, mode %04o", it.ResolverFile.Path, it.ResolverFile.Mode&0o7777)
	case TypeCertificate:
		c := it.Certificate
		return fmt.Sprintf("%s, %s, expires %s, %s, %s", c.Path, c.Subject, time.Unix(c.NotAfterUnix, 0).UTC().Format(time.DateOnly), c.Key, c.Signature)
	}
	return it.Type
}

// Flags lists the rules that a flag of the collector names.
func Flags() []string { return rules.Flags() }
