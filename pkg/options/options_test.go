package options

import (
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// clearAgentEnv sets the agent's variables to "", which kong reads as not set,
// so that those of the CI runner do not change a test.
func clearAgentEnv(t *testing.T) {
	t.Helper()
	for _, k := range []string{
		EnvInstallToken, EnvInstallTokenFile, EnvServerAddr, EnvDataDir,
		EnvServerKey, EnvTLSCA, EnvTLSCAFile, EnvJoinKey, EnvJoinKeyFile,
	} {
		t.Setenv(k, "")
	}
}

func TestParseArgs_RunWithPositionalToken(t *testing.T) {
	clearAgentEnv(t)
	opts, err := parseArgs([]string{"--server", "1.2.3.4:9443", "plt_abc.def"})
	if err != nil {
		t.Fatalf("parseArgs: %v", err)
	}
	if opts.Token != "plt_abc.def" {
		t.Fatalf("Token = %q", opts.Token)
	}
	if opts.RemoteHost != "1.2.3.4" || opts.RemotePort != 9443 {
		t.Fatalf("server = %s:%d", opts.RemoteHost, opts.RemotePort)
	}
}

func TestParseArgs_TokenFromEnv(t *testing.T) {
	clearAgentEnv(t)
	t.Setenv(EnvInstallToken, "plt_from_env.deadbeef")
	opts, err := parseArgs([]string{"--server", "h:1"})
	if err != nil {
		t.Fatalf("parseArgs: %v", err)
	}
	if opts.Token != "plt_from_env.deadbeef" {
		t.Fatalf("Token = %q", opts.Token)
	}
}

func TestCleanArgv_DropsDuplicateExePath(t *testing.T) {
	got := cleanArgv([]string{"/tmp/platypus-agent-abc", "/tmp/platypus-agent-abc"})
	if len(got) != 0 {
		t.Fatalf("duplicate argv not dropped: %q", got)
	}
	got = cleanArgv([]string{"/tmp/platypus-agent-abc", "/tmp/platypus-agent-abc", "--server", "h:1"})
	if len(got) != 2 || got[0] != "--server" || got[1] != "h:1" {
		t.Fatalf("unexpected argv after cleanup: %q", got)
	}
	got = cleanArgv([]string{"/tmp/platypus-agent-abc", "--server", "h:1"})
	if len(got) != 2 || got[0] != "--server" {
		t.Fatalf("normal argv altered: %q", got)
	}
}

func TestParseArgs_TokenFlag(t *testing.T) {
	clearAgentEnv(t)
	opts, err := parseArgs([]string{"--install-token", "plt_flag.token", "--server", "h:1"})
	if err != nil {
		t.Fatalf("parseArgs: %v", err)
	}
	if opts.Token != "plt_flag.token" {
		t.Fatalf("Token = %q", opts.Token)
	}
}

func TestParseArgs_EnvTokenWinsOverPositionalAlias(t *testing.T) {
	clearAgentEnv(t)
	t.Setenv(EnvInstallToken, "plt_from_env.deadbeef")
	opts, err := parseArgs([]string{"plt_from_arg.cafe"})
	if err != nil {
		t.Fatalf("parseArgs: %v", err)
	}
	if opts.Token != "plt_from_env.deadbeef" {
		t.Fatalf("Token = %q", opts.Token)
	}
}

func TestParseArgs_DuplicateExeArgvStillReadsEnvToken(t *testing.T) {
	clearAgentEnv(t)
	t.Setenv(EnvInstallToken, "plt_from_env.deadbeef")
	opts, err := parseArgs(cleanArgv([]string{"/tmp/platypus-agent-abc", "/tmp/platypus-agent-abc"}))
	if err != nil {
		t.Fatalf("parseArgs: %v", err)
	}
	if opts.Token != "plt_from_env.deadbeef" {
		t.Fatalf("Token = %q", opts.Token)
	}
}

func TestParseArgs_ServerFromEnv(t *testing.T) {
	clearAgentEnv(t)
	t.Setenv(EnvServerAddr, "10.0.0.1:13337")
	opts, err := parseArgs([]string{"plt_x.y"})
	if err != nil {
		t.Fatalf("parseArgs: %v", err)
	}
	if opts.RemoteHost != "10.0.0.1" || opts.RemotePort != 13337 {
		t.Fatalf("server = %s:%d", opts.RemoteHost, opts.RemotePort)
	}
}

// TestParseArgs_ServerFromTokenPrefix exercises the `host:port@token`
// shape — admins can paste one string from the install dialog and
// not bother with --server.
func TestParseArgs_ServerFromTokenPrefix(t *testing.T) {
	clearAgentEnv(t)
	opts, err := parseArgs([]string{"server.corp:9443@plt_abc.def"})
	if err != nil {
		t.Fatalf("parseArgs: %v", err)
	}
	if opts.RemoteHost != "server.corp" || opts.RemotePort != 9443 {
		t.Fatalf("server = %s:%d", opts.RemoteHost, opts.RemotePort)
	}
	if opts.Token != "plt_abc.def" {
		t.Fatalf("Token = %q (should not include the host:port prefix)", opts.Token)
	}
}

// TestParseArgs_FlagOverridesTokenPrefix: explicit --server wins
// over whatever the token's prefix says.
func TestParseArgs_FlagOverridesTokenPrefix(t *testing.T) {
	clearAgentEnv(t)
	opts, err := parseArgs([]string{"--server", "override:1234", "tok-server:9443@plt_a.b"})
	if err != nil {
		t.Fatalf("parseArgs: %v", err)
	}
	if opts.RemoteHost != "override" || opts.RemotePort != 1234 {
		t.Fatalf("flag override lost: server = %s:%d", opts.RemoteHost, opts.RemotePort)
	}
}

func TestParseArgs_ExtraPositional(t *testing.T) {
	clearAgentEnv(t)
	if _, err := parseArgs([]string{"plt_a.b", "garbage"}); err == nil {
		t.Fatal("want error on extra positional, got nil")
	}
}

// TestSplitTokenWithServer covers the parser helper directly: a
// well-formed prefix splits cleanly, a missing @ leaves the token
// untouched, and a malformed prefix degrades to the same.
func TestSplitTokenWithServer(t *testing.T) {
	t.Run("happy", func(t *testing.T) {
		h, p, tok, ok := splitTokenWithServer("h:8080@plt_x.y")
		if !ok || h != "h" || p != 8080 || tok != "plt_x.y" {
			t.Fatalf("h=%s p=%d tok=%q ok=%v", h, p, tok, ok)
		}
	})
	t.Run("no @", func(t *testing.T) {
		h, p, tok, ok := splitTokenWithServer("plt_x.y")
		if ok || h != "" || p != 0 || tok != "plt_x.y" {
			t.Fatalf("got h=%s p=%d tok=%q ok=%v", h, p, tok, ok)
		}
	})
	t.Run("malformed prefix", func(t *testing.T) {
		// Missing port — the parser shouldn't strip the @ in this
		// case because we can't safely use the prefix.
		h, p, tok, ok := splitTokenWithServer("hostonly@plt_x.y")
		if ok || tok != "hostonly@plt_x.y" {
			t.Fatalf("malformed should fall through: tok=%q ok=%v h=%s p=%d", tok, ok, h, p)
		}
	})
}

// The options of the mesh that is gone are still taken, and not shown.
func TestParseArgs_OldMeshOptions(t *testing.T) {
	clearAgentEnv(t)
	opts, err := parseArgs([]string{
		"--mesh-listen", "h:1", "--no-mesh-discovery", "--mesh-discovery-interval", "5",
		"--mesh-advertise", "h:1", "--peers", "a:1", "--peers", "b:2", "plt_x.y",
	})
	if err != nil {
		t.Fatalf("parseArgs: %v", err)
	}
	if opts.Token != "plt_x.y" {
		t.Fatalf("Token = %q", opts.Token)
	}
	want := []string{"--mesh-listen", "--mesh-discovery", "--mesh-discovery-interval", "--mesh-advertise", "--peers"}
	if !slices.Equal(opts.WithoutEffect, want) {
		t.Errorf("without effect: %q", opts.WithoutEffect)
	}
	if opts, err := parseArgs([]string{"--mesh-discovery=false"}); err != nil || !slices.Equal(opts.WithoutEffect, []string{"--mesh-discovery"}) {
		t.Fatalf("parseArgs: %+v, %v", opts, err)
	}
	if opts, err := parseArgs([]string{"plt_x.y"}); err != nil || opts.WithoutEffect != nil {
		t.Errorf("none given: %+v, %v", opts, err)
	}
}

// TestParseArgs_NoArgsAllowed: a re-run with persisted identity
// should be possible without any args.
func TestParseArgs_NoArgsAllowed(t *testing.T) {
	clearAgentEnv(t)
	opts, err := parseArgs(nil)
	if err != nil {
		t.Fatalf("parseArgs([]) should succeed for re-run with persisted identity: %v", err)
	}
	if opts.Token != "" {
		t.Fatalf("Token unexpectedly populated: %q", opts.Token)
	}
}

func TestParseArgs_TokenFromFile(t *testing.T) {
	clearAgentEnv(t)
	path := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(path, []byte("h:1@plt_from_file.cafe\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(EnvInstallTokenFile, path)
	opts, err := parseArgs(nil)
	if err != nil {
		t.Fatalf("parseArgs: %v", err)
	}
	if opts.Token != "plt_from_file.cafe" || opts.RemoteHost != "h" || opts.RemotePort != 1 {
		t.Fatalf("got token=%q server=%s:%d", opts.Token, opts.RemoteHost, opts.RemotePort)
	}
}

func TestParseArgs_TokenAndTokenFileConflict(t *testing.T) {
	clearAgentEnv(t)
	path := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(path, []byte("plt_a.b"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := parseArgs([]string{"--install-token-file", path, "--server", "h:1", "plt_c.d"})
	if err == nil || !strings.Contains(err.Error(), "both set") {
		t.Fatalf("want 'both set' error, got %v", err)
	}
}

func TestParseArgs_ServerKeyAndTLSCA(t *testing.T) {
	clearAgentEnv(t)
	pemBytes := "-----BEGIN CERTIFICATE-----\nAAAA\n-----END CERTIFICATE-----\n"
	opts, err := parseArgs([]string{
		"--server", "h:1", "--server-key", " abc ",
		"--tls-ca", base64.StdEncoding.EncodeToString([]byte(pemBytes)), "plt_x.y",
	})
	if err != nil {
		t.Fatalf("parseArgs: %v", err)
	}
	if opts.ServerKey != "abc" {
		t.Fatalf("ServerKey = %q", opts.ServerKey)
	}
	if string(opts.TLSCAPEM) != pemBytes {
		t.Fatalf("TLSCAPEM = %q", opts.TLSCAPEM)
	}
}

func TestParseArgs_TLSCAFile(t *testing.T) {
	clearAgentEnv(t)
	path := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(path, []byte("pem"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(EnvTLSCAFile, path)
	opts, err := parseArgs([]string{"plt_x.y"})
	if err != nil {
		t.Fatalf("parseArgs: %v", err)
	}
	if string(opts.TLSCAPEM) != "pem" {
		t.Fatalf("TLSCAPEM = %q", opts.TLSCAPEM)
	}
	if _, err := parseArgs([]string{"--tls-ca", "cGVt", "plt_x.y"}); err == nil {
		t.Fatal("--tls-ca with --tls-ca-file should fail")
	}
}

func TestParseArgs_TLSCABadBase64(t *testing.T) {
	clearAgentEnv(t)
	if _, err := parseArgs([]string{"--tls-ca", "!!!", "plt_x.y"}); err == nil {
		t.Fatal("bad base64 should fail")
	}
}

func TestMetricsListenLoopbackOnly(t *testing.T) {
	clearAgentEnv(t)
	t.Setenv("PLATYPUS_AGENT_METRICS_LISTEN", "")
	t.Setenv("PLATYPUS_AGENT_METRICS_ALLOW_REMOTE", "false")
	ok := [][]string{
		{},
		{"--metrics-listen", "127.0.0.1:9465"},
		{"--metrics-listen", "[::1]:9465"},
		{"--metrics-listen", "localhost:9465"},
		{"--metrics-listen", "0.0.0.0:9465", "--metrics-allow-remote"},
	}
	for _, argv := range ok {
		opts, err := parseArgs(argv)
		if err != nil {
			t.Errorf("%v: %v", argv, err)
			continue
		}
		if len(argv) > 1 && opts.MetricsListen != argv[1] {
			t.Errorf("%v: MetricsListen = %q", argv, opts.MetricsListen)
		}
	}
	for _, addr := range []string{"0.0.0.0:9465", ":9465", "10.1.2.3:9465", "[::]:9465"} {
		_, err := parseArgs([]string{"--metrics-listen", addr})
		if !errors.Is(err, ErrMetricsRemote) {
			t.Errorf("--metrics-listen %s: err = %v; want ErrMetricsRemote", addr, err)
		}
	}
	if _, err := parseArgs([]string{"--metrics-listen", "nonsense"}); err == nil {
		t.Error("--metrics-listen nonsense accepted")
	}
}

// The agent's Pyroscope push is opt-in, reads PLATYPUS_AGENT_*
// variables and validates like the server's.
func TestParseArgs_Pyroscope(t *testing.T) {
	clearAgentEnv(t)
	for _, k := range []string{"PLATYPUS_AGENT_PYROSCOPE_URL", "PLATYPUS_AGENT_PYROSCOPE_USER",
		"PLATYPUS_AGENT_PYROSCOPE_PASSWORD", "PLATYPUS_AGENT_PYROSCOPE_PASSWORD_FILE", "PLATYPUS_AGENT_PYROSCOPE_TENANT"} {
		t.Setenv(k, "")
	}
	opts, err := parseArgs([]string{"--server", "h:1", "tok"})
	if err != nil {
		t.Fatal(err)
	}
	if opts.Profiling.Enabled() {
		t.Error("agent profiling push on by default")
	}

	pw := filepath.Join(t.TempDir(), "pw")
	if err := os.WriteFile(pw, []byte("tok3n\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PLATYPUS_AGENT_PYROSCOPE_URL", "http://pyroscope:4040")
	t.Setenv("PLATYPUS_AGENT_PYROSCOPE_USER", "u")
	t.Setenv("PLATYPUS_AGENT_PYROSCOPE_PASSWORD_FILE", pw)
	opts, err = parseArgs([]string{"--server", "h:1", "tok"})
	if err != nil {
		t.Fatal(err)
	}
	if !opts.Profiling.Enabled() || opts.Profiling.Password != "tok3n" || opts.Profiling.User != "u" {
		t.Errorf("Profiling = %+v", opts.Profiling)
	}

	if _, err := parseArgs([]string{"--server", "h:1", "--pyroscope-url", "ftp://x", "tok"}); err == nil ||
		!strings.Contains(err.Error(), "PLATYPUS_AGENT_PYROSCOPE_URL") {
		t.Errorf("bad url: err = %v", err)
	}
}

func TestParseArgs_JoinKey(t *testing.T) {
	const key = "pjoin_eyJr"
	for name, c := range map[string]struct {
		env       string
		args      []string
		key, file string
		fails     bool
	}{
		"join KEY":            {args: []string{"join", key}, key: key},
		"options before":      {args: []string{"--data-dir", "/d", "join", key}, key: key},
		"the key alone":       {args: []string{key}, key: key},
		"option":              {args: []string{"--join-key", key}, key: key},
		"environment":         {env: "pjoin_env", key: "pjoin_env"},
		"arguments win":       {env: "pjoin_env", args: []string{"join", key}, key: key},
		"join with a file":    {args: []string{"join", "--join-key-file", "/no/such"}, file: "/no/such"}, // read when needed
		"join without a key":  {args: []string{"join"}, fails: true},
		"key and file":        {args: []string{"--join-key", key, "--join-key-file", "/f"}, fails: true},
		"with a token":        {args: []string{"join", key, "--install-token", "plt_a.b"}, fails: true},
		"token and something": {args: []string{"plt_a.b", key}, fails: true},
	} {
		t.Run(name, func(t *testing.T) {
			clearAgentEnv(t)
			t.Setenv(EnvJoinKey, c.env)
			opts, err := parseArgs(c.args)
			if (err != nil) != c.fails {
				t.Fatalf("error = %v", err)
			}
			if err == nil && (opts.JoinKey != c.key || opts.JoinKeyFile != c.file || opts.Token != "" || opts.Join != slices.Contains(c.args, "join")) {
				t.Errorf("key %q, file %q, token %q, join %v", opts.JoinKey, opts.JoinKeyFile, opts.Token, opts.Join)
			}
		})
	}
}
