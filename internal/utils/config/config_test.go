package config_test

import (
	"errors"
	"net"
	"os"
	"testing"
	"time"

	"github.com/alecthomas/kong"

	"github.com/WangYihang/Platypus/internal/utils/config"
)

// testKEK is a well-formed (64 hex chars) KEK for tests.
const testKEK = "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f"

// parseFromEnv runs kong against a dummy argv ([] = no flags) with
// the supplied env, returning the populated Options + any error from
// PostParse. A valid PLATYPUS_CA_KEK is supplied unless env names a
// KEK source itself.
func parseFromEnv(t *testing.T, env map[string]string) (*config.Options, error) {
	t.Helper()
	if !hasKEKSource(env) {
		env = withEnv(env, "PLATYPUS_CA_KEK", testKEK)
	}
	return parseArgs(t, nil, env)
}

func hasKEKSource(env map[string]string) bool {
	for _, k := range []string{"PLATYPUS_CA_KEK", "PLATYPUS_CA_KEK_FILE", "PLATYPUS_DEV"} {
		if _, ok := env[k]; ok {
			return true
		}
	}
	return false
}

func withEnv(env map[string]string, k, v string) map[string]string {
	out := map[string]string{k: v}
	for kk, vv := range env {
		out[kk] = vv
	}
	return out
}

// parseArgs mirrors cmd/platypus-server's parseFlags: kong with the
// config-file resolver, then PostParse. Every PLATYPUS_* setting is
// unset first so the developer's shell can't leak into the test.
func parseArgs(t *testing.T, argv []string, env map[string]string) (*config.Options, error) {
	t.Helper()
	clearEnv(t)
	for k, v := range env {
		t.Setenv(k, v)
	}
	var opts config.Options
	parser, err := config.NewParser(&opts, kong.Vars{"version": "test"})
	if err != nil {
		t.Fatalf("NewParser: %v", err)
	}
	if _, err := parser.Parse(argv); err != nil {
		return &opts, err
	}
	if err := opts.PostParse(); err != nil {
		return &opts, err
	}
	return &opts, nil
}

// clearEnv unsets every env var Options reads, restoring them after
// the test. (t.Setenv(k, "") is not enough: kong treats an empty
// variable as set and would override defaults with "".)
func clearEnv(t *testing.T) {
	t.Helper()
	for _, f := range config.Fields(&config.Options{}) {
		t.Setenv(f.Env, "")
		_ = os.Unsetenv(f.Env)
	}
	t.Setenv("DO_NOT_TRACK", "")
}

// L0: nothing is required. A bare start derives --external-addr
// (<detected host>:9443) and --listen from it, and flags both defaults.
func TestParseDefaultsExternalAddr(t *testing.T) {
	opts, err := parseFromEnv(t, nil)
	if err != nil {
		t.Fatalf("parse with no env: %v", err)
	}
	host, port, err := net.SplitHostPort(opts.ExternalAddr)
	if err != nil || host == "" || port != config.DefaultPort {
		t.Fatalf("ExternalAddr = %q; want <host>:%s", opts.ExternalAddr, config.DefaultPort)
	}
	if !opts.ExternalAddrDefaulted() {
		t.Error("ExternalAddrDefaulted = false for a derived address")
	}
	if opts.Listen != "0.0.0.0:"+config.DefaultPort {
		t.Errorf("Listen = %q", opts.Listen)
	}
}

// With --listen the derived address is where the server listens.
func TestParseDefaultsExternalAddrFromListen(t *testing.T) {
	for listen, want := range map[string]string{
		"0.0.0.0:8443":    config.DetectHost() + ":8443",
		"[::]:8443":       config.DetectHost() + ":8443",
		":8443":           config.DetectHost() + ":8443",
		"127.0.0.1:19443": "127.0.0.1:19443",
		"0.0.0.0:0":       config.DetectHost() + ":" + config.DefaultPort,
	} {
		opts, err := parseFromEnv(t, map[string]string{"PLATYPUS_LISTEN": listen})
		if err != nil {
			t.Fatalf("%s: %v", listen, err)
		}
		if opts.ExternalAddr != want || opts.Listen != listen || !opts.ExternalAddrDefaulted() {
			t.Errorf("--listen %s: ExternalAddr = %q, Listen = %q; want %q", listen, opts.ExternalAddr, opts.Listen, want)
		}
	}
	if _, err := parseFromEnv(t, map[string]string{"PLATYPUS_LISTEN": "8443"}); err == nil {
		t.Error("--listen without a host and colon was accepted")
	}
}

