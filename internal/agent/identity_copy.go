package agent

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// maxIdentityFile bounds what CopyIdentity reads: its files are some
// kilobytes at most.
const maxIdentityFile = 1 << 20

// OpenStateRoot opens the state root dir of another agent. A link is refused.
func OpenStateRoot(dir string) (*os.Root, error) {
	fi, err := os.Lstat(dir)
	if err != nil {
		return nil, err
	}
	if !fi.IsDir() {
		return nil, fmt.Errorf("%s is not a directory (links are not followed)", dir)
	}
	return os.OpenRoot(dir)
}

// CheckRegular fails unless name in root is a regular file.
func CheckRegular(root *os.Root, name string) error {
	fi, err := root.Lstat(name)
	if err == nil && !fi.Mode().IsRegular() {
		err = fmt.Errorf("%s is not a regular file", filepath.Join(root.Name(), name))
	}
	return err
}

// CopyIdentity copies the active identity in from, the state of another
// agent, to the state root to, with the entries more of that root: what
// makes the agent of to the same host for the server, and nothing else. It
// reports whether there was an identity. from may belong to somebody who is
// trusted less, so only regular files are read, and from is not changed.
func CopyIdentity(from *os.Root, to string, more ...string) (bool, error) {
	active, err := readRegular(from, activeFile)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	fp := strings.TrimSpace(string(active))
	if !fingerprintName.MatchString(fp) {
		return false, fmt.Errorf("%s names no identity", filepath.Join(from.Name(), activeFile))
	}
	if fi, err := from.Lstat(fp); err != nil {
		return false, err
	} else if !fi.IsDir() {
		return false, fmt.Errorf("%s is not a directory", filepath.Join(from.Name(), fp))
	}
	if err := os.MkdirAll(IdentitySubdir(to, fp), 0o700); err != nil {
		return false, err
	}
	required := []string{keyFileName, crtFileName, caFileName}
	for i, name := range append(required, serverKeysFileName, tlsCAFileName) {
		if err := copyRegular(from, to, filepath.Join(fp, name), i < len(required)); err != nil {
			return false, err
		}
	}
	for _, name := range more {
		if err := copyRegular(from, to, name, false); err != nil {
			return false, err
		}
	}
	if _, err := LoadIdentity(IdentitySubdir(to, fp)); err != nil {
		return false, err
	}
	// Last: it is what makes the copy an identity.
	return true, WriteActive(to, fp)
}

func copyRegular(from *os.Root, to, name string, required bool) error {
	body, err := readRegular(from, name)
	if errors.Is(err, fs.ErrNotExist) && !required {
		return nil
	}
	if err != nil {
		return err
	}
	return writeFileAtomic(filepath.Join(to, name), body)
}

func readRegular(root *os.Root, name string) ([]byte, error) {
	if err := CheckRegular(root, name); err != nil {
		return nil, err
	}
	f, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	body, err := io.ReadAll(io.LimitReader(f, maxIdentityFile+1))
	if err == nil && len(body) > maxIdentityFile {
		err = fmt.Errorf("%s is too large", f.Name())
	}
	return body, err
}
