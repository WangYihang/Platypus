package pluginbundle

import (
	"strings"
	"testing"
)

const validManifest = `
api_version: 1
id: com.example.nginx-status
name: Nginx Status
version: 1.4.2
author: { name: Jane, email: jane@example.com }
license: Apache-2.0
runtime:
  type: wasm
  entry: nginx_status.wasm
  abi: extism/1
rpc:
  - name: nginx_status
    request:  { proto: NginxStatusRequest }
    response: { proto: NginxStatusResponse }
capabilities:
  exec:
    commands: [/usr/sbin/nginx]
  fs.read:
    paths: [/etc/nginx]
  kv: true
resources:
  max_memory_mb: 32
  max_invocation_ms: 5000
signature:
  algo: minisign-ed25519
  key_id: RWQTESTKEY00000000
  sig_file: nginx_status.wasm.minisig
`

func TestParseManifest_Happy(t *testing.T) {
	m, err := ParseManifest([]byte(validManifest))
	if err != nil {
		t.Fatalf("unexpected: %v", err)
	}
	if m.ID != "com.example.nginx-status" {
		t.Errorf("id = %q", m.ID)
	}
	if m.Version != "1.4.2" {
		t.Errorf("version = %q", m.Version)
	}
	if len(m.RPC) != 1 || m.RPC[0].Name != "nginx_status" {
		t.Errorf("rpc = %+v", m.RPC)
	}
	want := []CapabilityID{CapLog, CapKV, CapExec, CapFSRead}
	got := m.DeclaredCapabilities()
	if len(got) != len(want) {
		t.Fatalf("declared = %v, want %v", got, want)
	}
	for i, w := range want {
		if got[i] != w {
			t.Errorf("declared[%d] = %s, want %s", i, got[i], w)
		}
	}
}

func TestParseManifest_RejectsInvalid(t *testing.T) {
	cases := []struct {
		name string
		mut  func(string) string
		want string
	}{
		{"bad api_version", strReplace("api_version: 1", "api_version: 2"), "api_version=2"},
		{"bad id", strReplace("com.example.nginx-status", "Bad ID"), "is not a valid reverse-DNS"},
		{"bad version", strReplace("version: 1.4.2", "version: 1.4"), "not strict semver"},
		{"missing runtime entry", strReplace("entry: nginx_status.wasm", "entry: ''"), "runtime.entry is required"},
		{"path traversal in entry", strReplace("entry: nginx_status.wasm", "entry: ../foo.wasm"), "must be a plain filename"},
		{"bad abi", strReplace("abi: extism/1", "abi: extism/2"), "extism/1"},
		{"no rpc + no streams", strReplace("rpc:\n  - name: nginx_status\n    request:  { proto: NginxStatusRequest }\n    response: { proto: NginxStatusResponse }", "rpc: []"), "at least one rpc or streams entry is required"},
		{"exec without commands", strReplace("commands: [/usr/sbin/nginx]", "commands: []"), "exec set without any commands"},
		{"relative exec command", strReplace("commands: [/usr/sbin/nginx]", "commands: [nginx]"), "must be an absolute path"},
		{"oversize memory", strReplace("max_memory_mb: 32", "max_memory_mb: 4096"), "exceeds the 1024 MB ceiling"},
		{"missing timeout", strReplace("max_invocation_ms: 5000", "max_invocation_ms: 0"), "max_invocation_ms is required"},
		{"a stream of the host", strReplace("rpc:", "streams:\n  - {name: shell, stream_type: STREAM_TYPE_PROCESS_OPEN, host_handler: \"wasm:shell\"}\nrpc:"), "only for the plugins that come with Platypus"},
		{"missing sig algo", strReplace("algo: minisign-ed25519", "algo: pgp"), "minisign-ed25519"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			input := tc.mut(validManifest)
			_, err := ParseManifest([]byte(input))
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error = %v, want substring %q", err, tc.want)
			}
		})
	}
}

func TestParseManifest_Streams(t *testing.T) {
	for id, stream := range map[string]string{"com.example.nginx-status": "PLUGIN_STREAM", "com.platypus.sys-shell": "PROCESS_OPEN"} {
		in := strReplace("rpc:", "streams:\n  - {name: shell, stream_type: STREAM_TYPE_"+stream+", host_handler: \"wasm:shell\"}\nrpc:")(validManifest)
		if _, err := ParseManifest([]byte(strings.Replace(in, "com.example.nginx-status", id, 1))); err != nil {
			t.Errorf("%s: %v", id, err)
		}
	}
}

