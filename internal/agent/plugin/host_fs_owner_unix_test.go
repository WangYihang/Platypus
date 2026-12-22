//go:build !windows

package plugin

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestFSListEntry_Owner: stat and listdir entries carry the owner's
// uid and gid on unix, root's 0 included in the JSON.
func TestFSListEntry_Owner(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "f")
	if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	e := newFSListEntry(path, info)
	if e.UID == nil || e.GID == nil || int(*e.UID) != os.Getuid() || int(*e.GID) != os.Getgid() {
		t.Fatalf("owner = %v/%v, want %d/%d", e.UID, e.GID, os.Getuid(), os.Getgid())
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	list := dirEntriesToList(dir, entries)
	if len(list) != 1 || list[0].UID == nil || *list[0].UID != *e.UID {
		t.Fatalf("listdir entry = %+v", list)
	}
	var zero uint32
	data, _ := json.Marshal(fsListEntry{Name: "r", UID: &zero, GID: &zero})
	if !strings.Contains(string(data), `"uid":0`) || !strings.Contains(string(data), `"gid":0`) {
		t.Fatalf("root owner dropped from JSON: %s", data)
	}
}
