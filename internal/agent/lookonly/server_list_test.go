package lookonly

import (
	"testing"

	"github.com/WangYihang/Platypus/internal/plugincompat"
)

// The server leaves out exactly the plugins that the gate takes no method of.
func TestServerKnowsRefusedPlugins(t *testing.T) {
	support := plugincompat.Resolve(&plugincompat.Advertisement{Features: []string{plugincompat.FeatureLookOnly}})
	for id := range allowedPluginMethods {
		if support.RefusesPlugin(id) {
			t.Errorf("%s is allowed, but the server leaves it out", id)
		}
	}
	for id := range refusedPluginMethods {
		if !PluginAllowed(id) && !support.RefusesPlugin(id) {
			t.Errorf("%s is refused, but the server sends it", id)
		}
	}
}
