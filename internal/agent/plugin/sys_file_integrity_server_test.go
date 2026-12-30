//go:build linux

package plugin_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/cryptobox"
	"github.com/WangYihang/Platypus/internal/hostfacts/fileintegrity"
	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
	"github.com/WangYihang/Platypus/internal/storage"
)

// The server watches files on this machine with the real plugins.
func TestSysFilesRead_WatchedByServer(t *testing.T) {
	t.Setenv(cryptobox.EnvVar, strings.Repeat("ab", 32))
	reg, paths, sk, pk := newInventoryRegistry(t)
	addSourceInventoryPlugin(t, reg, paths, sk, pk, "sys-files-read", inventory.FilesPluginID, "sys_files_read.wasm", []pluginbundle.CapabilityID{"fs.read"})
	addSourceInventoryPlugin(t, reg, paths, sk, pk, "sys-pkg-linux", "com.platypus.sys-pkg-linux", "sys_pkg_linux.wasm", []pluginbundle.CapabilityID{"exec"})
	// Not named as a key: the plugin has to see what is in it.
	const key = "-----BEGIN OPENSSH PRIVATE KEY-----\nc2VjcmV0\n-----END OPENSSH PRIVATE KEY-----\n"
	home := newHome(t, map[string]string{"app.conf": "a=1\nb=2\n", "deploy.txt": key, "sub/x": "x\n", "big": strings.Repeat("0123456789abcde\n", 20000)})
	ctx := context.Background()
	db, host := serverWithHost(t, "agent-files")
	repo := db.FileIntegrity()
	if err := repo.PutWatch(ctx, &storage.FileWatch{ProjectID: host.ProjectID, Entries: []storage.FileWatchEntry{{Path: home, Severity: "high"}}}); err != nil {
		t.Fatal(err)
	}
	svc := serveRegistry(t, reg, "agent-files")
	scan := func() *fileintegrity.Head {
		t.Helper()
		head, err := inventory.RefreshFileIntegrity(ctx, svc, db, host, storage.InventoryTriggerManual)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("%d files, unread %v, %q %q", head.Files, head.Unread, head.IncompleteReasons, head.Warnings)
		return head
	}
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(home, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if head := scan(); head.Files < 20 {
		t.Errorf("only %d files", head.Files)
	}
	delivered := 0
	files, err := repo.Files(ctx, host.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if f.Package != "" {
			delivered++
		}
		if strings.HasPrefix(f.Path, "/etc/shadow") && f.ContentHash != "" {
			t.Errorf("the content of %s is stored", f.Path)
		}
	}
	t.Logf("%d of %d are as a package delivers them", delivered, len(files))
	if _, err := exec.LookPath("dpkg-query"); err == nil && delivered == 0 {
		t.Error("no file is of a package")
	}
	scan()
	if open, err := repo.Open(ctx, host.ID); err != nil || len(open) != 0 {
		t.Fatalf("nothing changed, but %+v, %v", open, err)
	}

	write("app.conf", "a=1\nb=3\n")
	write("deploy.txt", strings.Replace(key, "c2Vj", "bmV3", 1))
	write("big", strings.Repeat("0123456789abcdE\n", 20000))
	write("sub/y", "y\n")
	if err := os.Remove(filepath.Join(home, "sub/x")); err != nil {
		t.Fatal(err)
	}
	scan()
	open, err := repo.Open(ctx, host.ID)
	if err != nil {
		t.Fatal(err)
	}
	got := []string{}
	for _, v := range open {
		if name, ok := strings.CutPrefix(v.Path, home+"/"); ok {
			got = append(got, name+" "+v.Change+" "+fileintegrity.NoContent(v))
		}
	}
	if want := []string{"app.conf changed ", "big changed too_large", "deploy.txt changed private", "sub/x removed none", "sub/y added "}; !slices.Equal(got, want) {
		t.Errorf("open = %q, want %q", got, want)
	}
}
