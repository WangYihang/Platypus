//go:build linux

package plugin_test

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/pluginbundle"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// TestSysPkgLinux_Pending runs the plugin built from the source against the
// package manager of this machine.
func TestSysPkgLinux_Pending(t *testing.T) {
	const id = "com.platypus.sys-pkg-linux"
	reg, paths, sk, pk := newInventoryRegistry(t)
	addSourceInventoryPlugin(t, reg, paths, sk, pk, "sys-pkg-linux", id, "sys_pkg_linux.wasm", []pluginbundle.CapabilityID{"exec"})
	call := func(method string, out any) {
		t.Helper()
		started := time.Now()
		resp := reg.Invoke(context.Background(), &v2pb.PluginCallRequest{PluginId: id, Method: method, Payload: []byte(`{}`)})
		if resp.GetError() != "" {
			t.Fatalf("%s: %s", method, resp.GetError())
		}
		if err := json.Unmarshal(resp.GetPayload(), out); err != nil {
			t.Fatalf("%s: %v: %s", method, err, resp.GetPayload())
		}
		t.Logf("%s: %s, %d bytes", method, time.Since(started).Round(time.Millisecond), len(resp.GetPayload()))
	}
	var pending struct {
		Manager         string
		Unknown         string
		SecurityUnknown string `json:"security_unknown"`
		UpdatesTotal    int    `json:"updates_total"`
		SecurityTotal   int    `json:"security_total"`
		NotMarkedTotal  int    `json:"not_marked_total"`
		KeysUnknown     string `json:"keys_unknown"`
		Keys            []struct {
			ID        string
			PublicKey string `json:"public_key"`
		}
		Settings map[string]string
		Updates  []struct{ Name, Installed, Available, Repository, Security, Severity, Advisory string }
	}
	call("pending_updates", &pending)
	if pending.Unknown == "no_supported_package_manager" {
		t.Skip(pending.Unknown)
	}
	t.Logf("%s: unknown %q, security unknown %q: %d updates, %d for security, %d not marked, %d keys %q, settings %v", pending.Manager, pending.Unknown,
		pending.SecurityUnknown, pending.UpdatesTotal, pending.SecurityTotal, pending.NotMarkedTotal, len(pending.Keys), pending.KeysUnknown, pending.Settings)
	if pending.Unknown != "" && len(pending.Updates) > 0 {
		t.Errorf("unknown, but %d updates", len(pending.Updates))
	}
	for i, u := range pending.Updates {
		if u.Name == "" || u.Available == "" || u.Installed == "" || u.Installed == u.Available {
			t.Errorf("update %+v", u)
		}
		if i < 2 {
			t.Logf("%+v", u)
		}
	}
	for _, k := range pending.Keys {
		if k.ID == "" || k.PublicKey == "" {
			t.Errorf("key %+v", k)
		}
	}

	var upgradable struct {
		Updates []struct{ Name string }
		Error   string
	}
	call("list_upgradable", &upgradable)
	if len(upgradable.Updates) != pending.UpdatesTotal || (upgradable.Error == "") != (pending.Unknown == "") {
		t.Errorf("list_upgradable: %d updates, error %q", len(upgradable.Updates), upgradable.Error)
	}
	var installed struct {
		Packages []struct{ Name, Version string }
		Error    string
	}
	call("list_installed", &installed)
	if installed.Error != "" || len(installed.Packages) == 0 || installed.Packages[0].Version == "" {
		t.Errorf("list_installed: %d packages, error %q", len(installed.Packages), installed.Error)
	}
	t.Logf("%d packages", len(installed.Packages))
}

// TestSysPkgLinux_ChangedFiles asks the package manager of this machine. With
// PLATYPUS_CHANGED_FILE it must name that program, which something changed.
func TestSysPkgLinux_ChangedFiles(t *testing.T) {
	const id = "com.platypus.sys-pkg-linux"
	reg, paths, sk, pk := newInventoryRegistry(t)
	addSourceInventoryPlugin(t, reg, paths, sk, pk, "sys-pkg-linux", id, "sys_pkg_linux.wasm", []pluginbundle.CapabilityID{"exec"})
	started := time.Now()
	resp := reg.Invoke(context.Background(), &v2pb.PluginCallRequest{PluginId: id, Method: "changed_files", Payload: []byte(`{}`)})
	if resp.GetError() != "" {
		t.Fatal(resp.GetError())
	}
	var got struct {
		Manager, Unknown string
		Files            []string
		FilesTotal       int `json:"files_total"`
		NotRead          int `json:"not_read"`
	}
	if err := json.Unmarshal(resp.GetPayload(), &got); err != nil {
		t.Fatal(err)
	}
	t.Logf("%s in %s: %+v", got.Manager, time.Since(started).Round(time.Millisecond), got)
	if got.Unknown != "" && got.FilesTotal > 0 {
		t.Error("not known, but there are files")
	}
	if want := os.Getenv("PLATYPUS_CHANGED_FILE"); want != "" && !slices.Contains(got.Files, want) {
		t.Errorf("%s is not among them", want)
	}
}
