package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/WangYihang/Platypus/internal/pluginbundle"
)

const installTestManifest = `api_version: 1
id: com.example.hello
name: Hello
version: 0.1.0
author: { name: Jane, email: jane@example.com }
license: MIT
runtime:
  type: wasm
  entry: hello.wasm
  abi: extism/1
rpc:
  - name: hello
    request: { proto: bytes }
    response: { proto: bytes }
capabilities:
  sysinfo: true
  fs.read:
    paths: [/etc]
resources:
  max_memory_mb: 16
  max_invocation_ms: 5000
signature:
  algo: minisign-ed25519
  key_id: KEYID
  sig_file: hello.wasm.minisig
`

// signedPluginDir writes a plugin directory signed with a fresh key:
// plugin.yaml, hello.wasm, hello.wasm.minisig and publisher.pub.
func signedPluginDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	sk, pk, err := pluginbundle.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	wasm := []byte("\x00asm-not-really")
	manifest := strings.Replace(installTestManifest, "KEYID", pluginbundle.HumanKeyID(pk), 1)
	sig, err := pluginbundle.SignPackage(sk, []byte(manifest), wasm)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"plugin.yaml":        manifest,
		"hello.wasm":         string(wasm),
		"hello.wasm.minisig": string(sig),
		"publisher.pub":      pluginbundle.EncodePublicKey(pk, ""),
	}
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// fakeServer answers the install route with status and reply, records
// the request body, and serves TLS with a CA written to caPath.
type fakeServer struct {
	*httptest.Server
	caPath string
	body   installBody
	calls  atomic.Int32
}

func newFakeServer(t *testing.T, status int, reply any) *fakeServer {
	t.Helper()
	fs := &fakeServer{}
	fs.Server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fs.calls.Add(1)
		if r.URL.Path != "/api/v1/projects/p1/agents/a1/plugins" || r.Header.Get("Authorization") != "Bearer pat_test" {
			http.Error(w, `{"error":"bad path or token"}`, http.StatusTeapot)
			return
		}
		_ = json.NewDecoder(r.Body).Decode(&fs.body)
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(reply)
	}))
	t.Cleanup(fs.Close)
	fs.caPath = filepath.Join(t.TempDir(), "ca.pem")
	pemBytes := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: fs.Certificate().Raw})
	if err := os.WriteFile(fs.caPath, pemBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	return fs
}

var installedReply = map[string]any{
	"status": "installed", "plugin_id": "com.example.hello", "version": "0.1.0",
	"progress": []map[string]string{{"phase": "PHASE_VERIFY_SIG"}, {"phase": "PHASE_INSTALLED"}},
}

func runInstall(t *testing.T, fs *fakeServer, grant string, paths ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	cmd := pluginInstallCmd{
		Server: fs.URL, Token: "pat_test", CA: fs.caPath, Project: "p1", Agent: "a1",
		Grant: grant, Timeout: 10e9, Paths: paths, out: &out,
	}
	err := cmd.Run(&runContext{Context: context.Background()})
	return out.String(), err
}

func TestPluginInstallDirGrantAll(t *testing.T) {
	dir := signedPluginDir(t)
	fs := newFakeServer(t, http.StatusOK, installedReply)
	out, err := runInstall(t, fs, "all", dir)
	if err != nil {
		t.Fatalf("install: %v\n%s", err, out)
	}
	if !strings.Contains(out, "Installed com.example.hello v0.1.0") {
		t.Errorf("output:\n%s", out)
	}
	want := func(name string) string {
		data, _ := os.ReadFile(filepath.Join(dir, name))
		return string(data)
	}
	b := fs.body
	if b.PluginID != "com.example.hello" || b.Version != "0.1.0" || b.PublisherPubkey != want("publisher.pub") {
		t.Errorf("body = %+v", b)
	}
	for field, name := range map[string]string{b.ManifestB64: "plugin.yaml", b.WasmB64: "hello.wasm", b.SignatureB64: "hello.wasm.minisig"} {
		if got, _ := base64.StdEncoding.DecodeString(field); string(got) != want(name) {
			t.Errorf("%s: body carries %q", name, got)
		}
	}
	if !reflect.DeepEqual(b.GrantedCapabilities, []string{"log", "sysinfo", "fs.read"}) {
		t.Errorf("granted = %v", b.GrantedCapabilities)
	}
}

func TestPluginInstallShowsFixedCommands(t *testing.T) {
	var out bytes.Buffer
	describeInstall(&out, &pluginBundle{Info: &pluginbundle.BundleInfo{Capabilities: []pluginbundle.CapabilityScope{
		{Family: "commands", Commands: []string{"one, as user root: /bin/a", "two, as user root: /bin/b"}},
	}}}, []string{"commands"})
	if want := "Commands   one, as user root: /bin/a\n           two, as user root: /bin/b\n"; !strings.Contains(out.String(), want) {
		t.Fatalf("out = %s", out.String())
	}
}

func TestPluginInstallFilesNoGrant(t *testing.T) {
	dir := signedPluginDir(t)
	fs := newFakeServer(t, http.StatusOK, installedReply)
	files := []string{"hello.wasm.minisig", "plugin.yaml", "publisher.pub", "hello.wasm"}
	for i, f := range files {
		files[i] = filepath.Join(dir, f)
	}
	out, err := runInstall(t, fs, "", files...)
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	if fs.body.GrantedCapabilities == nil || len(fs.body.GrantedCapabilities) != 0 {
		t.Errorf("granted = %#v, want empty", fs.body.GrantedCapabilities)
	}
	if !strings.Contains(out, "Granting   none") {
		t.Errorf("output does not say nothing is granted:\n%s", out)
	}
}

