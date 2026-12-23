//go:build linux

package plugin_test

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/agent/plugin"
	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
)

// These tests run the build of sys-net-linux from source, so that a change
// is tested before it is signed. Those in sys_net_linux_integration_test.go
// run the one that the server has.

func installSysNetLinuxSource(t *testing.T) *plugin.Registry {
	t.Helper()
	return installSourceInventoryPluginCaps(t, "sys-net-linux", "com.platypus.sys-net-linux", "sys_net_linux.wasm", []pluginbundle.CapabilityID{"fs.read"})
}

func TestSysNetLinux_Scope(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "examples", "plugins", "system", "sys-net-linux", "plugin.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	m, err := pluginbundle.ParseManifest(raw)
	if err != nil {
		t.Fatal(err)
	}
	if got := m.DeclaredCapabilities(); !slices.Equal(got, []pluginbundle.CapabilityID{"log", "fs.read"}) {
		t.Errorf("capabilities = %v; want fs.read, and log, which all have", got)
	}
	want := []string{
		"/proc/net/tcp", "/proc/net/tcp6", "/proc/net/udp", "/proc/net/udp6", "/proc/sys/net/ipv4/ip_local_port_range", "/pro?", "/proc/*/fd", "/proc/*/fd/*",
		"/proc/*/status", "/proc/*/cmdline", "/proc/*/exe", "/proc/*/cgroup", "/etc/passwd",
	}
	if got := m.Capabilities.FSRead.Paths; !slices.Equal(got, want) {
		t.Errorf("fs.read = %q; want %q", got, want)
	}
}

// TestSysNetLinux_FindsThisProcess listens and lets the server ask who
// does.
func TestSysNetLinux_FindsThisProcess(t *testing.T) {
	reg := installSysNetLinuxSource(t)
	tcp, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tcp.Close() }()
	udp, err := net.ListenPacket("udp4", "0.0.0.0:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = udp.Close() }()
	want := map[string]int{
		"tcp loopback": tcp.Addr().(*net.TCPAddr).Port,
		"udp any":      udp.LocalAddr().(*net.UDPAddr).Port,
	}
	if tcp6, err := net.Listen("tcp6", "[::1]:0"); err == nil {
		defer func() { _ = tcp6.Close() }()
		want["tcp6 loopback"] = tcp6.Addr().(*net.TCPAddr).Port
	}

	_, host := serverWithHost(t, "agent-net")
	start := time.Now()
	got, err := inventory.ReadListeners(context.Background(), serveRegistry(t, reg, "agent-net"), host)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%d listeners in %s, %d processes not readable", len(got.Items), time.Since(start).Round(time.Millisecond), got.UnreadableProcesses)
	if !got.OwnersSupported {
		t.Error("owners not supported")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for name, port := range want {
		at := slices.IndexFunc(got.Items, func(l *inventory.Listener) bool {
			proto := l.Protocol
			if l.Family == "ipv6" {
				proto += "6"
			}
			return l.Port == port && proto+" "+l.Exposure == name
		})
		if at < 0 {
			t.Errorf("%s: port %d is not listed", name, port)
			continue
		}
		l := got.Items[at]
		if l.ClientPort != (l.Protocol == "udp") {
			t.Errorf("%s: client port = %v; the kernel chose the port", name, l.ClientPort)
		}
		if l.Processes != 1 || len(l.Owners) != 1 {
			t.Errorf("%s: %+v; want this process", name, l)
			continue
		}
		if o := l.Owners[0]; o.PID != os.Getpid() || o.PPID != os.Getppid() || o.Exe != exe || o.User == "" || len(o.Args) == 0 || o.Args[0] != os.Args[0] {
			t.Errorf("%s: owner = %+v; want pid %d, %s", name, o, os.Getpid(), exe)
		}
	}
}
