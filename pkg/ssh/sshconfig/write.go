package sshconfig

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

func (f File) include() string { return "Include " + f.Name }

// write writes our file, and the line that includes it at the top of the
// user's, as what comes first counts.
func (f File) write(text string) error {
	if err := os.MkdirAll(f.Dir, 0o700); err != nil {
		return err
	}
	if err := replaceFile(filepath.Join(f.Dir, f.Name), []byte(text)); err != nil {
		return err
	}
	config := filepath.Join(f.Dir, "config")
	old, err := os.ReadFile(config) //nolint:gosec // G304: the user's own configuration
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	for line := range strings.Lines(string(old)) {
		if strings.TrimSpace(line) == f.include() {
			return nil
		}
	}
	return replaceFile(config, append([]byte(f.include()+"\n"), old...))
}

func (f File) remove() error {
	config := filepath.Join(f.Dir, "config")
	old, err := os.ReadFile(config) //nolint:gosec // G304: the user's own configuration
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	var kept strings.Builder
	for line := range strings.Lines(string(old)) {
		if strings.TrimSpace(line) != f.include() {
			kept.WriteString(line)
		}
	}
	if kept.Len() != len(old) {
		if err := replaceFile(config, []byte(kept.String())); err != nil {
			return err
		}
	}
	if err := os.Remove(filepath.Join(f.Dir, f.Name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// replaceFile writes a file at once, so that nobody finds half of it. A link
// stays one, as people keep their configuration in a repository.
func replaceFile(file string, text []byte) error {
	if target, err := filepath.EvalSymlinks(file); err == nil {
		file = target
	}
	mode := fs.FileMode(0o600)
	if old, err := os.Stat(file); err == nil {
		mode = old.Mode().Perm()
	}
	tmp, err := os.CreateTemp(filepath.Dir(file), filepath.Base(file)+".*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }() // gone if all went well
	_, err = tmp.Write(text)
	if err = errors.Join(err, tmp.Chmod(mode), tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), file)
}
