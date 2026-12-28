package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	agentplugin "github.com/WangYihang/Platypus/internal/agent/plugin"
	coreplugin "github.com/WangYihang/Platypus/internal/core/plugin"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
)

// scaffoldArgs centralises the non-interactive flag set used by the
// happy-path tests so the individual cases focus on what they're
// pinning rather than re-spelling defaults.
func scaffoldArgs(dir, id string) pluginNewCmd {
	return pluginNewCmd{
		Dir:          dir,
		ID:           id,
		Name:         "Smoke",
		Version:      "1.0.0",
		AuthorName:   "Tester",
		AuthorEmail:  "test@example.com",
		License:      "Apache-2.0",
		Description:  "Smoke-test plugin produced by the scaffolder TDD harness.",
		Capabilities: []string{"log", "sysinfo"},
		WithConfig:   true,
		Force:        false,
	}
}

func runScaffold(t *testing.T, c pluginNewCmd) {
	t.Helper()
	if err := c.Run(&runContext{Context: context.Background()}); err != nil {
		t.Fatalf("Run: %v", err)
	}
}

// TestPluginNew_GeneratesValidProject: the scaffolder produces a
// Rust project whose plugin.yaml round-trips through the actual
// manifest validator. If the validator accepts our scaffold, every
// author's first attempt will too — no surprise rejections after
// they've copy-pasted the build commands.
func TestPluginNew_GeneratesValidProject(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "smoke")
	runScaffold(t, scaffoldArgs(dir, "com.example.smoke"))

	for _, want := range []string{
		"plugin.yaml", "Cargo.toml", "src/lib.rs", "README.md", ".gitignore",
	} {
		if _, err := os.Stat(filepath.Join(dir, want)); err != nil {
			t.Fatalf("missing %s: %v", want, err)
		}
	}

	manifestBytes, err := os.ReadFile(filepath.Join(dir, "plugin.yaml"))
	if err != nil {
		t.Fatalf("read manifest: %v", err)
	}
	m, err := pluginbundle.ParseManifest(manifestBytes)
	if err != nil {
		t.Fatalf("scaffolded manifest fails validator: %v", err)
	}
	if len(m.RPC) != 1 || m.RPC[0].Name != "report" { // what the web UI shows as a page
		t.Errorf("methods: %+v", m.RPC)
	}
}

// The defaults of the generated config schema must validate against that
// schema, with the validator that an install uses.
func TestPluginNew_WithConfig_ProducesValidSchema(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "smoke")
	args := scaffoldArgs(dir, "com.example.smoke")
	args.WithConfig = true
	runScaffold(t, args)

	manifestBytes, _ := os.ReadFile(filepath.Join(dir, "plugin.yaml"))
	manifest, err := pluginbundle.ParseManifest(manifestBytes)
	if err != nil {
		t.Fatalf("parse manifest: %v", err)
	}
	if manifest.Config.Schema.IsZero() {
		t.Fatalf("with-config requested but schema absent in manifest")
	}
	// The defaults block (greeting + shout) re-rendered as a
	// resolved config must validate cleanly against the schema.
	defaults, err := json.Marshal(map[string]any{
		"greeting": "Hello",
		"shout":    false,
	})
	if err != nil {
		t.Fatalf("marshal defaults: %v", err)
	}
	if err := coreplugin.ValidateConfig(manifest, defaults, manifest.Config.SchemaVersion); err != nil {
		t.Fatalf("scaffolded config defaults fail validator: %v", err)
	}
}

// TestPluginNew_WithoutConfig_OmitsConfigBlock: when the author
// opts out of config, the generated manifest carries no `config:`
// block at all (the validator treats schema-absent as "no config
// allowed", which is the legacy posture every existing plugin
// matches).
func TestPluginNew_WithoutConfig_OmitsConfigBlock(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "smoke")
	args := scaffoldArgs(dir, "com.example.smoke")
	args.WithConfig = false
	runScaffold(t, args)

	manifestBytes, _ := os.ReadFile(filepath.Join(dir, "plugin.yaml"))
	manifest, err := pluginbundle.ParseManifest(manifestBytes)
	if err != nil {
		t.Fatalf("parse manifest: %v", err)
	}
	if !manifest.Config.Schema.IsZero() {
		t.Fatalf("--with-config=false but schema is present: %+v",
			manifest.Config)
	}
}

// Every capability the scaffolder lists gives a manifest that parses, with an
// allowlist that has a placeholder. `log` has none, as every plugin has it.
func TestPluginNew_WithCapabilities_RendersAllowlists(t *testing.T) {
	cases := []struct {
		family    string
		expectKey string // empty = skip key check (implicit cap)
	}{
		{"log", ""}, // implicit — no manifest entry expected
		{"kv", "kv"},
		{"sysinfo", "sysinfo"},
		{"exec", "exec"},
		{"commands", "commands"},
		{"fs.read", "fs.read"},
		{"fs.write", "fs.write"},
		{"net.http", "net.http"},
		{"process", "process"},
		{"net.dial", "net.dial"},
		{"net.listen", "net.listen"},
	}
	for _, c := range cases {
		t.Run(c.family, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "smoke")
			args := scaffoldArgs(dir, "com.example.smoke")
			args.Capabilities = []string{c.family}
			runScaffold(t, args)
			yaml, err := os.ReadFile(filepath.Join(dir, "plugin.yaml"))
			if err != nil {
				t.Fatalf("read manifest: %v", err)
			}
			if c.expectKey != "" && !strings.Contains(string(yaml), c.expectKey) {
				t.Fatalf("capability %q missing from manifest:\n%s",
					c.family, string(yaml))
			}
			if _, err := pluginbundle.ParseManifest(yaml); err != nil {
				t.Fatalf("manifest with %q fails validator: %v",
					c.family, err)
			}
		})
	}
}

