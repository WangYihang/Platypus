package lookonly

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/mod/semver"
	"gopkg.in/yaml.v3"

	"github.com/WangYihang/Platypus/internal/pluginbundle"
)

// Every plugin the look-only host may call must declare a version floor, so a
// plugin added to the allowlist is a conscious decision about which version was
// audited. Each floor must be a valid semver.
func TestVersionFloor_CoversAllowed(t *testing.T) {
	for _, id := range AllowedPluginIDs() {
		floor, ok := VersionFloor(id)
		if !ok {
			t.Errorf("allowed plugin %q has no version floor", id)
			continue
		}
		if !semver.IsValid("v" + floor) {
			t.Errorf("plugin %q has an invalid floor %q", id, floor)
		}
	}
	// No floor for a plugin that is not allowed (keeps the two lists in step).
	allowed := map[string]bool{}
	for _, id := range AllowedPluginIDs() {
		allowed[id] = true
	}
	for id := range versionFloors {
		if !allowed[id] {
			t.Errorf("floor for %q, which is not an allowed plugin", id)
		}
	}
}

// The embedded system plugins (the real repo versions) must each be at or above
// their floor, or a look-only host would refuse to run what ships with it.
func TestVersionFloor_EmbeddedMeetsFloor(t *testing.T) {
	manifests, err := filepath.Glob("../../server/sysplugins/embedded/system-plugins/*/*/plugin.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if len(manifests) == 0 {
		t.Fatal("no embedded system-plugin manifests found")
	}
	seen := 0
	for _, path := range manifests {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var m pluginbundle.Manifest
		if err := yaml.Unmarshal(b, &m); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		floor, ok := VersionFloor(m.ID)
		if !ok {
			continue // not an allowed look-only plugin
		}
		seen++
		if reason := VersionFloorRefusal(m.ID, m.Version); reason != "" {
			t.Errorf("%s: embedded version %q is below its floor %q: %s", m.ID, m.Version, floor, reason)
		}
	}
	if seen == 0 {
		t.Fatal("no embedded manifest matched an allowed plugin")
	}
}

func TestVersionFloorRefusal(t *testing.T) {
	const id = "com.platypus.sys-systemd-linux" // floor 1.0.0
	allow := []string{"1.0.0", "1.0.1", "1.2.0", "2.0.0"}
	for _, v := range allow {
		if VersionFloorRefusal(id, v) != "" {
			t.Errorf("version %q at/above the floor was refused", v)
		}
	}
	refuse := []string{"0.9.9", "0.1.0", "not-a-version", ""}
	for _, v := range refuse {
		if VersionFloorRefusal(id, v) == "" {
			t.Errorf("version %q below the floor or unparseable was allowed", v)
		}
	}
	// A plugin with no floor entry is not refused here (the allowlist decides).
	if VersionFloorRefusal("com.platypus.not-a-plugin", "0.0.1") != "" {
		t.Error("a plugin with no floor entry was refused by the floor check")
	}
}