// L1: minimal happy path — only external_addr set. Listen and
// data_dir come from defaults / derivations.
func TestParseMinimal(t *testing.T) {
	opts, err := parseFromEnv(t, map[string]string{
		"PLATYPUS_EXTERNAL_ADDR": "203.0.113.10:443",
	})
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if opts.ExternalAddr != "203.0.113.10:443" {
		t.Errorf("ExternalAddr = %q", opts.ExternalAddr)
	}
	if opts.DataDir != "./data" {
		t.Errorf("DataDir = %q; want ./data", opts.DataDir)
	}
	// Listen derives from external port when unset — same port both sides.
	wantListen := "0.0.0.0:443"
	if opts.Listen != wantListen {
		t.Errorf("Listen = %q; want %q", opts.Listen, wantListen)
	}
}

// L1: explicit --listen overrides the derive-from-external-port
// logic, so an operator behind a reverse proxy can bind 127.0.0.1:8000
// while announcing the public port to agents.
func TestParseListenOverride(t *testing.T) {
	opts, err := parseFromEnv(t, map[string]string{
		"PLATYPUS_EXTERNAL_ADDR": "203.0.113.10:443",
		"PLATYPUS_LISTEN":        "127.0.0.1:8000",
	})
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if opts.Listen != "127.0.0.1:8000" {
		t.Errorf("Listen = %q; want 127.0.0.1:8000", opts.Listen)
	}
}

// L2: derived paths all live under data_dir.
func TestDerivedPaths(t *testing.T) {
	opts, err := parseFromEnv(t, map[string]string{
		"PLATYPUS_EXTERNAL_ADDR": "x:443",
		"PLATYPUS_DATA_DIR":      "/var/lib/platypus",
	})
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	cases := []struct {
		got, want string
	}{
		{opts.DBPath(), "/var/lib/platypus/platypus.db"},
		{opts.RecordingDir(), "/var/lib/platypus/recordings"},
		{opts.CertPath(), "/var/lib/platypus/cert.pem"},
		{opts.KeyPath(), "/var/lib/platypus/key.pem"},
		{opts.CAKEKPath(), "/var/lib/platypus/ca.kek"},
		{opts.ReleasesDir(), "/var/lib/platypus/releases"},
	}
	for _, c := range cases {
		if c.got != c.want {
			t.Errorf("got %q; want %q", c.got, c.want)
		}
	}
}

// L2: external_addr without a port is rejected. Without a port the
// derived listen would be malformed and the cert SAN logic would
// have to guess — fail loudly instead.
func TestExternalAddrMustBeHostPort(t *testing.T) {
	_, err := parseFromEnv(t, map[string]string{
		"PLATYPUS_EXTERNAL_ADDR": "no-port-here",
	})
	if err == nil {
		t.Fatal("external_addr without :port should fail")
	}
	var addrErr *net.AddrError
	if errors.As(err, &addrErr) {
		// fine
		return
	}
}

// --agent-cert-ttl: 90 days by default, set by flag or env, and no
// shorter than an hour.
func TestAgentCertTTL(t *testing.T) {
	opts, err := parseFromEnv(t, nil)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if opts.AgentCertTTL != 90*24*time.Hour {
		t.Errorf("default AgentCertTTL = %s; want 2160h", opts.AgentCertTTL)
	}
	opts, err = parseFromEnv(t, map[string]string{"PLATYPUS_AGENT_CERT_TTL": "720h"})
	if err != nil || opts.AgentCertTTL != 720*time.Hour {
		t.Errorf("env AgentCertTTL = %s, %v; want 720h", opts.AgentCertTTL, err)
	}
	opts, err = parseArgs(t, []string{"--agent-cert-ttl=1h"}, map[string]string{"PLATYPUS_CA_KEK": testKEK})
	if err != nil || opts.AgentCertTTL != time.Hour {
		t.Errorf("flag AgentCertTTL = %s, %v; want 1h", opts.AgentCertTTL, err)
	}
	for _, v := range []string{"59m", "0s", "-1h"} {
		if _, err := parseFromEnv(t, map[string]string{"PLATYPUS_AGENT_CERT_TTL": v}); err == nil {
			t.Errorf("AgentCertTTL %s accepted; want at least 1h", v)
		}
	}
}

func TestUsageStatisticsCanBeSwitchedOff(t *testing.T) {
	for _, c := range []struct {
		argv []string
		env  map[string]string
		want bool
	}{
		{want: true},
		{env: map[string]string{"DO_NOT_TRACK": "0"}, want: true},
		{env: map[string]string{"DO_NOT_TRACK": "1"}},
		{env: map[string]string{"DO_NOT_TRACK": "true", "PLATYPUS_USAGE_STATISTICS": "true"}},
		{env: map[string]string{"PLATYPUS_USAGE_STATISTICS": "false"}},
		{argv: []string{"--no-usage-statistics"}},
	} {
		o, err := parseArgs(t, c.argv, withEnv(c.env, "PLATYPUS_CA_KEK", testKEK))
		if err != nil {
			t.Fatal(err)
		}
		if o.UsageStatistics != c.want {
			t.Errorf("%v %v: %v, want %v", c.argv, c.env, o.UsageStatistics, c.want)
		}
	}
}
