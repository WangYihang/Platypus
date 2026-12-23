package plugin

import (
	"os"
	"path/filepath"
	"testing"
)

// The file plugins declare "/": on Windows that is every drive, while a
// POSIX directory covers nothing of the usual tree.
func TestFSAllowlist_PosixEntriesOnWindows(t *testing.T) {
	file := filepath.Join(t.TempDir(), "a b 中文.txt")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	scoped := func(p string) *pluginCtx {
		return &pluginCtx{manifest: &Manifest{Capabilities: ManifestCapabilities{
			FSRead: &CapFSReadSpec{Paths: []string{p}}, FSWrite: &CapFSWriteSpec{Paths: []string{p}},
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
