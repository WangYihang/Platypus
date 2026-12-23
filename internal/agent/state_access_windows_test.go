//go:build windows

package agent

import (
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

// openToAll gives everybody access to path, as an inherited list may.
func openToAll(t *testing.T, path string) {
	t.Helper()
	sd, err := windows.SecurityDescriptorFromString("D:P(A;OICI;FA;;;WD)")
	if err != nil {
		t.Fatal(err)
	}
	acl, _, err := sd.DACL()
	if err != nil {
		t.Fatal(err)
	}
	if err := windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, acl, nil); err != nil {
		t.Fatal(err)
	}
}

func restricted(t *testing.T, path string) bool {
	t.Helper()
	allowed, err := stateSIDs()
	if err != nil {
		t.Fatal(err)
	}
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	owner, _, err := sd.Owner()
	if err != nil {
		t.Fatal(err)
	}
	acl, _, err := sd.DACL()
	return err == nil && contains(allowed, owner) && onlyAllows(acl, allowed)
}

func TestRestrictState(t *testing.T) {
	for _, shared := range []bool{false, true} {
		root := filepath.Join(t.TempDir(), "state")
		sub := filepath.Join(root, "0123456789abcdef")
		key, other := filepath.Join(sub, keyFileName), filepath.Join(root, "notes.txt")
		if err := os.MkdirAll(sub, 0o700); err != nil {
			t.Fatal(err)
		}
		files := []string{key}
		if shared {
			files = append(files, other)
		}
		openToAll(t, root)
		for _, f := range files {
			if err := os.WriteFile(f, []byte("x"), 0o600); err != nil {
				t.Fatal(err)
			}
			openToAll(t, f)
		}
		RestrictState(slog.Default(), root)
		for path, want := range map[string]bool{root: !shared, sub: true, key: true} {
			if got := restricted(t, path); got != want {
				t.Errorf("shared %v: %s restricted: %v, want %v", shared, path, got, want)
			}
		}
		if shared && restricted(t, other) {
			t.Error("a file that is not the agent's was restricted")
		}
		// What is written later is restricted too, and stays readable.
		later := filepath.Join(sub, "later")
		if err := os.WriteFile(later, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := os.ReadFile(later); err != nil || !restricted(t, later) {
			t.Errorf("a new file: %v", err)
		}
	}
}

// Needs an administrator: only one can make them the owner.
func TestPrivateDir(t *testing.T) {
	if !windows.GetCurrentProcessToken().IsElevated() {
		t.Skip("not elevated")
	}
	parent := t.TempDir()
	openToAll(t, parent)
	dir := filepath.Join(parent, "private")
	for range 2 { // new, and there already
		if err := PrivateDir(dir); err != nil {
			t.Fatal(err)
		}
	}
	open := filepath.Join(parent, "open")
	if err := os.Mkdir(open, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := PrivateDir(open); err == nil {
		t.Error("adopted a directory that everybody may write to")
	}
	link := filepath.Join(parent, "link")
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, dir).CombinedOutput(); err != nil {
		t.Fatalf("mklink: %v %s", err, out)
	}
	if err := PrivateDir(link); err == nil {
		t.Error("followed a junction")
	}
}
