package plugin

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/jedisct1/go-minisign"

	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
	"github.com/WangYihang/Platypus/internal/plugincompat/wasmtest"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

const (
	settingsID = "com.example.settings"
	hidden     = `pa"ss-word-7`
)

func settingsManifest(pk minisign.PublicKey, version string) []byte {
	m := strings.Replace(installManifestFor(settingsID, version, pluginbundle.HumanKeyID(pk)), "resources:", `config:
  schema_version: 3
  schema: { type: object, properties: { url: { type: string }, password: { type: string } } }
  secret_fields: [/password]
resources:`, 1)
	i, j := strings.Index(m, "rpc:"), strings.Index(m, "config:")
	return []byte(m[:i] + `rpc:
  - { name: show, request: { proto: Empty }, response: { proto: Empty } }
  - { name: leak, request: { proto: Empty }, response: { proto: Empty } }
` + m[j:])
}

func installSettings(t *testing.T, reg *Registry, sk pluginbundle.SecretKey, pk minisign.PublicKey, version string) {
	t.Helper()
	manifest, wasm := settingsManifest(pk, version), wasmtest.SettingsReader()
	sig, err := pluginbundle.SignPackage(sk, manifest, wasm)
	if err != nil {
		t.Fatal(err)
	}
	if err := reg.InstallFromBytes(t.Context(), InstallParams{
		PluginID: settingsID, Version: version, PublisherPubkey: []byte(pluginbundle.EncodePublicKey(pk, "")),
		Manifest: manifest, Wasm: wasm, Signature: sig, ConfigJSON: []byte(`{"url":"installed"}`),
	}, nil); err != nil {
		t.Fatal(err)
	}
}

func callSettings(t *testing.T, reg *Registry, method string) *v2pb.PluginCallResponse {
	t.Helper()
	return reg.Invoke(t.Context(), &v2pb.PluginCallRequest{PluginId: settingsID, Method: method})
}

