package forward

import (
	"net/netip"
	"testing"

	"github.com/WangYihang/Platypus/internal/ipranges"
)

var (
	everything = ipranges.Parse("0.0.0.0/0", "::/0")
	ownAddrs   = []netip.Addr{
		netip.MustParseAddr("127.0.0.1"), netip.MustParseAddr("10.0.0.5"),
		netip.MustParseAddr("::ffff:10.0.0.6"), netip.MustParseAddr("fd00:1::5"),
		netip.MustParseAddr("169.254.7.7"),
	}
)

// No list opens these, in any spelling.
func TestAllows_Never(t *testing.T) {
	g := Grant{Networks: everything, Named: true, ThisHost: true}
	for _, s := range []string{
		"169.254.7.7", "169.254.169.253", "::ffff:169.254.7.7", "64:ff9b::169.254.7.7", "::169.254.169.254", "::ffff:0:169.254.169.254", "64:ff9b:1::a9fe:a9fe",
		"2002:a9fe:a9fe::1", "2002:0a00:0007::1", "2001:0:4136:e378:8000:63bf:3fff:fdd2",
		"fe80::1", "fe80::1%eth0", "fe80::a9fe:a9fe", "fec0::1", "ff02::1", "224.0.0.1", "239.255.255.250", "255.255.255.255",
		"240.0.0.1", "0.1.2.3",
	} {
		if g.allows(netip.MustParseAddr(s), ownAddrs) {
			t.Errorf("%s is allowed", s)
		}
	}
	if g.allows(netip.Addr{}, ownAddrs) {
		t.Error("the zero address is allowed")
	}
}

// Metadata needs a network that covers it, in any spelling: a name or the
// host itself does not open it.
func TestAllows_Metadata(t *testing.T) {
	for _, s := range []string{
		"169.254.169.254", "::ffff:169.254.169.254", "64:ff9b::169.254.169.254", "64:ff9b::a9fe:a9fe%eth0",
		"169.254.170.2", "169.254.170.23", "169.254.0.23", "169.254.10.10", "100.100.100.200", "168.63.129.16", "192.0.0.192",
		"fd00:ec2::254", "fd00:ec2::23", "fd00:c1::a9fe:a9fe", "fd20:ce::254",
		"fd00:a9fe:a9fe::1", "169.254.42.42", "fd00:42::42", "100.96.0.96", "100.80.80.80",
	} {
		ip := netip.MustParseAddr(s)
		if !IsMetadata(ip) || !(Grant{Networks: everything}).allows(ip, nil) {
			t.Errorf("%s: metadata %v, or refused to a network that covers it", s, IsMetadata(ip))
		}
		// Some machines serve metadata from an interface of their own: then
		// it takes a network and host.
		own := append([]netip.Addr{ip}, ownAddrs...)
		for _, g := range []Grant{
			{Named: true, ThisHost: true, Networks: ipranges.Parse("10.0.0.0/8")},
			{Networks: everything},
		} {
			if g.allows(ip, own) || g.ThisHost && g.allows(ip, ownAddrs) {
				t.Errorf("%s is allowed by %+v", s, g)
			}
		}
		if !(Grant{ThisHost: true, Networks: everything}).allows(ip, own) {
			t.Errorf("%s, an address of the host itself, is refused to a network and host", s)
		}
	}
	for _, s := range []string{"169.254.169.253", "10.0.0.1", "8.8.8.8", "127.0.0.1"} {
		if IsMetadata(netip.MustParseAddr(s)) {
			t.Errorf("%s counts as metadata", s)
		}
	}
}

// The host itself needs its own entry; that opens nothing else.
func TestAllows_ThisHost(t *testing.T) {
	without := Grant{Networks: everything, Named: true}
	only := Grant{ThisHost: true}
	for _, s := range []string{
		"127.0.0.1", "127.8.9.1", "::1", "0.0.0.0", "::", "::ffff:127.0.0.1", "::ffff:0.0.0.0", "64:ff9b::127.0.0.1",
		"::1%lo", "10.0.0.5", "10.0.0.6", "::ffff:10.0.0.5", "64:ff9b::10.0.0.5", "fd00:1::5", "fd00:1::5%eth0",
	} {
		ip := netip.MustParseAddr(s)
		if without.allows(ip, ownAddrs) {
			t.Errorf("%s is allowed without host", s)
		}
		if !only.allows(ip, ownAddrs) {
			t.Errorf("%s is refused with host", s)
		}
	}
	if only.allows(netip.MustParseAddr("10.0.0.7"), ownAddrs) {
		t.Error("host opens a neighbour")
	}
}

func TestAllows_Networks(t *testing.T) {
	g := Grant{Networks: ipranges.Parse("10.0.3.0/24", "fd00:1::/64")}
	for s, want := range map[string]bool{
		"10.0.3.1": true, "::ffff:10.0.3.1": true, "64:ff9b::10.0.3.1": true, "fd00:1::9": true,
		"10.0.4.1": false, "fd00:2::9": false, "2002:0a00:0301::1": false, "8.8.8.8": false,
	} {
		if got := g.allows(netip.MustParseAddr(s), ownAddrs); got != want {
			t.Errorf("%s: %v, want %v", s, got, want)
		}
	}
	if (Grant{}).allows(netip.MustParseAddr("8.8.8.8"), nil) {
		t.Error("an empty grant allows something")
	}
}
