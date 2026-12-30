//go:build linux

package plugin_test

import (
	"context"
	"crypto/sha1" //nolint:gosec // the fingerprint of a version 4 key
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/pluginbundle"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

const pkgAuditID = "com.platypus.sys-pkg-audit-linux"

// TestSysPkgAuditLinux_Scope: fs.read is all the collector has, and no
// directory that also holds passwords or private keys.
func TestSysPkgAuditLinux_Scope(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "plugins", "system", "sys-pkg-audit-linux", "plugin.yaml"))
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
	for _, p := range m.Capabilities.FSRead.Paths {
		if strings.Contains(p, "**") || slices.Contains([]string{"/etc/apt", "/etc/pacman.d", "/etc/zypp", "/etc/apk", "/etc/apk/keys"}, p) {
			t.Errorf("%s: more than is needed", p)
		}
	}
}

// TestSysPkgAuditLinux_Collect runs the plugin built from the source against
// this machine, with small pages.
func TestSysPkgAuditLinux_Collect(t *testing.T) {
	reg, paths, sk, pk := newInventoryRegistry(t)
	addSourceInventoryPlugin(t, reg, paths, sk, pk, "sys-pkg-audit-linux", pkgAuditID, "sys_pkg_audit_linux.wasm", []pluginbundle.CapabilityID{"fs.read"})
	counts := map[string]int{}
	pages, started := 0, time.Now()
	for cursor, done := "", false; !done; pages++ {
		payload, err := json.Marshal(map[string]any{"cursor": cursor, "max_items": 50})
		if err != nil {
			t.Fatal(err)
		}
		resp := reg.Invoke(context.Background(), &v2pb.PluginCallRequest{PluginId: pkgAuditID, Method: "collect_package_audit", Payload: payload})
		if resp.GetError() != "" {
			t.Fatal(resp.GetError())
		}
		var page struct {
			Items      []json.RawMessage
			NextCursor string `json:"next_cursor"`
			Done       bool
		}
		if err := json.Unmarshal(resp.GetPayload(), &page); err != nil {
			t.Fatal(err)
		}
		cursor, done = page.NextCursor, page.Done
		for _, raw := range page.Items {
			var it struct{ Item, Format, Data, Path string }
			if err := json.Unmarshal(raw, &it); err != nil {
				t.Fatal(err)
			}
			counts[it.Item]++
			if it.Item == "key" && it.Format == "openpgp" {
				t.Logf("key %X %s", openPGPFingerprint(t, it.Data), it.Path)
			} else {
				t.Logf("%s", raw)
			}
		}
	}
	t.Logf("%d pages in %s: %v", pages, time.Since(started).Round(time.Millisecond), counts)
	if counts["restart"] != 1 {
		t.Errorf("items = %v; want one about a restart", counts)
	}
}

// openPGPFingerprint takes the first packet, a public key of version 4.
func openPGPFingerprint(t *testing.T, data string) [sha1.Size]byte {
	t.Helper()
	b, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		t.Fatal(err)
	}
	if b[0] == 0x99 { // the header that the fingerprint is made of
		return sha1.Sum(b[:3+int(b[1])<<8+int(b[2])]) //nolint:gosec // see above
	}
	n := int(b[1])
	return sha1.Sum(append([]byte{0x99, 0, b[1]}, b[2:2+n]...)) //nolint:gosec // see above
}
