package config_test

import (
	"strings"
	"testing"
)

// --trusted-proxy takes IPs and CIDR ranges; nothing is trusted by
// default, and a range that trusts every address is refused.
func TestTrustedProxies(t *testing.T) {
	opts, err := parseFromEnv(t, map[string]string{"PLATYPUS_EXTERNAL_ADDR": "platypus.example:9443"})
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(opts.TrustedProxies) != 0 {
		t.Fatalf("default trusted proxies = %v, want none", opts.TrustedProxies)
	}

	opts, err = parseFromEnv(t, map[string]string{
		"PLATYPUS_EXTERNAL_ADDR":   "platypus.example:9443",
		"PLATYPUS_TRUSTED_PROXIES": "10.0.0.0/8,192.0.2.7,fc00::/7",
	})
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if got := strings.Join(opts.TrustedProxies, ","); got != "10.0.0.0/8,192.0.2.7,fc00::/7" {
		t.Fatalf("trusted proxies = %q", got)
	}

	for _, bad := range []string{"not-an-ip", "10.0.0.0/33", "0.0.0.0/0", "::/0"} {
		_, err := parseFromEnv(t, map[string]string{
			"PLATYPUS_EXTERNAL_ADDR":   "platypus.example:9443",
			"PLATYPUS_TRUSTED_PROXIES": bad,
		})
		if err == nil || !strings.Contains(err.Error(), "--trusted-proxy") {
			t.Errorf("%q: err = %v, want a --trusted-proxy error", bad, err)
		}
	}
}