func TestPluginInstallGrantList(t *testing.T) {
	fs := newFakeServer(t, http.StatusOK, installedReply)
	if _, err := runInstall(t, fs, "fs.read, log", signedPluginDir(t)); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(fs.body.GrantedCapabilities, []string{"fs.read", "log"}) {
		t.Errorf("granted = %v", fs.body.GrantedCapabilities)
	}
	_, err := runInstall(t, fs, "exec", signedPluginDir(t))
	if err == nil || !strings.Contains(err.Error(), "does not request") {
		t.Errorf("--grant exec: err = %v", err)
	}
}

// Local refusals: nothing reaches the server.
func TestPluginInstallRefusesLocally(t *testing.T) {
	cases := map[string]func(dir string) []string{
		"tampered wasm": func(dir string) []string {
			_ = os.WriteFile(filepath.Join(dir, "hello.wasm"), []byte("changed"), 0o600)
			return []string{dir}
		},
		"no public key": func(dir string) []string {
			_ = os.Remove(filepath.Join(dir, "publisher.pub"))
			return []string{dir}
		},
		"other key": func(dir string) []string {
			_, pk, _ := pluginbundle.GenerateKeyPair()
			_ = os.WriteFile(filepath.Join(dir, "publisher.pub"), []byte(pluginbundle.EncodePublicKey(pk, "")), 0o600)
			return []string{dir}
		},
		"unknown file": func(dir string) []string { return []string{filepath.Join(dir, "README.md")} },
	}
	want := map[string]string{
		"tampered wasm": "signature check failed", "no public key": "--pubkey",
		"other key": "does not match the publisher public key", "unknown file": "not a plugin file",
	}
	for name, setup := range cases {
		fs := newFakeServer(t, http.StatusOK, installedReply)
		_, err := runInstall(t, fs, "", setup(signedPluginDir(t))...)
		if err == nil || !strings.Contains(err.Error(), want[name]) || fs.calls.Load() != 0 {
			t.Errorf("%s: err = %v, calls = %d", name, err, fs.calls.Load())
		}
	}
}

func TestPluginInstallServerErrors(t *testing.T) {
	cases := []struct {
		name   string
		status int
		reply  any
		want   string
	}{
		{"needs agent upgrade", http.StatusConflict,
			map[string]any{"error": "x", "code": "needs_agent_upgrade", "missing": []string{"host_fs_readlink"}},
			"agent is too old for this plugin (missing host_fs_readlink)"},
		{"unsupported", http.StatusConflict,
			map[string]any{"error": "x", "code": "unsupported_plugin", "missing": []string{"env.foo"}}, "imports env.foo"},
		{"untrusted publisher", http.StatusConflict,
			map[string]any{"error": "x", "code": "publisher_not_trusted", "key_id": "0123456789abcdef"},
			"does not trust publisher key 0123456789abcdef: ask a server admin"},
		{"server key conflict", http.StatusConflict,
			map[string]any{"error": "x", "code": "publisher_key_conflict", "key_id": "0123456789abcdef"},
			"already knows key id 0123456789abcdef with a different key"},
		{"forbidden", http.StatusForbidden, map[string]string{"error": "denied"}, "plugins:manage"},
		{"pin conflict", http.StatusOK, map[string]any{
			"status": "failed", "progress": []map[string]string{{
				"phase": "PHASE_FAILED", "error_code": "publisher_key_conflict", "error_message": "already pinned",
			}},
		}, "already trusts a different public key under this key id"},
		{"bad signature", http.StatusOK, map[string]any{
			"status": "failed", "progress": []map[string]string{{
				"phase": "PHASE_FAILED", "error_code": "signature_mismatch", "error_message": "invalid",
			}},
		}, "does not match the wasm"},
	}
	for _, tc := range cases {
		fs := newFakeServer(t, tc.status, tc.reply)
		_, err := runInstall(t, fs, "", signedPluginDir(t))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want %q", tc.name, err, tc.want)
		}
	}
}

func TestPluginInstallBadServerURL(t *testing.T) {
	fs := newFakeServer(t, http.StatusOK, installedReply)
	fs.URL = "not a url"
	if _, err := runInstall(t, fs, "", signedPluginDir(t)); err == nil || !strings.Contains(err.Error(), "--server") {
		t.Errorf("err = %v", err)
	}
}

// The token goes out only encrypted, or within this machine.
func TestServerURLIsEncrypted(t *testing.T) {
	for server, want := range map[string]bool{
		"https://platypus.example.com": true, "https://192.0.2.1:7331/": true,
		"http://localhost:7331": true, "http://127.0.0.1:7331": true, "http://[::1]:7331": true,
		"http://platypus.example.com": false, "http://192.0.2.1:7331": false, "http://localhost.example.com": false,
		"ftp://localhost": false, "platypus.example.com": false, "https://": false,
	} {
		if _, err := installURL(server, "p1", "a1"); (err == nil) != want {
			t.Errorf("%s: %v, want it accepted: %v", server, err, want)
		} else if err != nil && !strings.Contains(err.Error(), "https://") {
			t.Errorf("%s: the message does not say what to do: %v", server, err)
		}
	}
}

func TestRedirectStaysEncrypted(t *testing.T) {
	client, err := httpClient("")
	if err != nil {
		t.Fatal(err)
	}
	for to, want := range map[string]bool{"/there": true, "http://platypus.example.com/": false} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/" {
				http.Redirect(w, r, to, http.StatusTemporaryRedirect)
			}
		}))
		resp, err := client.Get(srv.URL)
		if err == nil {
			_ = resp.Body.Close()
		}
		if (err == nil) != want || (!want && !strings.Contains(err.Error(), "not encrypted")) {
			t.Errorf("a redirect to %s: %v, want it followed: %v", to, err, want)
		}
		srv.Close()
	}
}
