//go:build linux

package plugin_test

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
	"github.com/WangYihang/Platypus/internal/storage"
)

// TestSysContainersLinux_Scope: the collector may run the three runtimes'
// commands at their usual places, and read what tells whether Docker runs.
func TestSysContainersLinux_Scope(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "examples", "plugins", "system", "sys-containers-linux", "plugin.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	m, err := pluginbundle.ParseManifest(raw)
	if err != nil {
		t.Fatal(err)
	}
	if got := m.DeclaredCapabilities(); !slices.Equal(got, []pluginbundle.CapabilityID{"log", "exec", "fs.read"}) {
		t.Errorf("capabilities = %v; want exec, fs.read, and log, which all have", got)
	}
	want := []string{
		"/usr/bin/docker", "/usr/local/bin/docker", "/snap/bin/docker", "/usr/bin/podman", "/usr/local/bin/podman",
		"/usr/bin/crictl", "/usr/local/bin/crictl",
	}
	if got := m.Capabilities.Exec.Commands; !slices.Equal(got, want) {
		t.Errorf("exec commands = %q; want %q", got, want)
	}
}

// TestSysContainersLinux_StartsNothing listens where systemd does for a
// stopped Docker, cri-dockerd and Podman, and collects: a connection would
// start the service.
func TestSysContainersLinux_StartsNothing(t *testing.T) {
	if _, err := exec.LookPath("docker"); err != nil || os.Geteuid() != 0 {
		t.Skip("needs the docker command, and root for sockets in /run")
	}
	reg := installSourceInventoryPluginCaps(t, "sys-containers-linux", inventory.ContainersPluginID, "sys_containers_linux.wasm", []pluginbundle.CapabilityID{"exec", "fs.read"})
	var connected atomic.Int32
	for _, path := range []string{"/run/docker.sock", "/run/cri-dockerd.sock", "/run/podman/podman.sock"} {
		if _, err := os.Lstat(path); err == nil {
			t.Skipf("%s is in use", path)
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		l, err := net.Listen("unix", path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = l.Close() })
		go func() {
			for {
				c, err := l.Accept()
				if err != nil {
					return
				}
				connected.Add(1)
				_ = c.Close()
			}
		}()
	}

	ctx := context.Background()
	db, host := serverWithHost(t, "agent-containers")
	audit, err := inventory.CollectContainers(ctx, serveRegistry(t, reg, "agent-containers"), db, host)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range audit.Runtimes {
		t.Logf("%s: %s %s", r.Runtime, r.Status, r.Message)
	}
	if n := connected.Load(); n != 0 {
		t.Errorf("%d connections; each would start a service", n)
	}
	if r := audit.Runtimes[0]; r.Status != "stopped" || !strings.Contains(r.Message, "/run/docker.pid") || !audit.Incomplete {
		t.Errorf("docker = %+v, incomplete %v; want stopped with what was looked for", r, audit.Incomplete)
	}
	// The listener does notice.
	_ = exec.Command("docker", "-H", "unix:///run/docker.sock", "ps").Run()
	if connected.Load() == 0 {
		t.Error("docker ps did not connect either: this test shows nothing")
	}
}

// TestSysContainersLinux_CollectedByServer runs the server's collection
// against the real plugin and compares it with what Docker on this
// machine says, if there is one.
func TestSysContainersLinux_CollectedByServer(t *testing.T) {
	reg := installSourceInventoryPluginCaps(t, "sys-containers-linux", inventory.ContainersPluginID, "sys_containers_linux.wasm", []pluginbundle.CapabilityID{"exec", "fs.read"})
	ctx := context.Background()
	db, host := serverWithHost(t, "agent-containers")
	before, _ := dockerContainers() // without Docker the test ends below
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
	if audit.Runtimes[0].Status != "ok" {
		t.Skipf("no Docker to compare with: %s", audit.Runtimes[0].Message)
	}
	after, err := dockerContainers()
	if err != nil {
		t.Skipf("no docker command to compare with: %v", err)
	}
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
	// Tests of other packages start and remove containers at the same time:
	// what was there all along is found once, and nothing that never was.
	for _, id := range before {
		if slices.Contains(after, id) && !slices.Contains(got, id) {
			t.Errorf("container %s is missing in %v", id, got)
		}
	}
	slices.Sort(got)
	for i, id := range got {
		if !slices.Contains(before, id) && !slices.Contains(after, id) {
			t.Errorf("docker has no container %s", id)
		}
		if i > 0 && got[i-1] == id {
			t.Errorf("container %s is there twice", id)
		}
	}
}

func dockerContainers() ([]string, error) {
	out, err := exec.Command("docker", "ps", "--all", "--quiet", "--no-trunc").Output()
	return strings.Fields(string(out)), err
}
