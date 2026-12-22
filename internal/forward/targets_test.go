package forward

import (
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
		"169.254.169.254:80", "169.254.0.0/20:80", "[fe80::/64]:80", "127.0.0.1:80", "[::1]:80", "[::ffff:10.0.0.1]:80",
		"[64:ff9b::a00:1]:80", "100.100.100.200:80", "[2002:a00:1::/48]:80",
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
