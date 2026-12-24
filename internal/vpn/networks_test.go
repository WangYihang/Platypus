package vpn

import (
	"errors"
	"net/netip"
	"strings"
	"testing"
)

func prefixes(list ...string) []netip.Prefix {
	out := make([]netip.Prefix, len(list))
	for i, s := range list {
		out[i] = netip.MustParsePrefix(s)
	}
	return out
}

func TestParseNetwork(t *testing.T) {
	for in, want := range map[string]string{ // the network, or a part of the error
		"10.0.5.0/24":         "10.0.5.0/24",
		"10.0.5.7/24":         "10.0.5.0/24",
		"10.0.5.7":            "10.0.5.7/32",
		"10.0.0.0/8":          "10.0.0.0/8",
		"fd00:5::/64":         "fd00:5::/64",
		"169.254.169.254":     "169.254.169.254/32",
		"0.0.0.0/0":           "too large",
		"128.0.0.0/1":         "too large",
		"::/0":                "too large",
		"8000::/1":            "too large",
		"127.0.0.0/8":         "no network of other computers",
		"224.0.0.0/8":         "no network of other computers",
		"ff02::/16":           "no network of other computers",
		"::ffff:10.0.5.0/120": "IPv4",
		"db.internal":         "is no network",
		"fe80::1%eth0":        "is no network",
		"":                    "is no network",
	} {
		got, err := ParseNetwork(in)
		if err != nil && !strings.Contains(err.Error(), want) || err == nil && got.String() != want {
			t.Errorf("%q: %v, %v, want %q", in, got, err, want)
		}
	}
}

func TestConflicts(t *testing.T) {
	cards := []netCard{
		{"lo", prefixes("127.0.0.1/8", "::1/128")},
		{"eth0", prefixes("192.168.1.7/24", "2a00:1::7/64", "fd12::7/64")},
		{"wg0", prefixes("10.9.0.2/32")},
	}
	// 10.0.0.0/16 is behind wg0; for its own networks eth0 has another
	// address than for the internet.
	source := func(to netip.Addr) netip.Addr {
		switch {
		case netip.MustParsePrefix("10.0.0.0/16").Contains(to):
			return netip.MustParseAddr("10.9.0.2")
		case netip.MustParsePrefix("fd00::/8").Contains(to):
			return netip.MustParseAddr("fd12::7")
		case to.Is4():
			return netip.MustParseAddr("192.168.1.7")
		}
		return netip.MustParseAddr("2a00:1::7")
	}
	for in, want := range map[string]string{
		"172.20.0.0/16":    "",
		"fd00:5::/64":      "",
		"192.168.0.0/16":   "at eth0",
		"192.168.1.128/25": "at eth0",
		"10.9.0.0/24":      "at wg0",
		"10.0.5.0/24":      "through wg0",
		"10.0.0.0/32":      "through wg0",
	} {
		err := errors.Join(overlap(prefixes(in), cards, "platypus0"), otherRoute(prefixes(in), cards, source))
		var conflict *Conflict
		if want == "" && err != nil || want != "" && (!errors.As(err, &conflict) || !strings.Contains(err.Error(), want)) {
			t.Errorf("%s: %v, want %q", in, err, want)
		}
	}
	if err := overlap(prefixes("10.9.0.0/24"), cards, "wg0"); err != nil {
		t.Errorf("its own card: %v", err)
	}
	if got := freeAddress(netip.MustParseAddr("10.9.0.1"), cards); got.String() != "10.9.0.3" {
		t.Errorf("the next free address is %s", got)
	}
}

func TestOutside(t *testing.T) {
	networks := prefixes("10.0.5.0/24", "fd00:5::/64")
	for address, ok := range map[string]bool{
		"10.0.6.1:443": true, "[fd00:6::1]:443": true,
		"10.0.5.1:443": false, "[fd00:5::1]:443": false, "[::ffff:10.0.5.1]:443": false, "db:443": false,
	} {
		if err := outside(networks, address); (err == nil) != ok {
			t.Errorf("%s: %v", address, err)
		}
	}
}

// The commands of the systems that nobody has tried yet are seen here at least.
func TestSetup(t *testing.T) {
	own, networks := prefixes("192.0.2.1/32", "2001:db8::1/128"), prefixes("10.0.5.0/24", "fd00:5::/64")
	for goos, want := range map[string]string{
		"linux": `ip address add 192.0.2.1/32 dev CARD
ip address add 2001:db8::1/128 dev CARD
ip link set dev CARD up
ip route add 10.0.5.0/24 dev CARD
ip route add fd00:5::/64 dev CARD`,
		"darwin": `/sbin/ifconfig CARD inet 192.0.2.1/32 192.0.2.1 alias
/sbin/ifconfig CARD inet6 2001:db8::1/128 alias
/sbin/ifconfig CARD up
/sbin/route -q -n add -inet 10.0.5.0/24 -interface CARD
/sbin/route -q -n add -inet6 fd00:5::/64 -interface CARD`,
		"windows": `netsh interface ipv4 set address name=CARD source=static address=192.0.2.1 mask=255.255.255.255 store=active
netsh interface ipv6 add address interface=CARD address=2001:db8::1/128 store=active
netsh interface ipv4 add route prefix=10.0.5.0/24 interface=CARD store=active
netsh interface ipv6 add route prefix=fd00:5::/64 interface=CARD store=active`,
	} {
		commands, err := setup(goos, "CARD", own, networks)
		if err != nil {
			t.Fatal(err)
		}
		var lines []string
		for _, c := range commands {
			lines = append(lines, strings.Join(c, " "))
		}
		if got := strings.Join(lines, "\n"); got != want {
			t.Errorf("%s:\n%s\nwant\n%s", goos, got, want)
		}
	}
}
