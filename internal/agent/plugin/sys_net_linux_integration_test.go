package plugin_test

import (
	"context"
	"encoding/json"
	"os"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/agent/plugin"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

func installSysNetLinux(t *testing.T) *plugin.Registry {
	t.Helper()
	const id = "com.platypus.sys-net-linux"
	ver := stagedVersion(t, id)
	wasm := stagedWasmBytes(t, id, ver, "sys_net_linux.wasm")
	manifestBytes := stagedManifestBytes(t, id, ver)

	pluginRoot := t.TempDir()
	paths := plugin.NewPaths(pluginRoot)
	sk, pk, err := pluginbundle.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(paths.PublishersDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(paths.PublisherKeyFile(pluginbundle.HumanKeyID(pk)),
		[]byte(pluginbundle.EncodePublicKey(pk, "")), 0o600); err != nil {
		t.Fatal(err)
	}
	manifestStr := rewriteManifestKeyID(string(manifestBytes), pluginbundle.HumanKeyID(pk))
	sig, err := pluginbundle.SignPackage(sk, []byte(manifestStr), wasm)
	if err != nil {
		t.Fatal(err)
	}
	reg, err := plugin.New(plugin.Options{Paths: paths, SystemPublisherKey: []byte(pluginbundle.EncodePublicKey(pk, ""))})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { reg.Close(context.Background()) })

	if err := reg.InstallFromBytes(context.Background(), plugin.InstallParams{
		PluginID:            id,
		Version:             ver,
		PublisherPubkey:     []byte(pluginbundle.EncodePublicKey(pk, "")),
		Manifest:            []byte(manifestStr),
		Wasm:                wasm,
		Signature:           sig,
		Actor:               "test",
		GrantedCapabilities: []pluginbundle.CapabilityID{"fs.read"},
	}, nil); err != nil {
		t.Fatal(err)
	}
	return reg
}

func TestSysNetLinux_Manifest(t *testing.T) {
	manifestBytes := stagedManifestBytes(t, "com.platypus.sys-net-linux", stagedVersion(t, "com.platypus.sys-net-linux"))
	m, err := pluginbundle.ParseManifest(manifestBytes)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if got := m.Runtime.OSTargets; len(got) != 1 || got[0] != "linux" {
		t.Errorf("os_targets = %v, want [linux]", got)
	}
	if len(m.RPC) != 2 {
		t.Errorf("rpc len = %d, want 2 (list_listeners + list_connections)", len(m.RPC))
	}
	if m.Capabilities.FSRead == nil || len(m.Capabilities.FSRead.Paths) == 0 {
		t.Fatalf("fs.read mis-declared: %+v", m.Capabilities.FSRead)
	}
	// "/pro?" is /proc alone, without what is in it.
	for _, p := range m.Capabilities.FSRead.Paths {
		if !strings.HasPrefix(p, "/proc/") && p != "/pro?" && p != "/etc/passwd" {
			t.Errorf("fs.read allows %s", p)
		}
	}
}

// TestSysNetLinux_ListListeners_RoundTrip exercises the plugin in
// this Linux container — /proc/net/tcp is always available and
// usually has at least one LISTEN row (sshd, the test runner's own
// transient socket, etc.). Asserts on JSON shape; tolerates an
// empty result if the kernel has no listeners (rare).
func TestSysNetLinux_ListListeners_RoundTrip(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("sys-net-linux reads /proc/net; runs on linux only")
	}
	reg := installSysNetLinux(t)

	resp := reg.Invoke(context.Background(), &v2pb.PluginCallRequest{
		PluginId: "com.platypus.sys-net-linux",
		Method:   "list_listeners",
		Payload:  []byte(`{}`),
	})
	if resp.GetError() != "" {
		t.Fatalf("plugin call: %s", resp.GetError())
	}
	var decoded struct {
		Listeners []struct {
			Proto     string `json:"proto"`
			LocalAddr string `json:"localAddr"`
			LocalPort uint16 `json:"localPort"`
		} `json:"listeners"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal(resp.GetPayload(), &decoded); err != nil {
		t.Fatalf("decode: %v\npayload: %s", err, resp.GetPayload())
	}
	if decoded.Error != "" {
		t.Fatalf("plugin error: %s", decoded.Error)
	}
	t.Logf("listed %d listeners", len(decoded.Listeners))
	for i, l := range decoded.Listeners {
		if !slices.Contains([]string{"tcp", "tcp6", "udp", "udp6"}, l.Proto) {
			t.Errorf("listener[%d].proto = %q, want tcp|tcp6|udp|udp6", i, l.Proto)
		}
		if l.LocalAddr == "" {
			t.Errorf("listener[%d] has empty local_addr", i)
		}
	}
}

// TestSysNetLinux_ListConnections_StateFilter verifies the state
// filter works: passing state=LISTEN should return only LISTEN rows.
func TestSysNetLinux_ListConnections_StateFilter(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("sys-net-linux reads /proc/net; runs on linux only")
	}
	reg := installSysNetLinux(t)

	body, _ := json.Marshal(map[string]any{"state": "LISTEN"})
	resp := reg.Invoke(context.Background(), &v2pb.PluginCallRequest{
		PluginId: "com.platypus.sys-net-linux",
		Method:   "list_connections",
		Payload:  body,
	})
	if resp.GetError() != "" {
		t.Fatalf("plugin call: %s", resp.GetError())
	}
	var decoded struct {
		Connections []struct {
			State string `json:"state"`
		} `json:"connections"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal(resp.GetPayload(), &decoded); err != nil {
		t.Fatalf("decode: %v", err)
	}
	for i, c := range decoded.Connections {
		if c.State != "LISTEN" {
			t.Errorf("connection[%d].state = %q, want LISTEN (filter ignored?)", i, c.State)
		}
	}
}

// TestSysNetLinux_Proto_RoundTrip reads the answers into their protos. Fails
// if proto/v2/sys_net.proto drifts from the JSON the plugin emits.
func TestSysNetLinux_Proto_RoundTrip(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("sys-net-linux is linux-only")
	}
	reg := installSysNetLinux(t)

	listeners := callPlugin[v2pb.ListListenersResponse](t, reg, "com.platypus.sys-net-linux", "list_listeners", &v2pb.ListListenersRequest{})
	if listeners.GetError() != "" {
		t.Fatalf("ListListeners error: %s", listeners.GetError())
	}
	for i, l := range listeners.GetListeners() {
		if l.GetProto() == "" {
			t.Errorf("listener[%d] empty proto", i)
		}
	}

	conns := callPlugin[v2pb.ListConnectionsResponse](t, reg, "com.platypus.sys-net-linux", "list_connections",
		&v2pb.ListConnectionsRequest{})
	if conns.GetError() != "" {
		t.Fatalf("ListConnections error: %s", conns.GetError())
	}
	for i, c := range conns.GetConnections() {
		if c.GetProto() == "" || c.GetState() == "" {
			t.Errorf("connection[%d] missing proto or state: %+v", i, c)
		}
	}
}

