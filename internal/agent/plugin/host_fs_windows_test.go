package plugin

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/WangYihang/Platypus/internal/pluginbundle"
)

// The file plugins declare "/": on Windows that is every drive, while a
// POSIX directory covers nothing of the usual tree.
func TestFSAllowlist_PosixEntriesOnWindows(t *testing.T) {
	file := filepath.Join(t.TempDir(), "a b 中文.txt")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	scoped := func(p string) *pluginCtx {
		return &pluginCtx{manifest: &pluginbundle.Manifest{Capabilities: pluginbundle.ManifestCapabilities{
			FSRead: &pluginbundle.CapFSReadSpec{Paths: []string{p}}, FSWrite: &pluginbundle.CapFSWriteSpec{Paths: []string{p}},
		}}}
	}
	for _, p := range []string{file, `C:\`, `C:\Windows\System32\drivers\etc\hosts`} {
		if _, err := scoped("/").checkFSReadPath(p); err != nil {
			t.Errorf("read %s with /: %v", p, err)
		}
		if _, err := scoped("/").checkFSWritePath(p); err != nil {
			t.Errorf("write %s with /: %v", p, err)
		}
		if _, err := scoped("/etc").checkFSReadPath(p); err == nil {
			t.Errorf("read %s allowed with /etc", p)
		}
	}
}

// The file page opens a link after a stat that follows it.
func TestFSJunctionIsALinkToADirectory(t *testing.T) {
	root := t.TempDir()
	target, link := filepath.Join(root, "target"), filepath.Join(root, "junction")
	if err := os.MkdirAll(filepath.Join(target, "inside"), 0o700); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, target).CombinedOutput(); err != nil {
		t.Fatalf("mklink: %v %s", err, out)
	}
	pctx := &pluginCtx{manifest: &pluginbundle.Manifest{Capabilities: pluginbundle.ManifestCapabilities{
		FSRead: &pluginbundle.CapFSReadSpec{Paths: []string{"/"}},
	}}}
	names := func(path string) map[string]fsListEntry {
		d, _, err := pctx.openFSDir(path)
		if err != nil {
			t.Fatal(err)
		}
		defer d.Close()
		entries, err := d.f.ReadDir(-1)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]fsListEntry{}
		for _, e := range d.list(entries) {
			out[e.Name] = e
		}
		return out
	}
	if e := names(root)["junction"]; !e.IsLink || e.IsDir || e.LinkTarget != target {
		t.Errorf("in the listing: %+v", e)
	}
	if e, err := pctx.statEntry(link); err != nil || !e.IsDir || e.IsLink {
		t.Errorf("stat: %+v %v", e, err)
	}
	if _, ok := names(link)["inside"]; !ok {
		t.Error("the listing of the junction is not that of its target")
	}
	// It stays shut where only its own path is allowed.
	pctx.manifest.Capabilities.FSRead.Paths = []string{link + "-other", target + "-other"}
	if _, err := pctx.statEntry(link); err == nil {
		t.Error("stat went out of the allowlist")
	}
}
