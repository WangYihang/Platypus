package agent

import (
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/pkg/installbundle"
	"github.com/WangYihang/Platypus/pkg/options"
)

// TestExpandInstallBundle_HappyPath verifies the bundle expander
// rewrites Token / RemoteHost / RemotePort and fills the pinned server
// key and the extra TLS CA.
func TestExpandInstallBundle_HappyPath(t *testing.T) {
	wire, err := installbundle.Encode(installbundle.Bundle{
		Server:    "agent.corp:9443",
		PAT:       "plt_abc.def",
		ServerKey: "server-key-b64",
		TLSCAPEM:  "-----BEGIN CERTIFICATE-----\nfake\n-----END CERTIFICATE-----\n",
		ProjectID: "demo",
	})
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	opts := &options.Options{Token: wire}

	if err := expandInstallBundle(opts); err != nil {
		t.Fatalf("expandInstallBundle: %v", err)
	}
	if opts.Token != "plt_abc.def" {
		t.Errorf("Token = %q, want plt_abc.def", opts.Token)
	}
	if opts.RemoteHost != "agent.corp" || opts.RemotePort != 9443 {
		t.Errorf("server = %s:%d, want agent.corp:9443", opts.RemoteHost, opts.RemotePort)
	}
	if opts.ServerKey != "server-key-b64" {
		t.Errorf("ServerKey = %q", opts.ServerKey)
	}
	if !strings.HasPrefix(string(opts.TLSCAPEM), "-----BEGIN CERTIFICATE-----") {
		t.Errorf("TLS CA not surfaced: %q", string(opts.TLSCAPEM))
	}
}

// TestExpandInstallBundle_ExplicitFlagsWin: --server / --server-key on
// the CLI override the bundle's values. Use case: admin debugging a
// bundle generated against a different staging server.
func TestExpandInstallBundle_ExplicitFlagsWin(t *testing.T) {
	wire, _ := installbundle.Encode(installbundle.Bundle{
		Server:    "bundle.corp:1111",
		PAT:       "plt_x.y",
		ServerKey: "bundle-key",
	})
	opts := &options.Options{
		Token:      wire,
		RemoteHost: "override.corp",
		RemotePort: 2222,
		ServerKey:  "flag-key",
	}
	if err := expandInstallBundle(opts); err != nil {
		t.Fatalf("expandInstallBundle: %v", err)
	}
	if opts.RemoteHost != "override.corp" || opts.RemotePort != 2222 {
		t.Fatalf("flag override lost: server = %s:%d", opts.RemoteHost, opts.RemotePort)
	}
	if opts.ServerKey != "flag-key" {
		t.Fatalf("ServerKey = %q, want flag-key", opts.ServerKey)
	}
	if opts.TLSCAPEM != nil {
		t.Fatalf("TLSCAPEM = %q, want nil", opts.TLSCAPEM)
	}
}

// TestExpandInstallBundle_NonBundleNoOp: a plain `plt_` token leaves
// opts untouched.
func TestExpandInstallBundle_NonBundleNoOp(t *testing.T) {
	opts := &options.Options{
		Token:      "plt_x.y",
		RemoteHost: "h",
		RemotePort: 1,
	}
	if err := expandInstallBundle(opts); err != nil {
		t.Fatalf("expandInstallBundle: %v", err)
	}
	if opts.Token != "plt_x.y" || opts.RemoteHost != "h" || opts.RemotePort != 1 || opts.ServerKey != "" {
		t.Errorf("opts mutated: %+v", opts)
	}
}

// TestExpandInstallBundle_Malformed: a `pinst_` prefix that doesn't
// decode is a hard parse error so the user gets a contextual usage
// hint instead of a silent fallback to "no token".
func TestExpandInstallBundle_Malformed(t *testing.T) {
	opts := &options.Options{Token: "pinst_!!!notbase64"}
	if err := expandInstallBundle(opts); err == nil {
		t.Fatal("malformed bundle should error")
	}
}
