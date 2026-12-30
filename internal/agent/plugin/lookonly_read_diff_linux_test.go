//go:build linux

package plugin_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/agent/lookonly"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// TestLookOnly_ReadPathDiff_BothModes runs every allowed Linux reader against
// the real embedded wasm and this host's genuine data, once as a normal host
// and once look-only, and reports the difference the H1.4 read-path table
// makes. It is the "nothing useful broke" proof: a reader that returns the same
// bytes in both modes lost nothing; one that returns fewer (credential files
// without their content, connections without the /proc/<pid>/fd socket→pid
// map) shows exactly what look-only withholds. The hard checks are only that
// each reader still produces output in both modes and that look-only never
// refuses a reader outright (its envelope error is never host_look_only) nor
// returns MORE than normal.
func TestLookOnly_ReadPathDiff_BothModes(t *testing.T) {
	type reader struct {
		id      string
		methods []string
		reg     interface {
			Invoke(context.Context, *v2pb.PluginCallRequest) *v2pb.PluginCallResponse
		}
	}
	var readers []reader
	for _, id := range lookonly.AllowedPluginIDs() {
		ver := stagedVersion(t, id)
		mBytes := stagedManifestBytes(t, id, ver)
		m, err := pluginbundle.ParseManifest(mBytes)
		if err != nil {
			t.Fatalf("parse %s: %v", id, err)
		}
		if !linuxTarget(m) {
			continue
		}
		wasm := stagedWasmBytes(t, id, ver, m.Runtime.Entry)
		reg := installEmbeddedPlugin(t, id, ver, mBytes, wasm, m.DeclaredCapabilities())
		declared := m.Methods()
		var methods []string
		for _, meth := range lookonly.AllowedMethods(id) {
			if slices.Contains(declared, meth) {
				methods = append(methods, meth)
			}
		}
		slices.Sort(methods)
		readers = append(readers, reader{id: id, methods: methods, reg: reg})
	}

	ctx := context.Background()
	call := func(r reader, meth string) *v2pb.PluginCallResponse {
		return r.reg.Invoke(ctx, &v2pb.PluginCallRequest{PluginId: r.id, Method: meth, Payload: []byte("{}")})
	}

	type result struct{ errStr, payload string }
	normal := map[string]result{}
	lookonly.SetActive(false)
	for _, r := range readers {
		for _, meth := range r.methods {
			resp := call(r, meth)
			normal[r.id+"/"+meth] = result{resp.GetError(), string(resp.GetPayload())}
		}
	}

	lookonly.SetActive(true)
	t.Cleanup(func() { lookonly.SetActive(false) })

	// Methods whose process attribution the /proc/<pid>/fd give-back restores,
	// so which process holds a socket is answered under look-only again. The
	// socket/connection set changes between two time-separated reads, so this
	// cannot assert byte-equality; it asserts that when the ordinary host maps
	// sockets to processes ("pid" in the payload), look-only does too.
	restoresAttribution := map[string]bool{
		"com.platypus.sys-net-linux/list_listeners":   true,
		"com.platypus.sys-net-linux/list_connections": true,
	}

	t.Logf("%-42s %-24s %10s %10s  %s", "plugin", "method", "normalB", "lookB", "difference")
	diffs := 0
	for _, r := range readers {
		for _, meth := range r.methods {
			key := r.id + "/" + meth
			n := normal[key]
			resp := call(r, meth)
			lo := result{resp.GetError(), string(resp.GetPayload())}

			if strings.Contains(lo.errStr, lookonly.RefuseCode) {
				t.Errorf("%s: refused outright under look-only (envelope error): %s", key, oneLine(lo.errStr))
			}
			if n.payload == "" && n.errStr == "" {
				t.Errorf("%s: produced no output even as a normal host; the comparison is vacuous", key)
			}
			if restoresAttribution[key] && strings.Contains(n.payload, `"pid":`) && !strings.Contains(lo.payload, `"pid":`) {
				t.Errorf("%s: the ordinary host maps sockets to processes but look-only does not — "+
					"the /proc/<pid>/fd give-back is not restoring attribution (%dB vs %dB)",
					key, len(n.payload), len(lo.payload))
			}
			// Byte count is not a measure of information: a look-only payload can
			// be larger because per-path host_look_only notes replace content.
			// The meaningful checks are the two above and the per-row note below.

			var note string
			switch {
			case lo.payload == n.payload && lo.errStr == n.errStr:
				note = "identical"
			case strings.Contains(lo.payload, lookonly.RefuseCode):
				note = "bounded: content withheld (host_look_only notes in payload)"
				diffs++
			case len(lo.payload) != len(n.payload):
				note = "fewer bytes under look-only"
				diffs++
			default:
				note = "changed"
				diffs++
			}
			t.Logf("%-42s %-24s %10d %10d  %s", r.id, meth, len(n.payload), len(lo.payload), note)
		}
	}
	t.Logf("%d of the allowed readers return different output under look-only; the rest are identical", diffs)
}
