//go:build linux

package plugin_test

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/agent/plugin"
	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/storage"
)

// TestSysContainersLinux_Scope: the collector may run the three runtimes'
// commands at their usual places, and has no other capability.
func TestSysContainersLinux_Scope(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "examples", "plugins", "system", "sys-containers-linux", "plugin.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	m, err := plugin.ParseManifest(raw)
	if err != nil {
		t.Fatal(err)
	}
	if got := m.DeclaredCapabilities(); !slices.Equal(got, []plugin.CapabilityID{"log", "exec"}) {
		t.Errorf("capabilities = %v; want exec only, and log, which all have", got)
	}
	want := []string{
		"/usr/bin/docker", "/usr/local/bin/docker", "/snap/bin/docker", "/usr/bin/podman", "/usr/local/bin/podman",
		"/usr/bin/crictl", "/usr/local/bin/crictl",
	}
	if got := m.Capabilities.Exec.Commands; !slices.Equal(got, want) {
		t.Errorf("exec commands = %q; want %q", got, want)
	}
}

// TestSysContainersLinux_CollectedByServer runs the server's collection
// against the real plugin and compares it with what Docker on this
// machine says, if there is one.
func TestSysContainersLinux_CollectedByServer(t *testing.T) {
	reg := installSourceInventoryPluginCaps(t, "sys-containers-linux", inventory.ContainersPluginID, "sys_containers_linux.wasm", []plugin.CapabilityID{"exec"})
	ctx := context.Background()
	db, host := serverWithHost(t, "agent-containers")
	audit, err := inventory.CollectContainers(ctx, serveRegistry(t, reg, "agent-containers"), db, host)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range audit.Runtimes {
		t.Logf("%s: %s %s %s", r.Runtime, r.Status, r.Version, r.Message)
		if r.Status != "ok" && r.Message == "" {
			t.Errorf("%s: %s without a reason", r.Runtime, r.Status)
		}
	}
	if len(audit.Runtimes) != 3 {
		t.Fatalf("%d runtimes; want each of the three", len(audit.Runtimes))
	}
	findings, err := db.Containers().Findings(ctx, host.ID)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%d containers %v, %d images, %d warnings, %d findings, missing %q", audit.ContainersTotal, audit.States, audit.ImagesTotal, len(audit.Warnings), len(findings), audit.IncompleteReasons)
	out, err := exec.Command("docker", "ps", "--all", "--quiet", "--no-trunc").Output()
	if err != nil || audit.Runtimes[0].Status != "ok" {
		t.Skipf("no Docker to compare with: %v, %s", err, audit.Runtimes[0].Message)
	}
	want := strings.Fields(string(out))
	var got []string
	for cursor := ""; ; {
		page, next, _, err := db.Containers().List(ctx, storage.ContainerFilter{HostID: host.ID, Runtime: "docker"}, storage.PageOpts{Limit: 200, Cursor: cursor})
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range page {
			got = append(got, c.ID)
			if raw, _ := json.Marshal(c); c.Name == "" || c.Image == "" || c.State == "" || strings.Contains(string(raw), "PATH=") {
				t.Errorf("container = %s", raw)
			}
		}
		if cursor = next; next == "" {
			break
		}
	}
	slices.Sort(want)
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("containers = %v; docker has %v", got, want)
	}
}
