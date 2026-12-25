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

func TestOwnDir(t *testing.T) {
	parent := t.TempDir()
	openToAll(t, parent)
	dir := filepath.Join(parent, "ssh")
	file := filepath.Join(dir, "sshd.exe")
	write := func() {
		t.Helper()
		if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := OwnDir(dir); err != nil || !restricted(t, dir) {
		t.Fatalf("a new one: %v", err)
	}
	write()
	if err := OwnDir(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(file); err != nil || !restricted(t, file) {
		t.Errorf("our own file: %v", err)
	}
	// What others could write is gone.
	openToAll(t, dir)
	if err := OwnDir(dir); err != nil || !restricted(t, dir) {
		t.Fatalf("one open to all: %v", err)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Errorf("the file of others is still there: %v", err)
	}
	// A junction goes, and what it leads to stays.
	other := filepath.Join(parent, "other")
	if err := os.Rename(dir, other); err != nil {
		t.Fatal(err)
	}
	kept := filepath.Join(other, "kept")
	if err := os.WriteFile(kept, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", dir, other).CombinedOutput(); err != nil {
		t.Fatalf("mklink: %v %s", err, out)
	}
	if err := OwnDir(dir); err != nil || !restricted(t, dir) {
		t.Fatalf("a junction: %v", err)
	}
	write()
	if left, _ := os.ReadDir(other); len(left) != 1 {
		t.Errorf("the target of the junction has %v", left)
	}
	// One that cannot be deleted is refused.
	openToAll(t, dir)
	held, err := windows.UTF16PtrFromString(file)
	if err != nil {
		t.Fatal(err)
	}
	h, err := windows.CreateFile(held, windows.GENERIC_READ, 0, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = windows.CloseHandle(h) }()
	if err := OwnDir(dir); err == nil {
		t.Error("took a directory of others that it cannot delete")
	}
}
