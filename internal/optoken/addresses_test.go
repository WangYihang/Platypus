package optoken

import "testing"

func TestAllowsFrom(t *testing.T) {
	office := []string{"203.0.113.0/24", "198.51.100.7", "2001:db8::/32"}
	for client, want := range map[string]bool{
		"203.0.113.9": true, "::ffff:203.0.113.9": true, "203.0.114.9": false,
		"198.51.100.7": true, "198.51.100.8": false,
		"2001:db8:1::1": true, "2001:db9::1": false, "2001:db8::1%eth0": true,
		"": false, "@": false, "203.0.113.9:80": false,
	} {
		if got := AllowsFrom(office, client); got != want {
			t.Errorf("%q: %v", client, got)
		}
		if !AllowsFrom(nil, client) {
			t.Errorf("%q: refused without addresses", client)
		}
		if AllowsFrom([]string{"nonsense"}, client) {
			t.Errorf("%q: an entry that cannot be read let it in", client)
		}
	}
}

func TestParseAddress(t *testing.T) {
	for s, want := range map[string]bool{
		"203.0.113.7": true, "203.0.113.0/24": true, "::1": true, "2001:db8::/32": true, "0.0.0.0/0": true,
		"": false, "203.0.113.0/33": false, "203.0.113": false, "example.com": false, "fe80::1%eth0": false,
		"::ffff:203.0.113.7": false, "::ffff:203.0.113.0/120": false, "203.0.113.0-203.0.113.9": false, " 203.0.113.7": false,
	} {
		if _, ok := ParseAddress(s); ok != want {
			t.Errorf("%q: %v", s, ok)
		}
	}
}
