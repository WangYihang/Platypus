package forward

import (
	"net/netip"
	"strings"
	"testing"
)

func parseAll(t *testing.T, list ...string) []Target {
	t.Helper()
	var out []Target
	for _, s := range list {
		target, err := ParseTarget(s)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, target)
	}
	return out
}

func TestParseTarget_Refuses(t *testing.T) {
	for _, s := range []string{
		"", "10.0.0.1", ":80", "10.0.0.1:", "10.0.0.1:0", "10.0.0.1:65536", "10.0.0.1:90-80", "10.0.0.1:80,", "10.0.0.1:+80",
		"fd00::1:80", "[fd00::1:80", "[fd00::1]", "[fe80::1%eth0]:80", "[db]:80", "10.0.0.0/33:80", "010.0.0.1:80", "10.1:80", "2130706433:80",
		"169.254.1.1:80", "169.254.0.0/16:80", "169.254.169.0/24:80", "[fe80::a9fe:a9fe]:80", "[fe80::/64]:80", "127.0.0.1:80", "[::1]:80", "[::ffff:10.0.0.1]:80",
		"[64:ff9b::a00:1]:80", "[2002:a00:1::/48]:80",
		"*:80", "*.:80", "a.*.b:80", "a*.b:80", "a..b:80", "a b:80", "bücher.example:80", "http://a:80", strings.Repeat("a", 64) + ".b:80",
	} {
		if target, err := ParseTarget(s); err == nil {
			t.Errorf("%q is accepted: %+v", s, target)
		}
	}
}

func TestGrantFor(t *testing.T) {
	list := parseAll(t, "10.0.3.0/24:443,8000-8100", "10.0.3.7:22", "[fd00:1::/64]:1", "DB.internal.:5432", "*.apps.internal:443", " host:9000 ")
	for _, c := range []struct {
		host string
		port uint16
		ok   bool
	}{
		{"10.0.3.1", 443, true}, {"10.0.3.1", 8050, true}, {"10.0.3.1", 8101, false}, {"10.0.3.1", 22, false},
		{"10.0.3.7", 22, true}, {"10.0.4.1", 443, false}, {"fd00:1::2", 1, true}, {"fd00:2::2", 1, false},
		{"::ffff:10.0.3.7", 22, true},
		{"db.internal", 5432, true}, {"db.internal", 5433, false}, {"xdb.internal", 5432, false}, {"db.internal.evil.example", 5432, false},
		{"a.apps.internal", 443, true}, {"a.b.apps.internal", 443, true},
		{"127.0.0.1", 9000, true}, {"127.0.0.1", 443, false},
		{"169.254.169.254", 443, false},
	} {
		if _, ok := GrantFor(list, c.host, c.port); ok != c.ok {
			t.Errorf("%s port %d: %v, want %v", c.host, c.port, ok, c.ok)
		}
	}

	// A name that is not listed may still lead into a listed network; the
	// agent finds out. That must not count as the name being allowed.
	for _, name := range []string{"other.internal", "apps.internal", "evilapps.internal"} {
		g, ok := GrantFor(list, name, 443)
		if !ok || g.Named || g.ThisHost || len(g.Networks) != 1 {
			t.Errorf("%s: %+v %v", name, g, ok)
		}
	}
	if g, _ := GrantFor(list, "a.apps.internal", 443); !g.Named || g.ThisHost {
		t.Errorf("listed name: %+v", g)
	}
	// "host" is an entry, not a name that a DNS server could answer for.
	if g, _ := GrantFor(list, "host", 9000); g.Named || !g.ThisHost {
		t.Errorf("a name called host: %+v", g)
	}
	if _, ok := GrantFor(nil, "10.0.3.1", 443); ok {
		t.Error("an empty list allows something")
	}
}

