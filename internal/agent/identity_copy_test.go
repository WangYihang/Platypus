package agent

import (
	"crypto/ed25519"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// otherAgent writes the state of an enrolled agent, with more in it than an
// identity, and returns its root and the name of the identity.
func otherAgent(t *testing.T) (root, fp string) {
	t.Helper()
	root = t.TempDir()
	ca := mintCAPEM(t, "ca")
	fp, err := CAFingerprint(ca)
	if err != nil {
		t.Fatal(err)
	}
	_, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	dir := IdentitySubdir(root, fp)
	for _, err := range []error{
		SaveIdentity(dir, key, []byte("cert"), ca),
		SaveServerTrust(dir, []string{"server-key"}, nil),
		WriteActive(root, fp),
		os.WriteFile(filepath.Join(root, "server"), []byte("h:1"), 0o600),
		os.MkdirAll(filepath.Join(root, "plugins", "x"), 0o700),
		os.WriteFile(filepath.Join(dir, "other"), nil, 0o600),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	return root, fp
}

func copyIdentity(t *testing.T, from, to string) (bool, error) {
	t.Helper()
	root, err := OpenStateRoot(from)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	return CopyIdentity(root, to, "server")
}

func TestCopyIdentity(t *testing.T) {
	from, fp := otherAgent(t)
	to := t.TempDir()
	if ok, err := copyIdentity(t, from, to); !ok || err != nil {
		t.Fatalf("copied %v, %v", ok, err)
	}
	was, _ := LoadActiveIdentity(from)
	is, err := LoadActiveIdentity(to)
	if err != nil || !is.PrivateKey.Equal(was.PrivateKey) || !slices.Equal(is.ServerKeys, was.ServerKeys) {
		t.Errorf("the copy is another identity: %+v, %v", is, err)
	}
	// Nothing but the identity: plugins come from the server.
	names := func(dir string) (out []string) {
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			out = append(out, e.Name())
		}
		return out
	}
	want := []string{fp, "active", "server"}
	slices.Sort(want) // fp is random
	if got := names(to); !slices.Equal(got, want) {
		t.Errorf("root has %q", got)
	}
	if got := names(IdentitySubdir(to, fp)); !slices.Equal(got, []string{crtFileName, keyFileName, caFileName, serverKeysFileName}) {
		t.Errorf("identity has %q", got)
	}
	if ok, err := copyIdentity(t, t.TempDir(), t.TempDir()); ok || err != nil {
		t.Errorf("an empty directory: copied %v, %v", ok, err)
	}
}

// The other agent's directory may belong to an ordinary user: what it names
// must not lead to files elsewhere.
func TestCopyIdentity_Refuses(t *testing.T) {
	for name, change := range map[string]func(root, fp string) error{
		"link to a file": func(root, fp string) error {
			key := filepath.Join(root, fp, keyFileName)
			if err := os.Rename(key, filepath.Join(root, "key")); err != nil {
				return err
			}
			return os.Symlink(filepath.Join(root, "key"), key)
		},
		"link to a directory": func(root, fp string) error {
			if err := os.Rename(filepath.Join(root, fp), filepath.Join(root, "id")); err != nil {
				return err
			}
			return os.Symlink("id", filepath.Join(root, fp))
		},
		"path as identity": func(root, _ string) error {
			return os.WriteFile(filepath.Join(root, "active"), []byte("../x"), 0o600)
		},
		"huge file": func(root, _ string) error { return os.Truncate(filepath.Join(root, "server"), maxIdentityFile+1) },
		"no key":    func(root, fp string) error { return os.Remove(filepath.Join(root, fp, keyFileName)) },
	} {
		t.Run(name, func(t *testing.T) {
			from, fp := otherAgent(t)
			if err := change(from, fp); err != nil {
				t.Skip(err) // links need a privilege on Windows
			}
			to := t.TempDir()
			if ok, err := copyIdentity(t, from, to); ok || err == nil {
				t.Errorf("copied %v, %v", ok, err)
			}
			if HasPersistedIdentity(to) {
				t.Error("left an identity that would be used")
			}
		})
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(t.TempDir(), link); err != nil {
		t.Skip(err)
	}
	if root, err := OpenStateRoot(link); err == nil {
		_ = root.Close()
		t.Error("a link as the directory was followed")
	}
}