func TestValidateGranted(t *testing.T) {
	m, err := ParseManifest([]byte(validManifest))
	if err != nil {
		t.Fatalf("seed: %v", err)
	}
	cases := []struct {
		name    string
		granted []CapabilityID
		wantErr string
	}{
		{"all-declared", []CapabilityID{"kv", "exec", "fs.read"}, ""},
		{"unknown cap", []CapabilityID{"telekinesis"}, "unknown"},
		{"overgrant", []CapabilityID{"net.http"}, "not requested by manifest"},
		{"empty", nil, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := m.ValidateGranted(tc.granted)
			if tc.wantErr == "" {
				if err != nil {
					t.Errorf("unexpected: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("error = %v, want substring %q", err, tc.wantErr)
			}
		})
	}
}

func strReplace(old, new string) func(string) string {
	return func(in string) string { return strings.Replace(in, old, new, 1) }
}

func TestManifestFSWriteHomePaths(t *testing.T) {
	base := strings.Replace(validManifest, "capabilities:\n", "capabilities:\n  fs.write:\n    paths: [\""+`~/.platypus`+"\"]\n", 1)
	if _, err := ParseManifest([]byte(base)); err != nil {
		t.Fatalf("home-relative fs.write path rejected: %v", err)
	}
	bad := []string{"~", "~/", "~root/.x", "~/.platypus/../etc", "./relative"}
	for _, p := range bad {
		in := strings.Replace(validManifest, "capabilities:\n",
			"capabilities:\n  fs.write:\n    paths: [\""+p+"\"]\n", 1)
		if _, err := ParseManifest([]byte(in)); err == nil {
			t.Errorf("fs.write path %q was accepted", p)
		}
	}
}

func TestManifestFSReadHomePaths(t *testing.T) {
	base := strings.Replace(validManifest, "paths: [/etc/nginx]", "paths: [\"~/.platypus\"]", 1)
	if _, err := ParseManifest([]byte(base)); err != nil {
		t.Fatalf("home-relative fs.read path rejected: %v", err)
	}
	bad := []string{"~", "~/", "~root/.x", "~/.platypus/../etc", "./relative"}
	for _, p := range bad {
		in := strings.Replace(validManifest, "paths: [/etc/nginx]", "paths: [\""+p+"\"]", 1)
		if _, err := ParseManifest([]byte(in)); err == nil {
			t.Errorf("fs.read path %q was accepted", p)
		}
	}
}

func TestIsHomeRelativePath(t *testing.T) {
	cases := []struct {
		p    string
		want bool
	}{
		{"~/.platypus", true},
		{`~\.platypus`, true},
		{"~/a/b", true},
		{"~", false},
		{"~/", false},
		{"~user/x", false},
		{"~/../etc", false},
		{"~/a/../../b", false},
		{"relative/path", false},
		{"/abs/path", false},
	}
	for _, tc := range cases {
		if got := IsHomeRelativePath(tc.p); got != tc.want {
			t.Errorf("IsHomeRelativePath(%q) = %v, want %v", tc.p, got, tc.want)
		}
	}
}

// A server on Linux must accept Windows paths in a manifest, which
// filepath.IsAbs would not.
func TestIsAbsCrossPlatform(t *testing.T) {
	cases := []struct {
		p    string
		want bool
	}{
		{"/usr/bin/df", true},
		{"/", true},
		{"/proc", true},
		// Windows drive letter forms.
		{`C:\Windows\System32\powershell.exe`, true},
		{`c:\path\to\thing`, true},
		{"D:/forward/slash/works/too", true},
		// UNC.
		{`\\server\share\file.exe`, true},
		// Non-absolute / relative forms must reject.
		{"powershell.exe", false},
		{"../etc/passwd", false},
		{"./foo", false},
		{"", false},
		{"C:", false},    // missing root separator
		{"C:foo", false}, // drive-relative path, not absolute
		{`\single-back`, false},
	}
	for _, tc := range cases {
		t.Run(tc.p, func(t *testing.T) {
			if got := isAbsCrossPlatform(tc.p); got != tc.want {
				t.Errorf("isAbsCrossPlatform(%q) = %v, want %v", tc.p, got, tc.want)
			}
		})
	}
}

func TestManifestValidate_MaxInstancesCeiling(t *testing.T) {
	r := ManifestResources{MaxMemoryMB: 16, MaxInvocationMS: 1000, MaxInstances: MaxManifestInstances + 1}
	if errs := r.validate(); len(errs) != 1 {
		t.Errorf("validate() = %v; want the max_instances error", errs)
	}
	r.MaxInstances = 1
	if errs := r.validate(); len(errs) != 0 {
		t.Errorf("validate() = %v; want none", errs)
	}
}
