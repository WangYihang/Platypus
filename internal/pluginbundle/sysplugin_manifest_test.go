package pluginbundle_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/WangYihang/Platypus/internal/pluginbundle"
)

// TestSystemPluginLicenses: every system plugin is under the license of
// this repository, spelled as its SPDX identifier. Their texts can be installed.
func TestSystemPluginLicenses(t *testing.T) {
	files, err := filepath.Glob("../../plugins/system/*/plugin.yaml")
	if err != nil || len(files) == 0 {
		t.Fatalf("no manifests found: %v", err)
	}
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		m, err := pluginbundle.ParseManifest(raw)
		if err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		if m.License != "Apache-2.0" {
			t.Errorf("%s: license %q, want Apache-2.0", f, m.License)
		}
		if err := m.CheckTexts(); err != nil {
			t.Errorf("%s: %v", f, err)
		}
	}
}
