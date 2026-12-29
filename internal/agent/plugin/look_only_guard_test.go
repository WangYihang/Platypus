package plugin

import (
	"context"
	"testing"

	extism "github.com/extism/go-sdk"

	"github.com/WangYihang/Platypus/internal/agent/lookonly"
)

// Every host function the agent builds must have a look-only verdict, and the
// verdict table must name no host function that does not exist — so a host
// function added later is a deliberate look-only decision, not an oversight
// (an unclassified one is refused, but silently, which this test prevents).
func TestLookOnly_HostFuncsClassified(t *testing.T) {
	built := map[string]bool{}
	for _, hf := range (&pluginCtx{}).buildHostFunctions() {
		built[hf.Name] = true
		if _, known := lookonly.HostFuncVerdict(hf.Name); !known {
			t.Errorf("host function %q has no look-only verdict", hf.Name)
		}
	}
	for _, name := range lookonly.HostFuncNames() {
		if !built[name] {
			t.Errorf("look-only classifies %q, but no host function has that name", name)
		}
	}
}

// The guard refuses a running/writing/connecting host function while the host
// is look-only, lets a reading one through, and stops gating once look-only is
// off.
func TestLookOnly_HostFuncGuard(t *testing.T) {
	t.Cleanup(func() { lookonly.SetActive(false) })
	ran := func(name string) bool {
		got := false
		m := func(*pluginCtx, context.Context, *extism.CurrentPlugin, []uint64) { got = true }
		func() {
			defer func() { _ = recover() }() // returnEnvelope writes to a nil plugin; the refusal is what we test
			lookOnlyGuard(name, m)(nil, context.Background(), nil, make([]uint64, 1))
		}()
		return got
	}

	lookonly.SetActive(true)
	if ran("host_exec") {
		t.Error("host_exec ran on a look-only host")
	}
	if ran("host_fs_write") {
		t.Error("host_fs_write ran on a look-only host")
	}
	if !ran("host_fs_read") {
		t.Error("host_fs_read was blocked on a look-only host, but reading is what looking is")
	}

	lookonly.SetActive(false)
	if !ran("host_exec") {
		t.Error("host_exec was blocked when the host is not look-only")
	}
}
