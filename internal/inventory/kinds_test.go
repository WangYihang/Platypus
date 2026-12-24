package inventory

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/storage"
)

// defaultKinds are collected without a policy or a setting.
var defaultKinds = slices.DeleteFunc(slices.Clone(Kinds), func(kind string) bool {
	return storage.OptIn(kind) || kind == storage.InventoryKindVulnerabilities
})

// TestRegistry_Complete: every registered kind has a policy switch, a
// default collector and its collectors among the held-back checks.
func TestRegistry_Complete(t *testing.T) {
	policyKinds := storage.InventoryPolicyKinds()
	for _, k := range registry {
		if !slices.Contains(policyKinds, k.Kind) {
			t.Errorf("%s has no inventory_policies switch", k.Kind)
		}
		asksAgent := auditKinds[k.Kind] != nil && auditKinds[k.Kind].fetch != nil
		if k.Plugins[""] == "" && !asksAgent || k.Collect == nil {
			t.Errorf("%s needs a Collect and either a default plugin or a fetch", k.Kind)
		}
		for _, id := range k.Plugins {
			if !collectorPlugins[id] {
				t.Errorf("%s missing from collectorPlugins", id)
			}
		}
	}
	// The other way round too: a kind with a switch is collected. The
	// metrics have a loop of their own.
	registered := slices.Sorted(slices.Values(append(slices.Clone(Kinds), storage.PolicyKindMetrics)))
	if switches := slices.Sorted(slices.Values(policyKinds)); !slices.Equal(registered, switches) {
		t.Fatalf("Kinds = %v, switches for %v", registered, switches)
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

func TestDefaultPolicy_OnlyNeighboursAreOff(t *testing.T) {
	var none *storage.InventoryPolicy
	for _, kind := range Kinds {
		if on := none.On(kind); on != (kind != storage.InventoryKindNeighbours) {
			t.Errorf("%s is on without a policy: %v", kind, on)
		}
	}
	if !none.On(storage.InventoryKindFileIntegrity) {
		t.Error("file integrity is off without a policy")
	}
}