// TestPluginNew_RefusesOverwrite: writing into a non-empty directory
// without --force is a hard refusal. The scaffolder is meant to
// bootstrap fresh projects; clobbering an in-flight one is the
// kind of error that ruins an author's morning.
func TestPluginNew_RefusesOverwrite(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "existing.txt"),
		[]byte("hello"), 0o644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	args := scaffoldArgs(dir, "com.example.smoke")
	if err := args.Run(&runContext{Context: context.Background()}); err == nil {
		t.Fatalf("expected refusal on non-empty dir, got nil")
	}
	// --force lets the author opt in.
	args.Force = true
	if err := args.Run(&runContext{Context: context.Background()}); err != nil {
		t.Fatalf("--force should succeed: %v", err)
	}
	// The pre-existing file is preserved (we add files, not nuke).
	if _, err := os.Stat(filepath.Join(dir, "existing.txt")); err != nil {
		t.Fatalf("--force should not delete pre-existing files: %v", err)
	}
}

// TestPluginNew_PluginIDValidation: a malformed id is rejected
// before any file is written. Pinning this stops a future "we'll
// just fix the id at write time" shortcut from silently producing
// invalid manifests.
func TestPluginNew_PluginIDValidation(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "smoke")
	cases := []string{
		"",                  // empty
		"NotLowercase",      // uppercase
		"missingdotsegment", // no dot
		".leadingdot.x",     // leading dot
		"trailing.dot.",     // trailing dot
		"two..dots.x",       // empty segment
	}
	for _, bad := range cases {
		t.Run(bad, func(t *testing.T) {
			args := scaffoldArgs(dir, bad)
			if err := args.Run(&runContext{Context: context.Background()}); err == nil {
				t.Fatalf("expected failure for id=%q", bad)
			}
			if _, err := os.Stat(dir); err == nil {
				t.Fatalf("dir should not exist after failed validation: id=%q", bad)
			}
		})
	}
}

// Every renderer registry has every capability. init() panics on that too, but
// here it fails in the tests and not on somebody's machine.
func TestPluginNew_CapabilityRegistries_CoverAllFamilies(t *testing.T) {
	registries := map[string]map[pluginbundle.CapabilityID]string{
		"capYAMLEntries":  capYAMLEntries,
		"capHints":        capHints,
		"capDescriptions": capDescriptions,
	}
	for name, m := range registries {
		for _, c := range pluginbundle.AllCapabilityIDs {
			if _, ok := m[c]; !ok {
				t.Errorf("registry %s missing capability %q",
					name, c)
			}
		}
	}
}

// The hints call host functions that the agent has.
func TestPluginNew_HintsNameHostFunctions(t *testing.T) {
	known := agentplugin.HostFunctionNames()
	for c, text := range capHints {
		for _, name := range regexp.MustCompile(`host_[a-z_]+|host::\w+`).FindAllString(text, -1) {
			if name != "host_fn" && !slices.Contains(known, name) {
				t.Errorf("%s: the agent has no %s", c, name)
			}
		}
	}
}

// An unknown capability fails before any file is written, and the error lists
// the valid ones.
func TestPluginNew_RejectsUnknownCapability(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "smoke")
	args := scaffoldArgs(dir, "com.example.smoke")
	args.Capabilities = []string{"log", "fs.write-but-typoed"}
	err := args.Run(&runContext{Context: context.Background()})
	if err == nil {
		t.Fatalf("expected unknown-capability rejection")
	}
	if !strings.Contains(err.Error(), "fs.write-but-typoed") {
		t.Fatalf("err should name the bad capability: %v", err)
	}
	if _, statErr := os.Stat(dir); statErr == nil {
		t.Fatalf("dir should not exist after capability rejection")
	}
}

// TestPluginNew_DefaultsDirToPluginID: when --dir is empty, the
// scaffolder picks a sane default (the rightmost segment of the
// reverse-DNS id, e.g. "com.example.my-plugin" → "./my-plugin").
// Mirrors `cargo new <name>` ergonomics.
func TestPluginNew_DefaultsDirToPluginID(t *testing.T) {
	prev, _ := os.Getwd()
	t.Cleanup(func() { _ = os.Chdir(prev) })
	tmp := t.TempDir()
	if err := os.Chdir(tmp); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	args := scaffoldArgs("", "com.example.my-plugin")
	runScaffold(t, args)
	if _, err := os.Stat(filepath.Join(tmp, "my-plugin", "plugin.yaml")); err != nil {
		t.Fatalf("default dir not used: %v", err)
	}
}
