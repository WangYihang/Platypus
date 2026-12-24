package operations

import (
	"testing"

	"github.com/WangYihang/Platypus/internal/pluginbundle"
)

// An approval covers the entries it showed, also of a family that is new or
// of an agent that reports no scopes, where Widened is empty.
func TestScopeChangeDigest_CoversEveryEntry(t *testing.T) {
	digest := func(path string) string {
		ch := ScopeChange{PluginID: "p", AddedFamilies: []string{"fs.read"}, Granted: []string{"fs.read"},
			Scopes: []pluginbundle.CapabilityScope{{Family: "fs.read", Paths: []string{path}}}}
		return ch.digest()
	}
	if digest("/etc/hostname") == digest("/etc") {
		t.Fatal("two builds that read different paths have one digest")
	}
}
