package inventory

import (
	"slices"
	"testing"

	"github.com/WangYihang/Platypus/internal/storage"
)

// defaultKinds are collected without a policy.
var defaultKinds = slices.DeleteFunc(slices.Clone(Kinds), storage.OptIn)

// TestRegistry_Complete: every registered kind has a policy switch, a
// default collector and its collectors among the held-back checks.
func TestRegistry_Complete(t *testing.T) {
	policyKinds := storage.InventoryPolicyKinds()
	for _, k := range registry {
		if !slices.Contains(policyKinds, k.Kind) {
			t.Errorf("%s has no inventory_policies switch", k.Kind)
		}
		asksAgent := auditKinds[k.Kind] != nil && auditKinds[k.Kind].fetch != nil
		if (k.Plugins[""] == "") != asksAgent || k.Collect == nil {
			t.Errorf("%s needs a Collect and either a default plugin or a fetch", k.Kind)
		}
		for _, id := range k.Plugins {
			if !collectorPlugins[id] {
				t.Errorf("%s missing from collectorPlugins", id)
			}
		}
	}
	if !slices.Equal(Kinds, []string{storage.InventoryKindEnv, storage.InventoryKindHistory, storage.InventoryKindSSHAudit, storage.InventoryKindAuthEvents, storage.InventoryKindAutostart, storage.InventoryKindContainers, storage.InventoryKindCredentialFiles, storage.InventoryKindNetworkSecurity, storage.InventoryKindPackageAudit, storage.InventoryKindHardware, storage.InventoryKindDeveloperTools, storage.InventoryKindGitRepositories, storage.InventoryKindNeighbours}) {
		t.Fatalf("Kinds = %v", Kinds)
	}
	if PluginFor("nope", "linux") != "" {
		t.Fatal("unknown kind has a plugin")
	}
}
