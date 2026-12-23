package plugin

import (
	"slices"
	"testing"

	"github.com/WangYihang/Platypus/internal/plugincompat"
)

func TestSetForwarding(t *testing.T) {
	if !slices.Contains(SupportedFeatures(), plugincompat.FeatureTCPConnect) {
		t.Fatal("not announced")
	}
	SetForwarding(false)
	t.Cleanup(func() { SetForwarding(true) })
	if slices.Contains(SupportedFeatures(), plugincompat.FeatureTCPConnect) {
		t.Fatal("announced with --no-forwarding")
	}
}
