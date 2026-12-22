package mcpserver

import (
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// TestPresets pins what each preset gives an AI agent. It fails when a new
// tool needs a new permission: decide whether the preset may have it, as
// people who chose the preset did not agree to it, and update the test.
func TestPresets(t *testing.T) {
	want := map[string][]string{
		PresetLook: {"hosts:read"},
		PresetRead: {"files:read", "hosts:read", "inventory:history", "inventory:read", "plugins:read"},
		PresetRun:  {"files:read", "hosts:exec", "hosts:read", "inventory:history", "inventory:read", "plugins:read"},
	}
	got := Presets(testOps(t))
	if len(got) != len(want) {
		t.Fatalf("%d presets, want %d", len(got), len(want))
	}
	for _, p := range got {
		slices.Sort(p.Scopes)
		if !slices.Equal(p.Scopes, want[p.ID]) {
			t.Errorf("%s: %v, want %v", p.ID, p.Scopes, want[p.ID])
		}
	}
}

func TestPermissions(t *testing.T) {
	ops := testOps(t)
	gates := map[string]string{
		"hosts:exec": "--mcp-allow-exec", "inventory:refresh": actionsGate, "rpc:invoke": actionsGate, "inventory:secrets": secretsGate,
	}
	on := map[string]bool{"hosts:exec": true}
	seen := map[string]bool{}
	for _, p := range Permissions(ops, Options{AllowExec: true}) {
		if seen[p.Slug] {
			t.Errorf("%s twice", p.Slug)
		}
		seen[p.Slug] = true
		if p.Setting != gates[p.Slug] {
			t.Errorf("%s: setting %q, want %q", p.Slug, p.Setting, gates[p.Slug])
		}
		if want := p.Setting == "" || on[p.Slug]; p.On != want {
			t.Errorf("%s: on = %v, want %v", p.Slug, p.On, want)
		}
	}
	for slug := range gates {
		if !seen[slug] {
			t.Errorf("%s missing", slug)
		}
	}
	if seen["authenticated"] {
		t.Error("authenticated is no permission a token can have")
	}
}

func TestClientName(t *testing.T) {
	for _, tc := range []struct {
		info *mcp.Implementation
		want string
	}{
		{nil, ""},
		{&mcp.Implementation{Version: "1"}, ""},
		{&mcp.Implementation{Name: "claude-code", Version: "2.1.355"}, "claude-code/2.1.355"},
		{&mcp.Implementation{Name: "bare"}, "bare"},
		{&mcp.Implementation{Name: "a\x1b[31m\nb"}, "a[31mb"},
		{&mcp.Implementation{Name: strings.Repeat("é", 500)}, strings.Repeat("é", maxClientName)},
	} {
		if got := clientName(tc.info); got != tc.want {
			t.Errorf("clientName(%+v) = %q, want %q", tc.info, got, tc.want)
		}
	}
}
