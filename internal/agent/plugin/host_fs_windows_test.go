package plugin

import (
	"os"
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