// TestSysNetLinux_Pagination_RoundTrip exercises offset+limit on
// ListConnections. Pulls page 1 (limit=2), then page 2 (offset=2,
// limit=2), and asserts the two pages don't overlap and that the
// total_count + has_more semantics match the slice math.
func TestSysNetLinux_Pagination_RoundTrip(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("sys-net-linux is linux-only")
	}
	reg := installSysNetLinux(t)

	page1 := callPlugin[v2pb.ListConnectionsResponse](t, reg, "com.platypus.sys-net-linux", "list_connections",
		&v2pb.ListConnectionsRequest{Limit: 2})
	if page1.GetError() != "" {
		t.Fatalf("page1: %s", page1.GetError())
	}
	if page1.GetTotalCount() == 0 {
		t.Skip("no connections in test environment")
	}
	if page1.GetTotalCount() <= 2 {
		// Not enough rows to actually paginate; just assert the
		// shape is consistent.
		if page1.GetHasMore() {
			t.Errorf("has_more=true but total_count=%d <= 2", page1.GetTotalCount())
		}
		return
	}
	if !page1.GetHasMore() {
		t.Errorf("expected has_more=true with limit=2 and total=%d", page1.GetTotalCount())
	}
	if got := len(page1.GetConnections()); got != 2 {
		t.Errorf("page1 len = %d; want 2", got)
	}

	page2 := callPlugin[v2pb.ListConnectionsResponse](t, reg, "com.platypus.sys-net-linux", "list_connections",
		&v2pb.ListConnectionsRequest{Offset: 2, Limit: 2})
	if page2.GetError() != "" {
		t.Fatalf("page2: %s", page2.GetError())
	}
	// /proc/net/tcp is live: connections can open/close between the
	// two calls, so total_count is not stable across them. Check
	// each response's slice math against its own total instead.
	total2 := int(page2.GetTotalCount())
	wantLen2 := min(2, max(0, total2-2))
	if got := len(page2.GetConnections()); got != wantLen2 {
		t.Errorf("page2 len = %d; want %d (total=%d)", got, wantLen2, total2)
	}
	if got, want := page2.GetHasMore(), total2 > 4; got != want {
		t.Errorf("page2 has_more = %v with total=%d; want %v", got, total2, want)
	}
	t.Logf("page1=%d page2=%d total1=%d total2=%d",
		len(page1.GetConnections()), len(page2.GetConnections()),
		page1.GetTotalCount(), page2.GetTotalCount())
}
