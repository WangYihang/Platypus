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

	"github.com/WangYihang/Platypus/internal/credentialfiles"
	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
	"github.com/WangYihang/Platypus/internal/storage"
)

// TestSysCredentialFilesLinux_Scope: fs.read is all the collector has, and
// no directory with everything below it.
func TestSysCredentialFilesLinux_Scope(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "examples", "plugins", "system", "sys-credential-files-linux", "plugin.yaml"))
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
		if strings.HasSuffix(p, "/**") || strings.HasSuffix(p, "/") {
			t.Errorf("%s: everything below a directory", p)
		}
	}
}

// TestSysCredentialFilesLinux_CollectedByServer runs the server's collection
// against the real plugin: this machine, plus a home with files of its own.
func TestSysCredentialFilesLinux_CollectedByServer(t *testing.T) {
	reg := installSourceInventoryPlugin(t, "sys-credential-files-linux", inventory.CredentialFilesPluginID, "sys_credential_files_linux.wasm")
	home, err := os.MkdirTemp("/home", "platypus-credentials-test-")
	if err != nil {
		t.Skipf("cannot create a home in /home: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(home) })
	if err := os.Chmod(home, 0o755); err != nil { //nolint:gosec // G302: a home others may enter is the case under test
		t.Fatal(err)
	}
	write := func(rel string, dir, mode os.FileMode, text string) {
		t.Helper()
		path := filepath.Join(home, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(path, mode); err != nil { // whatever the umask
			t.Fatal(err)
		}
		if filepath.Dir(path) != home {
			if err := os.Chmod(filepath.Dir(path), dir); err != nil {
				t.Fatal(err)
			}
		}
	}
	write(".aws/credentials", 0o755, 0o644, "aws_secret_access_key = hunter2")
	write(".kube/config", 0o700, 0o644, "token: hunter2")
	write(".netrc", 0, 0o600, "password hunter2")
	write(".pgpass", 0, 0o644, "")
	write("shop/.env", 0o755, 0o666, "TOKEN=hunter2")
	write("notes/passwords.txt", 0o755, 0o644, "hunter2")

	ctx := context.Background()
	db, host := serverWithHost(t, "agent-credentials")
	kind := storage.InventoryKindCredentialFiles
	audit, warnings, err := inventory.RefreshAudit(ctx, serveRegistry(t, reg, "agent-credentials"), db, host, kind, storage.InventoryTriggerManual)
	if err != nil {
		t.Fatal(err)
	}
	if audit.Incomplete {
		t.Errorf("incomplete: %v", audit.IncompleteReasons)
	}
	items, _, _, err := db.HostAudits(kind).List(ctx, storage.AuditItemFilter{HostID: host.ID, User: filepath.Base(home)}, storage.PageOpts{Limit: 200})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, it := range items {
		raw := it.Item.(json.RawMessage)
		if strings.Contains(string(raw), "hunter2") {
			t.Errorf("content of a file: %s", raw)
		}
		var f credentialfiles.File
		if err := json.Unmarshal(raw, &f); err != nil {
			t.Fatal(err)
		}
		if f.Size == 0 || f.MtimeUnix == 0 || f.UID == nil {
			t.Errorf("file = %+v", f)
		}
		flags := []string{f.Kind}
		for _, flag := range f.Flags {
			flags = append(flags, flag.Flag)
		}
		got[strings.TrimPrefix(f.Path, home+"/")] = strings.Join(flags, " ")
	}
	want := map[string]string{
		".aws/credentials": "cloud readable_by_everyone",
		".kube/config":     "cluster protected_by_directory_only",
		".netrc":           "git",
		"shop/.env":        "env_file readable_by_everyone writable_by_everyone",
	}
	for path, flags := range want {
		if got[path] != flags {
			t.Errorf("%s: %q; want %q", path, got[path], flags)
		}
	}
	if len(got) != len(want) {
		t.Errorf("files = %v", got)
	}
	if audit.Counts["empty_files"] == 0 {
		t.Error("the empty .pgpass is not counted")
	}
	t.Logf("%d files %v, %d warnings %q", audit.ItemsTotal, audit.Types, len(audit.Warnings), warnings)
}