// Metadata is open to a network that covers it, however wide, and the
// entry says so. A name does not open it.
func TestMetadata(t *testing.T) {
	for entry, covers := range map[string]bool{
		"169.254.169.254:80": true, "0.0.0.0/0:443": true, "100.64.0.0/10:*": true, "168.63.129.16:80": true,
		"[::/0]:80": true, "[fd00:ec2::254]:80": true, "[fd00::/8]:80": true,
		"10.0.0.0/8:80": false, "[fd00:1::/64]:80": false, "host:80": false, "*.internal:80": false,
	} {
		if got := parseAll(t, entry)[0].CoversMetadata(); got != covers {
			t.Errorf("%s: %v, want %v", entry, got, covers)
		}
	}
	for _, entry := range []string{"169.254.169.254:80", "0.0.0.0/0:80"} {
		list := parseAll(t, entry)
		if _, ok := GrantFor(list, "169.254.169.254", 80); !ok {
			t.Errorf("%s does not open the metadata service", entry)
		}
		if _, ok := GrantFor(list, "169.254.169.254", 81); ok {
			t.Errorf("%s opens another port", entry)
		}
		if _, ok := GrantFor(list, "169.254.1.1", 80); ok {
			t.Errorf("%s opens the rest of link-local", entry)
		}
	}
	if _, ok := GrantFor(parseAll(t, "10.0.0.0/8:80", "host:80"), "169.254.169.254", 80); !ok {
		t.Error("with a host entry the agent decides: the address may be the host's own")
	}
}

func TestNormalHost(t *testing.T) {
	for in, want := range map[string]string{
		"DB.Internal.": "db.internal", "10.0.0.1": "10.0.0.1", "FD00::1": "fd00::1", "_x.a-b": "_x.a-b",
		"": "", ".": "", "fe80::1%eth0": "", "127.1": "", "0177.0.0.1": "", "0x7f.1": "", "2130706433": "", "a/b": "", "a:80": "", "[::1]": "",
	} {
		got, err := NormalHost(in)
		if got != want || (err != nil) != (want == "") {
			t.Errorf("%q: %q, %v", in, got, err)
		}
	}
}

// What becomes of an open connection when the targets change.
func TestGrant_Keeps(t *testing.T) {
	for _, c := range []struct {
		host, to, old, now string
		want               bool
	}{
		{"10.0.0.1", "10.0.0.1", "10.0.0.0/8:80", "10.0.0.0/8:80", true},
		{"10.0.0.1", "10.0.0.1", "10.0.0.0/8:80", "10.0.0.0/24:80", true},
		{"10.0.0.1", "10.0.0.1", "10.0.0.0/8:80", "10.1.0.0/16:80", false},
		{"db", "192.0.2.1", "db:80", "db:80 10.0.0.0/8:80", true},
		{"db", "192.0.2.1", "db:80 10.0.0.0/8:80", "10.0.0.0/8:80", false},
		{"db", "10.0.0.1", "db:80 10.0.0.0/8:80", "10.0.0.0/8:80", true},
		{"db", "169.254.169.254", "db:80 0.0.0.0/0:80", "db:80", false},
		{"10.0.0.5", "10.0.0.5", "host:80", "host:80", true}, // an address of the host
		{"10.0.0.5", "10.0.0.5", "host:80 10.0.0.0/8:80", "10.0.0.0/8:80", false},
		{"localhost", "127.0.0.1", "host:80", "host:80 10.0.0.0/8:80", true},
		// What the agent reports is judged also if nothing changed.
		{"10.0.0.1", "192.0.2.1", "10.0.0.0/8:80", "10.0.0.0/8:80", false},
		{"10.0.0.1", "127.0.0.1", "10.0.0.0/8:80", "10.0.0.0/8:80", false},
		{"db", "192.0.2.1", "db:80", "db:80", true},
		{"db", "169.254.169.254", "db:80", "db:80", false},
		{"localhost", "127.0.0.1", "host:80", "host:80", true},
		{"localhost", "169.254.169.254", "host:80", "host:80", false},
		{"localhost", "224.0.0.1", "host:80", "host:80", false},
	} {
		grant := func(entries string) Grant {
			g, _ := GrantFor(parseAll(t, strings.Fields(entries)...), c.host, 80)
			return g
		}
		if got := grant(c.now).Keeps(grant(c.old), netip.MustParseAddr(c.to)); got != c.want {
			t.Errorf("%s at %s, %q to %q: %v", c.host, c.to, c.old, c.now, got)
		}
	}
}
