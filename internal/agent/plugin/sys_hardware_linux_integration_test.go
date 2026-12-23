//go:build linux

package plugin_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/agent/plugin"
	"github.com/WangYihang/Platypus/internal/hardware"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// The tests of sys-hardware-linux run the build from source, so that a
// change is tested before it is signed.
const hardwareID = "com.platypus.sys-hardware-linux"

// hardwareItems pages collect_hardware to the end and returns the items by
// what they are.
func hardwareItems(t *testing.T, reg *plugin.Registry, maxItems int) map[string][]map[string]any {
	t.Helper()
	items := map[string][]map[string]any{}
	cursor := ""
	for range 10_000 {
		payload, _ := json.Marshal(map[string]any{"cursor": cursor, "max_items": maxItems})
		resp := reg.Invoke(context.Background(), &v2pb.PluginCallRequest{PluginId: hardwareID, Method: "collect_hardware", Payload: payload})
		if resp.GetError() != "" {
			t.Fatal(resp.GetError())
		}
		var pg struct {
			Items      []map[string]any `json:"items"`
			NextCursor string           `json:"next_cursor"`
			Done       bool             `json:"done"`
		}
		if err := json.Unmarshal(resp.GetPayload(), &pg); err != nil {
			t.Fatal(err)
		}
		for _, it := range pg.Items {
			kind, _ := it["item"].(string)
			items[kind] = append(items[kind], it)
			serverKnows(t, kind, it)
		}
		if pg.Done {
			return items
		}
		if pg.NextCursor == cursor || len(pg.Items) > maxItems {
			t.Fatalf("cursor %q, %d items", cursor, len(pg.Items))
		}
		cursor = pg.NextCursor
	}
	t.Fatal("collection did not finish")
	return nil
}

// serverKnows fails for an item or a field that the server would drop.
func serverKnows(t *testing.T, kind string, it map[string]any) {
	t.Helper()
	if kind == "warning" {
		return
	}
	raw, _ := json.Marshal(it)
	read, err := hardware.Item(kind, raw)
	if err != nil {
		t.Errorf("%s: %v", kind, err)
		return
	}
	parts := map[string]any{}
	raw, _ = json.Marshal(read.Item)
	_ = json.Unmarshal(raw, &parts)
	delete(it, "item")
	keeps(t, kind, it, parts[kind])
}

func keeps(t *testing.T, name string, sent, kept any) {
	t.Helper()
	fields, ok := sent.(map[string]any)
	if !ok {
		return
	}
	known, _ := kept.(map[string]any)
	for field, v := range fields {
		if _, ok := known[field]; !ok {
			t.Errorf("the server drops %s of %s", field, name)
		}
		keeps(t, name+"."+field, v, known[field])
	}
}

// entries are the names in a directory, none when it is not there.
func entries(dir string) []string {
	list, _ := os.ReadDir(dir)
	var names []string
	for _, e := range list {
		names = append(names, e.Name())
	}
	return names
}

func values(items []map[string]any, key string) []string {
	var out []string
	for _, it := range items {
		s, _ := it[key].(string)
		out = append(out, s)
	}
	return out
}

// TestSysHardwareLinux_Collects compares with what this machine has.
func TestSysHardwareLinux_Collects(t *testing.T) {
	reg := installSourceInventoryPluginCaps(t, "sys-hardware-linux", hardwareID, "sys_hardware_linux.wasm", []pluginbundle.CapabilityID{"exec", "fs.read"})
	start := time.Now()
	got := hardwareItems(t, reg, 500)
	t.Logf("in %s", time.Since(start).Round(time.Millisecond))
	for kind, items := range got {
		t.Logf("%d %s, such as %v", len(items), kind, items[len(items)-1])
	}
	for _, w := range got["warning"] {
		// Every path the collector asks for must be in its own scope.
		if w["code"] == "out_of_scope" {
			t.Errorf("%v", w)
		}
	}
	for _, kind := range []string{"system", "cpu", "memory", "boot"} {
		if len(got[kind]) != 1 {
			t.Fatalf("%d %s items; want 1", len(got[kind]), kind)
		}
	}
	if id, err := os.ReadFile("/proc/sys/kernel/random/boot_id"); err == nil && got["boot"][0]["boot_id"] != strings.TrimSpace(string(id)) {
		t.Errorf("boot = %v; want the ID %s", got["boot"][0], id)
	}
	if threads, _ := got["cpu"][0]["threads"].(float64); threads < 1 {
		t.Errorf("cpu = %v", got["cpu"][0])
	}
	// Every disk with a size, that is all but unused loop devices.
	disks := values(got["disk"], "name")
	for _, name := range entries("/sys/block") {
		size, _ := os.ReadFile("/sys/block/" + name + "/size")
		if s := strings.TrimSpace(string(size)); s != "" && s != "0" && !slices.Contains(disks, name) {
			t.Errorf("disks = %q; want %s", disks, name)
		}
	}
	if pci := values(got["pci"], "address"); !slices.Equal(pci, entries("/sys/bus/pci/devices")) {
		t.Errorf("PCI devices = %q", pci)
	}
	for _, d := range got["disk"] {
		health, _ := d["health"].(map[string]any)
		if d["kind"] == "disk" && health["passed"] == nil && health["missing"] == nil {
			t.Errorf("%v: neither healthy, nor why that is not known", d)
		}
	}
	for _, d := range got["pci"] {
		if d["vendor_id"] == nil || d["class"] == nil {
			t.Errorf("%v has no vendor or class", d)
		}
	}
	if small := hardwareItems(t, reg, 3); len(small["pci"]) != len(got["pci"]) || len(small["disk"]) != len(got["disk"]) {
		t.Errorf("small pages: %d PCI devices and %d disks; want %d and %d", len(small["pci"]), len(small["disk"]), len(got["pci"]), len(got["disk"]))
	}
}

func TestSysHardwareLinux_Scope(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "examples", "plugins", "system", "sys-hardware-linux", "plugin.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	m, err := pluginbundle.ParseManifest(raw)
	if err != nil {
		t.Fatal(err)
	}
	if got := m.DeclaredCapabilities(); !slices.Equal(got, []pluginbundle.CapabilityID{"log", "exec", "fs.read"}) {
		t.Errorf("capabilities = %v; want exec and fs.read, and log, which all have", got)
	}
	if got := m.Capabilities.Exec.Commands; !slices.Equal(got, []string{"/usr/sbin/smartctl", "/usr/bin/smartctl"}) {
		t.Errorf("commands = %q; want smartctl only", got)
	}
	for _, p := range m.Capabilities.FSRead.Paths {
		if strings.HasPrefix(p, "/etc") || strings.HasPrefix(p, "/home") || strings.HasPrefix(p, "/proc/*") || strings.HasSuffix(p, "**") {
			t.Errorf("%s is more than hardware", p)
		}
	}
}
