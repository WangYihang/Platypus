// Package profile keeps where platypus-cli is signed in: a server, a user and
// a project for each name. The tokens are in the key store of the computer.
package profile

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"time"
)

const (
	folder       = "platypus-cli"
	settingsFile = "cli.json"
)

// ErrNone: there is no profile of that name, or none at all.
var ErrNone = errors.New("no such profile")

// Profile is one user on one server.
type Profile struct {
	Server string `json:"server"`
	User   string `json:"user,omitzero"`
	// Project is the ID of the project to work with; empty for the only one.
	Project     string `json:"project,omitzero"`
	ProjectName string `json:"project_name,omitzero"`
	// CA is a certificate authority (PEM) to trust besides the usual ones.
	CA string `json:"ca,omitzero"`
	// Expires is the end of the token, if it is known.
	Expires time.Time `json:"expires,omitzero"`
	// Made: login made the token, so logout may revoke it.
	Made bool `json:"made,omitzero"`
	// InFile: the token is in a file, as there is no key store.
	InFile bool `json:"in_file,omitzero"`
}

type settings struct {
	Current  string             `json:"current,omitzero"`
	Profiles map[string]Profile `json:"profiles"`
}

// Store is where the profiles are kept. Two programs that change it at once
// may lose one of the changes, but never damage it.
type Store struct {
	dir  string
	keys keyStore
	data settings
}

// Open reads the profiles of the user of this computer.
func Open() (*Store, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return nil, fmt.Errorf("no folder for the settings: %w", err)
	}
	return openIn(filepath.Join(base, folder), systemKeys{})
}

func openIn(dir string, keys keyStore) (*Store, error) {
	s := &Store{dir: dir, keys: keys, data: settings{Profiles: map[string]Profile{}}}
	if err := readJSON(filepath.Join(dir, settingsFile), &s.data); err != nil {
		return nil, err
	}
	return s, nil
}

// Names are the names of all profiles, in order.
func (s *Store) Names() []string { return slices.Sorted(maps.Keys(s.data.Profiles)) }

// Current is the name of the profile in use, or "".
func (s *Store) Current() string { return s.data.Current }

// Get is the profile called name.
func (s *Store) Get(name string) (Profile, error) {
	p, ok := s.data.Profiles[name]
	if !ok {
		return Profile{}, fmt.Errorf("%w: %q", ErrNone, name)
	}
	return p, nil
}

// Use makes name the profile in use.
func (s *Store) Use(name string) error {
	if _, err := s.Get(name); err != nil {
		return err
	}
	s.data.Current = name
	return s.save()
}

// Update replaces the settings of a profile and keeps its token.
func (s *Store) Update(name string, p Profile) error {
	old, err := s.Get(name)
	if err != nil {
		return err
	}
	p.InFile = old.InFile
	s.data.Profiles[name] = p
	return s.save()
}

// SignIn stores a profile with its token and makes it the one in use. The
// result says why the token is in a file, if it is.
func (s *Store) SignIn(name string, p Profile, token string) (noKeyStore, err error) {
	noKeyStore = s.keys.set(name, token)
	p.InFile = noKeyStore != nil
	if p.InFile {
		err = s.setInFile(name, token)
	} else {
		err = s.removeFromFile(name) // of an earlier sign-in
	}
	if err != nil {
		return noKeyStore, err
	}
	s.data.Profiles[name], s.data.Current = p, name
	return noKeyStore, s.save()
}

// Token is the token of the profile called name.
func (s *Store) Token(name string) (string, error) {
	p, err := s.Get(name)
	if err != nil {
		return "", err
	}
	if !p.InFile {
		token, err := s.keys.get(name)
		if err != nil {
			return "", fmt.Errorf("the token of the profile %q cannot be read from the key store: %w", name, err)
		}
		return token, nil
	}
	tokens, err := s.tokens()
	if err != nil {
		return "", err
	}
	if tokens[name] == "" {
		return "", fmt.Errorf("the token of the profile %q is not in %s any more", name, s.TokenFile())
	}
	return tokens[name], nil
}

// Remove deletes the profile called name and its token.
func (s *Store) Remove(name string) error {
	p, err := s.Get(name)
	if err != nil {
		return err
	}
	if p.InFile {
		err = s.removeFromFile(name)
	} else {
		err = s.keys.remove(name)
	}
	if err != nil {
		return err
	}
	delete(s.data.Profiles, name)
	if s.data.Current == name {
		s.data.Current = ""
	}
	return s.save()
}

func (s *Store) save() error { return s.writeJSON(settingsFile, s.data) }

// readJSON leaves v as it is if there is no such file.
func readJSON(file string, v any) error {
	raw, err := os.ReadFile(file) //nolint:gosec // G304: a file of our own folder
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := json.Unmarshal(raw, v); err != nil {
		return fmt.Errorf("%s: %w", file, err)
	}
	return nil
}

// writeJSON replaces a file at once. Only its owner can read it.
func (s *Store) writeJSON(name string, v any) error {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(s.dir, name+".*") // with mode 0600
	if err != nil {
		return err
	}
	_, err = f.Write(append(raw, '\n'))
	if err = errors.Join(err, f.Close()); err == nil {
		err = os.Rename(f.Name(), filepath.Join(s.dir, name))
	}
	if err != nil {
		return errors.Join(err, os.Remove(f.Name()))
	}
	return nil
}
