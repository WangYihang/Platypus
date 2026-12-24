package plugin_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/agent/plugin"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// stagedSystemRoot has the system plugins that the server embeds. Stage them
// again with `go run ./scripts/stage_system_plugins` after a change of the
// Rust source.
const stagedSystemRoot = "../../../internal/server/sysplugins/embedded/system-plugins"

// stagedVersion returns the one version staged for pluginID, so tests
// follow version bumps instead of hard-coding them. The staging helper
// prunes superseded versions, so more than one directory means the
// tree is stale.
func stagedVersion(t *testing.T, pluginID string) string {
	t.Helper()
	dir := filepath.Join(stagedSystemRoot, pluginID)
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("staged plugin %s missing (%v) — run `go run ./scripts/stage_system_plugins` from the repo root", dir, err)
	}
	var versions []string
	for _, e := range entries {
		if e.IsDir() {
			versions = append(versions, e.Name())
		}
	}
	if len(versions) != 1 {
		t.Fatalf("staged plugin %s has versions %v, want exactly one — re-run `go run ./scripts/stage_system_plugins`", dir, versions)
	}
	return versions[0]
}

// stagedWasmBytes reads the .wasm artefact for the given (plugin id,
// version, entry) tuple. Calls t.Fatalf with a stage-helper hint on
// missing files — silent skip on missing wasm hides a real bug
// (forgot to run the staging helper after a rust change).
func stagedWasmBytes(t *testing.T, pluginID, version, entry string) []byte {
	t.Helper()
	p := filepath.Join(stagedSystemRoot, pluginID, version, entry)
	data, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("staged wasm %s missing (%v) — run `go run ./scripts/stage_system_plugins` from the repo root", p, err)
	}
	return data
}

// stagedManifestBytes is the sibling for plugin.yaml.
func stagedManifestBytes(t *testing.T, pluginID, version string) []byte {
	t.Helper()
	p := filepath.Join(stagedSystemRoot, pluginID, version, "plugin.yaml")
	data, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("staged manifest %s missing (%v)", p, err)
	}
	return data
}

// rewriteManifestKeyID replaces signature.key_id, as a test signs with a key
// of its own. It edits the text, because yaml.Marshal would drop comments and
// blank lines.
func rewriteManifestKeyID(src, keyID string) string {
	const marker = "key_id:"
	idx := strings.Index(src, marker)
	if idx < 0 {
		return src
	}
	tail := src[idx+len(marker):]
	nl := strings.IndexByte(tail, '\n')
	if nl < 0 {
		return src // unterminated manifest? leave as-is
	}
	return src[:idx+len(marker)] + " " + keyID + tail[nl:]
}

// callPlugin calls a method of a plugin with req and returns the answer,
// which may have fields this build does not know.
func callPlugin[R any, P interface {
	*R
	proto.Message
}](t *testing.T, reg *plugin.Registry, pluginID, method string, req proto.Message) P {
	t.Helper()
	payload, err := protojson.MarshalOptions{UseProtoNames: true}.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	r := reg.Invoke(t.Context(), &v2pb.PluginCallRequest{PluginId: pluginID, Method: method, Payload: payload})
	if r.GetError() != "" {
		t.Fatalf("%s: %s", method, r.GetError())
	}
	resp := P(new(R))
	if err := (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(r.GetPayload(), resp); err != nil {
		t.Fatalf("%s: %v", method, err)
	}
	return resp
}
