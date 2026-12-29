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

// The guard refuses a writing/connecting host function while the host is
// look-only and lets a reading one through. A command function (host_exec,
// host_command) it passes through either way: the command table, checked inside
// the handler, is what refuses a command there, not this guard. Once look-only
// is off, the guard gates nothing.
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
	if ran("host_fs_write") {
		t.Error("host_fs_write ran on a look-only host")
	}
	if !ran("host_fs_read") {
		t.Error("host_fs_read was blocked on a look-only host, but reading is what looking is")
	}
	// host_exec and host_command are not refused by the guard: the handler
	// checks the exact command against the command table (TestCheckExecCommand_*
	// in the lookonly package).
	if !ran("host_exec") {
		t.Error("host_exec was refused by the guard; the command table, not the guard, decides it")
	}
	if !ran("host_command") {
		t.Error("host_command was refused by the guard; the command table decides it")
	}

	lookonly.SetActive(false)
	if !ran("host_exec") {
		t.Error("host_exec was blocked when the host is not look-only")
	}
}
