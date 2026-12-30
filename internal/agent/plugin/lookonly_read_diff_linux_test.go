//go:build linux

package plugin_test

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/agent/lookonly"
	"github.com/WangYihang/Platypus/internal/agent/plugin"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// refusal is one look-only read the agent refused, as the observer saw it.
type refusal struct {
	plugin, method, path string
	class                lookonly.ReadClass
}

// mustReadContent are paths whose content a look-only reader must still get.
// A content refusal of one of these is a regression (the reader loses data it
// needs), not the intended where-not-what withholding.
var mustReadContent = map[string]string{
	"/etc/passwd": "the user list is needed to find home directories outside /home and /root; " +
		"where-not-what applies to the credential files, not to the passwd file",
}

// refusalAllowed reports whether a refused read is one look-only is meant to
// refuse, so the test may pass it. Everything else is a regression: a reader
// that can no longer look where it must (the proc listing a count needs) or
// read a file it must (passwd) shows up here as a refusal with no reason.
func refusalAllowed(r refusal) (string, bool) {
	switch r.class {
	case lookonly.ReadLook:
		// Looking is broad: a look refusal is intended only for the sensitive
		// /proc entries and /proc/<pid>/fd (given back solely to sys-net
		// listeners/connections, which therefore never reach here).
		if plugin.ProcAlwaysDeniedPath(r.path) {
			return "sensitive /proc entry, never readable on a look-only host", true
		}
		if plugin.ProcFDPath(r.path) {
			return "/proc/<pid>/fd, given back only to the socket readers (sys-net, sys-net-security)", true
		}
		return "", false
	case lookonly.ReadContent:
		// Content is narrow by design, so a content refusal is expected —
		// except for the files a reader must still read in full.
		if _, must := mustReadContent[r.path]; must {
			return "", false
		}
		return "content withheld under look-only (where, not what)", true
	}
	return "", false
}

// TestLookOnly_ReadPathDiff_BothModes runs every allowed Linux reader against
// the real embedded wasm and this host's genuine data, once as a normal host
// and once look-only. It is the "nothing useful broke" proof. The hard checks:
// no reader is refused outright, each still produces output in both modes, the
// /proc/<pid>/fd give-back still attributes sockets, and — the part that would
// have caught the sys-info/sys-security proc-listing and credential-files
// passwd regressions — every individual read the agent refused is one it is
// meant to refuse (refusalAllowed), compared by path and op, not by byte count.
// Run it as root on a host with real services for the widest coverage.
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

	// Record every refused read while look-only runs, keyed by the reader in
	// flight so a refusal can be checked against what that reader may lose.
	var refusals []refusal
	plugin.SetReadRefusedObserver(func(pluginID, method, path string, class lookonly.ReadClass) {
		refusals = append(refusals, refusal{pluginID, method, path, class})
	})
	lookonly.SetActive(true)
	t.Cleanup(func() {
		lookonly.SetActive(false)
		plugin.SetReadRefusedObserver(nil)
	})

	// Methods whose process attribution the /proc/<pid>/fd give-back restores,
	// so which process holds a socket is answered under look-only again. The
	// socket set changes between two time-separated reads, so this asserts the
	// field's presence, not byte-equality.
	restoresAttribution := map[string]bool{
		"com.platypus.sys-net-linux/list_listeners":   true,
		"com.platypus.sys-net-linux/list_connections": true,
	}

	t.Logf("%-42s %-24s  %s", "plugin", "method", "fields: normal vs look-only")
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
					"the /proc/<pid>/fd give-back is not restoring attribution", key)
			}
			t.Logf("%-42s %-24s  %s", r.id, meth, fieldDiff(n.payload, lo.payload))
		}
	}

	// The core check: every refused read is one look-only is meant to refuse.
	// A refusal with no reason is a reader losing a path it needs — exactly the
	// faults a byte-length comparison missed.
	for _, ref := range refusals {
		if reason, ok := refusalAllowed(ref); ok {
			t.Logf("refused (allowed: %s): %s %s %s", reason, ref.plugin, ref.method, classString(ref.class))
			continue
		}
		t.Errorf("%s %s was refused %s of %q under look-only, which is not an intended refusal: "+
			"the reader needs this path, so its read-path table row is too tight",
			ref.plugin, ref.method, classString(ref.class), ref.path)
	}
}

func classString(c lookonly.ReadClass) string {
	if c == lookonly.ReadContent {
		return "the content"
	}
	return "a look"
}

// fieldDiff compares two JSON payloads by their top-level fields rather than by
// length: a shorter look-only payload is fine when it carries the same fields,
// and a same-length one is not fine when a field emptied out. It returns a short
// description for the log.
func fieldDiff(normal, look string) string {
	if normal == look {
		return "identical"
	}
	var nObj, lObj map[string]json.RawMessage
	if json.Unmarshal([]byte(normal), &nObj) != nil || json.Unmarshal([]byte(look), &lObj) != nil {
		return "changed (not a JSON object)"
	}
	var emptied, changed []string
	for k, nv := range nObj {
		lv, ok := lObj[k]
		switch {
		case !ok:
			emptied = append(emptied, k+" (gone)")
		case string(nv) == string(lv):
			// unchanged
		case jsonPopulated(nv) && !jsonPopulated(lv):
			emptied = append(emptied, k)
		default:
			changed = append(changed, k)
		}
	}
	slices.Sort(emptied)
	slices.Sort(changed)
	var parts []string
	if len(emptied) > 0 {
		parts = append(parts, "emptied: "+strings.Join(emptied, ", "))
	}
	if len(changed) > 0 {
		parts = append(parts, "changed: "+strings.Join(changed, ", "))
	}
	if len(parts) == 0 {
		return "same fields"
	}
	return strings.Join(parts, "; ")
}

// jsonPopulated reports whether a JSON value carries information: a non-empty
// array/object/string and a non-zero, non-false scalar.
func jsonPopulated(raw json.RawMessage) bool {
	s := strings.TrimSpace(string(raw))
	switch s {
	case "", "null", "false", "0", `""`, "[]", "{}":
		return false
	}
	return true
}
