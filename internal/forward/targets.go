package forward

import (
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"github.com/WangYihang/Platypus/internal/ipranges"
)

// thisHost is the entry for the host itself.
const thisHost = "host"

// Target is one entry of a project's list of targets: a network, a name,
// all names under one (*.name) or the host itself, each with its ports.
type Target struct {
	network netip.Prefix // or
	name    string       // in lower case; thisHost for the host itself
	ports   []portRange
}

type portRange struct{ from, to uint16 }

// ParseTarget reads an entry: 10.0.3.0/24:443,8000-8100, 10.0.3.7:22,
// [fd00:1::/64]:443, db.internal:5432, *.internal:443, host:5432. The
// ports may be *.
func ParseTarget(s string) (Target, error) {
	s = strings.TrimSpace(s)
	i := strings.LastIndexByte(s, ':')
	if i <= 0 {
		return Target{}, fmt.Errorf("%q has no ports; example: 10.0.3.0/24:443", s)
	}
	what, ports := s[:i], s[i+1:]
	var t Target
	var err error
	if t.ports, err = parsePorts(ports); err != nil {
		return Target{}, fmt.Errorf("%q: %w", s, err)
	}
	inner, bracketed := strings.CutPrefix(what, "[")
	if bracketed {
		if inner, bracketed = strings.CutSuffix(inner, "]"); !bracketed {
			return Target{}, fmt.Errorf("%q: the ] is missing", s)
		}
	} else if strings.Contains(what, ":") {
		return Target{}, fmt.Errorf("%q: write an IPv6 network in brackets: [fd00:1::/64]:443", s)
	}
	if bracketed || looksNumeric(what) {
		t.network, err = parseNetwork(inner)
	} else {
		t.name, err = parseName(what)
	}
	if err != nil {
		return Target{}, fmt.Errorf("%q: %w", s, err)
	}
	return t, nil
}

// looksNumeric: the last label is a number, so it is not a DNS name.
func looksNumeric(s string) bool {
	last := s[strings.LastIndexByte(s, '.')+1:]
	last, _, _ = strings.Cut(last, "/")
	return last != "" && strings.Trim(last, "0123456789") == ""
}

func parseNetwork(s string) (netip.Prefix, error) {
	p, err := netip.ParsePrefix(s)
	if err != nil {
		ip, ipErr := netip.ParseAddr(s)
		if ipErr != nil || ip.Zone() != "" {
			return p, errors.New("not an IP address or CIDR range")
		}
		p = netip.PrefixFrom(ip, ip.BitLen())
	}
	p = p.Masked()
	ip := p.Addr()
	switch {
	case ip.Is4In6() || ipranges.NAT64.Overlaps(p) && p.Bits() >= ipranges.NAT64.Bits():
		return p, errors.New("write it as an IPv4 range")
	case ip.IsLoopback():
		return p, errors.New("loopback is part of the host itself: write host:<ports>")
	}
	if within(never, p) && !within(metadata, p) {
		return p, errors.New("link-local and reserved addresses are never allowed; write out the address of a cloud metadata service")
	}
	return p, nil
}

// within reports whether one of the ranges holds all of p.
func within(ranges []netip.Prefix, p netip.Prefix) bool {
	return slices.ContainsFunc(ranges, func(r netip.Prefix) bool { return r.Bits() <= p.Bits() && r.Contains(p.Addr()) })
}

// CoversMetadata reports whether the entry opens a cloud metadata
// service, which gives out the machine's own cloud credentials. Whoever
// writes such an entry should be told.
func (t Target) CoversMetadata() bool {
	return t.name == "" && slices.ContainsFunc(metadata, t.network.Overlaps)
}

func parseName(s string) (string, error) {
	base, wild := strings.CutPrefix(s, "*.")
	name, err := normalName(base)
	if err != nil {
		return "", err
	}
	if wild {
		return "*." + name, nil
	}
	return name, nil
}

// normalName checks a DNS name and writes it in one way.
func normalName(s string) (string, error) {
	s = strings.ToLower(strings.TrimSuffix(s, "."))
	if s == "" || len(s) > 253 || looksNumeric(s) {
		return "", errors.New("not a DNS name")
	}
	for label := range strings.SplitSeq(s, ".") {
		if label == "" || len(label) > 63 || strings.Trim(label, "abcdefghijklmnopqrstuvwxyz0123456789-_") != "" {
			return "", errors.New("not a DNS name (write an international one as xn--)")
		}
	}
	return s, nil
}

func parsePorts(s string) ([]portRange, error) {
	if s == "*" {
		return []portRange{{1, 65535}}, nil
	}
	var out []portRange
	for part := range strings.SplitSeq(s, ",") {
		from, to, isRange := strings.Cut(strings.TrimSpace(part), "-")
		if !isRange {
			to = from
		}
		a, errA := strconv.ParseUint(from, 10, 16)
		b, errB := strconv.ParseUint(to, 10, 16)
		if errA != nil || errB != nil || a == 0 || a > b {
			return nil, fmt.Errorf("%q is not a port or a range of ports", part)
		}
		out = append(out, portRange{uint16(a), uint16(b)})
	}
	return out, nil
}

func (t Target) hasPort(port uint16) bool {
	for _, r := range t.ports {
		if port >= r.from && port <= r.to {
			return true
		}
	}
	return false
}

// GrantFor is what the entries allow for one host and port; ok is false
// if that is nothing, whatever a name leads to. host is a name or an
// address, which NormalHost wrote.
func GrantFor(targets []Target, host string, port uint16) (g Grant, ok bool) {
	ip, err := netip.ParseAddr(host)
	isName := err != nil
	for _, t := range targets {
		switch {
		case !t.hasPort(port):
		case t.name == thisHost:
			g.ThisHost = true
		case t.name == "":
			g.Networks = append(g.Networks, t.network)
		case isName && t.matchesName(host):
			g.Named = true
		}
	}
	switch {
	case g.ThisHost:
		return g, true // only the agent knows the host's addresses
	case isName:
		return g, g.Named || len(g.Networks) > 0
	}
	return g, g.allows(ip, nil)
}

func (t Target) matchesName(host string) bool {
	if suffix, wild := strings.CutPrefix(t.name, "*"); wild {
		return len(host) > len(suffix) && strings.HasSuffix(host, suffix)
	}
	return host == t.name
}

// NormalHost checks the host a user asks for, a DNS name or an IP
// address, and writes it in one way.
func NormalHost(s string) (string, error) {
	if ip, err := netip.ParseAddr(s); err == nil {
		if ip.Zone() != "" {
			return "", errors.New("addresses with a zone are not supported")
		}
		return ip.String(), nil
	}
	return normalName(s)
}
