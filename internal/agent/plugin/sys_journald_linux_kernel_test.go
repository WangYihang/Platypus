//go:build linux

package plugin_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/WangYihang/Platypus/internal/pluginbundle"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// TestSysJournald_Kernel: with kernel only what the kernel logged comes
// back. It runs the build from source; versions before 1.1.0
// ignore the field.
func TestSysJournald_Kernel(t *testing.T) {
	const id = "com.platypus.sys-journald-linux"
	reg := installSourceInventoryPluginCaps(t, "sys-journald-linux", id, "sys_journald_linux.wasm", []pluginbundle.CapabilityID{"exec"})
	query := func(kernel bool) (programs, total int) {
		t.Helper()
		payload, _ := json.Marshal(map[string]any{"lines": 10_000, "kernel": kernel})
		resp := reg.Invoke(context.Background(), &v2pb.PluginCallRequest{PluginId: id, Method: "query", Payload: payload})
		var got struct {
			Entries []struct {
				PID uint32 `json:"pid"`
			} `json:"entries"`
			Error string `json:"error"`
		}
		if resp.GetError() != "" {
			t.Fatal(resp.GetError())
		}
		if err := json.Unmarshal(resp.GetPayload(), &got); err != nil {
			t.Fatal(err)
		}
		if got.Error != "" && !journalEnvErr(got.Error) {
			t.Fatal(got.Error)
		}
		for _, e := range got.Entries {
			if e.PID != 0 {
				programs++
			}
		}
		return programs, len(got.Entries)
	}
	programs, all := query(false)
	if programs == 0 || programs == all {
		t.Skipf("the journal has %d entries, %d of programs: nothing to tell apart", all, programs)
	}
	// Programs can write to the kernel's log too, as journald does.
	// Both may be cut at the limit, so only the share of programs tells.
	if kernelPrograms, kernel := query(true); kernel == 0 || kernelPrograms*all >= programs*kernel {
		t.Errorf("%d entries, %d of programs; all: %d and %d", kernel, kernelPrograms, all, programs)
	}
}
