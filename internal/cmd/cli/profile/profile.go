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
	// Terminals says where the sign-in for terminals is, if there is one.
	Terminals Place `json:"terminals,omitzero"`
}

// Place is where a token is kept.
type Place string

const (
	InKeyStore Place = "key_store"
	InFile     Place = "file"
)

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
	p.InFile, p.Terminals = old.InFile, old.Terminals
	s.data.Profiles[name] = p
	return s.save()
}

// SignIn stores a profile with its token and makes it the one in use. The
// result says why the token is in a file, if it is.
func (s *Store) SignIn(name string, p Profile, token string) (noKeyStore, err error) {
	if noKeyStore, err = s.set(name, token); err != nil {
		return noKeyStore, err
	}
	p.InFile = noKeyStore != nil
	s.data.Profiles[name], s.data.Current = p, name
	return noKeyStore, s.save()
}

// Token is the token of the profile called name.
func (s *Store) Token(name string) (string, error) {
	p, err := s.Get(name)
	if err != nil {
		return "", err
	}
	token, err := s.get(name, p.InFile)
	if err != nil {
		return "", fmt.Errorf("the token of the profile %q: %w", name, err)
	}
	return token, nil
}

// ofTerminals is the name under which the sign-in for terminals of a profile is.
func ofTerminals(name string) string { return "terminals of " + name }

// SetTerminals keeps the sign-in for terminals of a profile, or none for "". The
// result is as that of SignIn.
func (s *Store) SetTerminals(name, token string) (noKeyStore, err error) {
	p, err := s.Get(name)
	if err != nil {
		return nil, err
	}
	switch {
	case token != "":
		if noKeyStore, err = s.set(ofTerminals(name), token); noKeyStore == nil {
			p.Terminals = InKeyStore
		} else {
			p.Terminals = InFile
		}
	case p.Terminals != "":
		err = s.remove(ofTerminals(name), p.Terminals == InFile)
		p.Terminals = ""
	}
	if err != nil {
		return noKeyStore, err
	}
	s.data.Profiles[name] = p
	return noKeyStore, s.save()
}

// TerminalsToken is the sign-in for terminals of a profile, or "".
func (s *Store) TerminalsToken(name string) (string, error) {
	p, err := s.Get(name)
	if err != nil || p.Terminals == "" {
		return "", err
	}
	token, err := s.get(ofTerminals(name), p.Terminals == InFile)
	if err != nil {
		return "", fmt.Errorf("the sign-in for terminals of the profile %q: %w", name, err)
	}
	return token, nil
}

// Remove deletes the profile called name and its tokens.
func (s *Store) Remove(name string) error {
	p, err := s.Get(name)
	if err != nil {
		return err
	}
	if _, err := s.SetTerminals(name, ""); err != nil {
		return err
	}
	if err := s.remove(name, p.InFile); err != nil {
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
