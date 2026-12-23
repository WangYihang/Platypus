package inventory

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/storage"
)

// TestRegistry_Complete: every registered kind has a policy switch, a
// default collector and its collectors among the held-back checks.
func TestRegistry_Complete(t *testing.T) {
	policyKinds := storage.InventoryPolicyKinds()
	for _, k := range registry {
		if !slices.Contains(policyKinds, k.Kind) {
			t.Errorf("%s has no inventory_policies switch", k.Kind)
		}
		if k.Plugins[""] == "" || k.Collect == nil {
			t.Errorf("%s needs a default plugin and a Collect", k.Kind)
		}
		for _, id := range k.Plugins {
			if !collectorPlugins[id] {
				t.Errorf("%s missing from collectorPlugins", id)
			}
		}
	}
	if !slices.Equal(Kinds, []string{storage.InventoryKindEnv, storage.InventoryKindHistory, storage.InventoryKindSSHAudit, storage.InventoryKindAuthEvents, storage.InventoryKindAutostart, storage.InventoryKindContainers, storage.InventoryKindCredentialFiles, storage.InventoryKindNetworkSecurity, storage.InventoryKindPackageAudit, storage.InventoryKindHardware, storage.InventoryKindDeveloperTools, storage.InventoryKindGitRepositories, storage.InventoryKindFileIntegrity}) {
		t.Fatalf("Kinds = %v", Kinds)
	}
	if PluginFor("nope", "linux") != "" {
		t.Fatal("unknown kind has a plugin")
	}
}

// A collector that panics counts as a failed collection of its kind.
func TestRefresh_PanicIsAFailedCollection(t *testing.T) {
	db, host := newInventoryTestDB(t)
	k := kindSpec(storage.InventoryKindEnv)
	collect := k.Collect
	t.Cleanup(func() { k.Collect = collect })
	k.Collect = func(context.Context, *core.AgentLinkService, *storage.DB, *storage.Host) ([]string, error) {
		var none *storage.Host
		return []string{none.ID}, nil
	}
	if err := Refresh(context.Background(), nil, db, host, k.Kind, storage.InventoryTriggerConnect); err == nil {
		t.Fatal("no error")
	}
	statuses, err := db.InventoryStatuses().ListByHost(context.Background(), host.ID)
	if err != nil || len(statuses) != 1 {
		t.Fatalf("statuses = %+v, %v", statuses, err)
	}
	if st := statuses[k.Kind]; st.ConsecutiveFailures != 1 || !strings.Contains(st.LastError, k.Kind) {
		t.Fatalf("status = %+v", st)
	}
}
