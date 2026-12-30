package lookonly_test

import (
	"io/fs"
	"path"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/WangYihang/Platypus/internal/agent/lookonly"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
	"github.com/WangYihang/Platypus/internal/server/sysplugins"
)

// embeddedMethods reads every plugin.yaml the server ships and returns the
// (plugin id, method) pairs it declares. The exhaustiveness tests compare the
// look-only tables against this, the same source the server installs from.
func embeddedMethods(t *testing.T) map[string][]string {
	t.Helper()
	root := sysplugins.PrebuiltFS()
	out := map[string][]string{}
	err := fs.WalkDir(root, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || path.Base(p) != "plugin.yaml" {
			return nil
		}
		body, err := fs.ReadFile(root, p)
		if err != nil {
			return err
		}
		var m pluginbundle.Manifest
		if err := yaml.Unmarshal(body, &m); err != nil {
			t.Fatalf("parse %s: %v", p, err)
		}
		if m.ID == "" {
			t.Fatalf("%s has no id", p)
		}
		out[m.ID] = m.Methods()
		return nil
	})
	if err != nil {
		t.Fatalf("walk embedded plugins: %v", err)
	}
	if len(out) == 0 {
		t.Fatal("no embedded plugins found; the test cannot prove anything")
	}
	return out
}

// TestPluginMethods_Exhaustive fails for a method of an embedded Platypus
// plugin that the look-only gate neither allows nor explicitly refuses, so a
// method a plugin gains is a deliberate choice in the table, not an oversight
// that quietly becomes reachable (docs/design/look-only.md, "Tests").
func TestPluginMethods_Exhaustive(t *testing.T) {
	for id, methods := range embeddedMethods(t) {
		if !strings.HasPrefix(id, "com.platypus.") {
			continue // only Platypus plugins are ever on the list
		}
		for _, method := range methods {
			if !lookonly.MethodClassified(id, method) {
				t.Errorf("plugin %s method %q is not classified by the look-only gate; "+
					"add it to allowedPluginMethods or refusedPluginMethods", id, method)
			}
		}
	}
}

// TestPluginTables_NoPhantoms fails if the look-only tables name a plugin or
// method that no embedded plugin declares — a typo in a plugin id or method
// would otherwise silently allow or refuse nothing.
func TestPluginTables_NoPhantoms(t *testing.T) {
	real := embeddedMethods(t)
	has := func(id, method string) bool {
		for _, m := range real[id] {
			if m == method {
				return true
			}
		}
		return false
	}
	for _, id := range lookonly.AllowedPluginIDs() {
		for _, method := range lookonly.AllowedMethods(id) {
			if !has(id, method) {
				t.Errorf("allowedPluginMethods names %s/%q, which no embedded plugin declares", id, method)
			}
		}
	}
	for _, id := range lookonly.RefusedPluginIDs() {
		for _, method := range lookonly.RefusedMethods(id) {
			if !has(id, method) {
				t.Errorf("refusedPluginMethods names %s/%q, which no embedded plugin declares", id, method)
			}
		}
	}
}