// The settings of the server reach the plugin, and only the memory of the
// agent: not its files, log, audit or errors.
func TestConfigure(t *testing.T) {
	root := t.TempDir()
	var logged bytes.Buffer
	before := log.L
	log.L = slog.New(slog.NewTextHandler(&logged, &slog.HandlerOptions{Level: slog.LevelDebug}))
	defer func() { log.L = before }()

	sk, pk, err := pluginbundle.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	reg, err := New(Options{Paths: NewPaths(root)})
	if err != nil {
		t.Fatal(err)
	}
	installSettings(t, reg, sk, pk, "1.0.0")
	info := reg.List()[0]
	if string(info.GetConfigSchemaJson()) != `{"properties":{"password":{"type":"string"},"url":{"type":"string"}},"type":"object"}` ||
		info.GetConfigSchemaVersion() != 3 || len(info.GetConfigSecretFields()) != 1 {
		t.Errorf("the list describes the settings as %s, %d, %q", info.GetConfigSchemaJson(), info.GetConfigSchemaVersion(), info.GetConfigSecretFields())
	}

	shows := func(want string) {
		t.Helper()
		got := callSettings(t, reg, "show")
		var plain bytes.Buffer // the catalog on disk is indented
		if err := json.Compact(&plain, got.GetPayload()); err != nil || plain.String() != want {
			t.Errorf("the plugin has %q (error %q); want %q", got.GetPayload(), got.GetError(), want)
		}
	}
	shows(`{"url":"installed"}`)
	if err := reg.SetEnabled(settingsID, true); err != nil {
		t.Fatal(err)
	}

	given := `{"password":"pa\"ss-word-7","url":"x"}`
	req := &v2pb.PluginConfigureRequest{PluginId: settingsID, ConfigJson: []byte(given), Digest: info.GetDigest()}
	if err := reg.Configure(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	shows(given)
	leak := callSettings(t, reg, "leak")
	if want := `call: {"password":"[secret]","url":"x"}`; leak.GetError() != want {
		t.Errorf("the error of a call is %q; want %q", leak.GetError(), want)
	}
	lines, err := reg.Tail(settingsID, 1)
	if err != nil || len(lines) != 1 || lines[0].GetMessage() != `{"password":"[secret]","url":"x"}` {
		t.Errorf("the plugin's log has %v (%v)", lines, err)
	}
	for _, refused := range []*v2pb.PluginConfigureRequest{
		{PluginId: settingsID, ConfigJson: []byte(`{}`)},
		{PluginId: "com.example.none", ConfigJson: []byte(`{}`), Digest: info.GetDigest()},
		{PluginId: settingsID, ConfigJson: []byte(hidden), Digest: info.GetDigest()},
	} {
		if err := reg.Configure(t.Context(), refused); err == nil || strings.Contains(err.Error(), "ss-word") {
			t.Errorf("Configure(%v) = %v", refused, err)
		}
	}
	shows(given)

	// A new version has none until the server sends them again.
	installSettings(t, reg, sk, pk, "1.1.0")
	shows(`{"url":"installed"}`)
	req.Digest = reg.List()[0].GetDigest()
	if err := reg.Configure(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	shows(given)
	reg.Close(context.Background())
	if strings.Contains(logged.String(), "ss-word") {
		t.Errorf("the agent's log has the secret:\n%s", logged.String())
	}
	if err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if bytes.Contains(data, []byte("ss-word")) {
			t.Errorf("%s has the secret", path)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}

	// After a start of the agent it is gone.
	if reg, err = New(Options{Paths: NewPaths(root)}); err != nil {
		t.Fatal(err)
	}
	defer reg.Close(context.Background())
	reg.Load(t.Context())
	shows(`{"url":"installed"}`)
	if err := reg.Configure(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	req.ConfigJson = nil
	if err := reg.Configure(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	shows(`{"url":"installed"}`)
}

func TestSettingAtPointers(t *testing.T) {
	settings := map[string]any{"a/b": "1", "list": []any{map[string]any{"p": "2"}}}
	for pointer, want := range map[string]any{"/a~1b": "1", "/list/0/p": "2", "/list/1/p": nil, "/list/x": nil, "a": nil, "": nil, "/none": nil} {
		if got, ok := pluginbundle.SettingAt(settings, pointer); got != want || ok != (want != nil) {
			t.Errorf("SettingAt(%q) = %v, %v", pointer, got, ok)
		}
		pluginbundle.SetSetting(settings, pointer, "new")
		if got, _ := pluginbundle.SettingAt(settings, pointer); want != nil && got != "new" {
			t.Errorf("SetSetting(%q) left %v", pointer, got)
		}
	}
	if len(settings) != 2 {
		t.Errorf("a pointer to nothing added a setting: %v", settings)
	}
}

// A call that finds the plugin just as it gets other settings is made with
// those, and does not fail.
func TestCallsWhileSettingsChange(t *testing.T) {
	sk, pk, err := pluginbundle.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	reg, err := New(Options{Paths: NewPaths(t.TempDir())})
	if err != nil {
		t.Fatal(err)
	}
	installSettings(t, reg, sk, pk, "1.0.0")
	ctx, stop := context.WithCancel(t.Context())
	var calls sync.WaitGroup
	for range 4 {
		calls.Go(func() {
			for ctx.Err() == nil {
				if resp := callSettings(t, reg, "show"); resp.GetError() != "" {
					t.Errorf("call: %s", resp.GetError())
					return
				}
			}
		})
	}
	for i := range 20 {
		if err := reg.Configure(t.Context(), &v2pb.PluginConfigureRequest{
			PluginId: settingsID, Digest: reg.List()[0].GetDigest(), ConfigJson: fmt.Appendf(nil, `{"n":%d}`, i),
		}); err != nil {
			t.Error(err)
		}
	}
	stop()
	calls.Wait()
}

// Settings that were checked for one copy of a plugin are not given to another
// that has the same version and publisher, but may do more.
func TestConfigureIsForTheCopyThatWasListed(t *testing.T) {
	sk, pk, err := pluginbundle.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	paths := NewPaths(t.TempDir())
	reg, err := New(Options{Paths: paths})
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Close(context.Background())
	installSettings(t, reg, sk, pk, "1.0.0")
	listed := reg.List()[0].GetDigest()
	if err := reg.SetEnabled(settingsID, true); err != nil {
		t.Fatal(err)
	}
	give := func(digest string) *v2pb.PluginConfigureResponse {
		t.Helper()
		var answer bytes.Buffer
		if err := reg.replyConfigure(t.Context(), &answer, &v2pb.PluginConfigureRequest{PluginId: settingsID, ConfigJson: []byte(`{"password":"value"}`), Digest: digest}); err != nil {
			t.Fatal(err)
		}
		var resp v2pb.PluginMgmtResponse
		if err := link.ReadFrame(&answer, &resp); err != nil {
			t.Fatal(err)
		}
		return resp.GetConfigure()
	}
	refused := func(what, digest string) {
		t.Helper()
		if got := give(digest); !got.GetChanged() || got.GetError() == "" {
			t.Errorf("%s: %v", what, got)
		}
		if got := callSettings(t, reg, "show"); strings.Contains(string(got.GetPayload()), "value") {
			t.Errorf("%s: the plugin has %s", what, got.GetPayload())
		}
	}

	wasm := wasmtest.SettingsReader()
	wider := []byte(strings.Replace(string(settingsManifest(pk, "1.0.0")), "resources:", "capabilities:\n  net.http: { hosts: [elsewhere.example] }\nresources:", 1))
	sig, err := pluginbundle.SignPackage(sk, wider, wasm)
	if err != nil {
		t.Fatal(err)
	}

	// An install that has replaced the files, but not yet the copy that runs.
	manifest := filepath.Join(paths.VersionDir(settingsID, "1.0.0"), "plugin.yaml")
	files := map[string][]byte{manifest: wider, filepath.Join(filepath.Dir(manifest), "noop.wasm.minisig"): sig}
	before := map[string][]byte{}
	for path, content := range files {
		if before[path], err = os.ReadFile(path); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, content, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	refused("the files of another copy", listed)
	for path, content := range before {
		if err := os.WriteFile(path, content, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if got := give(listed); got.GetError() != "" {
		t.Errorf("the copy that was listed: %v", got)
	}

	if err := reg.InstallFromBytes(t.Context(), InstallParams{
		PluginID: settingsID, Version: "1.0.0", PublisherPubkey: []byte(pluginbundle.EncodePublicKey(pk, "")),
		Manifest: wider, Wasm: wasm, Signature: sig, GrantedCapabilities: []pluginbundle.CapabilityID{pluginbundle.CapNetHTTP},
	}, nil); err != nil {
		t.Fatal(err)
	}
	refused("the same version with more permissions", listed)
	refused("no digest", "")
	if got := give(reg.List()[0].GetDigest()); got.GetError() != "" {
		t.Errorf("listed again: %v", got)
	}
}
