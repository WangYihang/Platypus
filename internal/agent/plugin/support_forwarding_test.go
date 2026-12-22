package plugin

import (
	"slices"
	"testing"

	"github.com/WangYihang/Platypus/internal/plugincompat"
)

func TestDisableForwarding(t *testing.T) {
	if !slices.Contains(SupportedFeatures(), plugincompat.FeatureTCPConnect) {
		t.Fatal("not announced")
	}
	DisableForwarding()
	t.Cleanup(func() { noForwarding.Store(false) })
	if slices.Contains(SupportedFeatures(), plugincompat.FeatureTCPConnect) {
		t.Fatal("announced with --no-forwarding")
	}
}
