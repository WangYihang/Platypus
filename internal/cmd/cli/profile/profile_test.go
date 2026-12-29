package profile

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/zalando/go-keyring"
)

// brokenKeys is a computer without a key store.
type brokenKeys struct{ systemKeys }

var errNoKeys = errors.New("no key store")

func (brokenKeys) set(string, string) error { return errNoKeys }

func TestStore(t *testing.T) {
	for name, keys := range map[string]keyStore{"key store": systemKeys{}, "file": brokenKeys{}} {
		t.Run(name, func(t *testing.T) {
			keyring.MockInit()
			dir := filepath.Join(t.TempDir(), "new")
			inFile := keys == brokenKeys{}
			s := reopen(t, dir, keys)
			for _, p := range []string{"b", "a"} {
				if why, err := s.SignIn(p, Profile{Server: "https://" + p}, "pat_"+p); err != nil || (why != nil) != inFile {
					t.Fatalf("SignIn: %v, %v", why, err)
				}
			}
			s = reopen(t, dir, keys)
			if s.Current() != "a" || !slices.Equal(s.Names(), []string{"a", "b"}) {
				t.Errorf("current %q of %v", s.Current(), s.Names())
			}
			if err := s.Update("b", Profile{Server: "https://b", Project: "p1"}); err != nil {
				t.Fatal(err)
			}
			if err := s.Use("b"); err != nil {
				t.Fatal(err)
			}
			s = reopen(t, dir, keys)
			p, err := s.Get("b")
			token, tokenErr := s.Token("b")
			if err != nil || tokenErr != nil || p.Project != "p1" || token != "pat_b" || s.Current() != "b" {
				t.Errorf("profile = %+v, %q, %v, %v", p, token, err, tokenErr)
			}
			if why, err := s.SetTerminals("b", "ptm_b"); err != nil || (why != nil) != inFile {
				t.Fatalf("SetTerminals: %v, %v", why, err)
			}
			s = reopen(t, dir, keys)
			if token, err := s.TerminalsToken("b"); token != "ptm_b" || err != nil {
				t.Errorf("terminals: %q, %v", token, err)
			}
			checkFiles(t, dir, inFile)
			if err := s.Remove("b"); err != nil {
				t.Fatal(err)
			}
			if _, err := s.Token("b"); !errors.Is(err, ErrNone) || s.Current() != "" {
				t.Errorf("after Remove: %v, current %q", err, s.Current())
			}
			if err := s.Use("b"); !errors.Is(err, ErrNone) {
				t.Errorf("Use: %v", err)
			}
		})
	}
}

func reopen(t *testing.T, dir string, keys keyStore) *Store {
	t.Helper()
	s, err := openIn(dir, keys)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// checkFiles: the token is only where it belongs, and only its owner reads it.
func checkFiles(t *testing.T, dir string, inFile bool) {
	t.Helper()
	files, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		raw, err := os.ReadFile(filepath.Join(dir, f.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if has := strings.Contains(string(raw), "pat_") || strings.Contains(string(raw), "ptm_"); has != (inFile && f.Name() == tokensFile) {
			t.Errorf("%s has a token: %v", f.Name(), has)
		}
		if info, err := f.Info(); err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
			t.Errorf("%s: %v, %v", f.Name(), info.Mode(), err)
		}
	}
}

// A sign-in with a key store leaves no older token in the file.
func TestSignInAgainWithAKeyStore(t *testing.T) {
	keyring.MockInit()
	dir := t.TempDir()
	if _, err := reopen(t, dir, brokenKeys{}).SignIn("a", Profile{}, "pat_old"); err != nil {
		t.Fatal(err)
	}
	s := reopen(t, dir, systemKeys{})
	if _, err := s.SignIn("a", Profile{}, "pat_new"); err != nil {
		t.Fatal(err)
	}
	if token, err := s.Token("a"); err != nil || token != "pat_new" {
		t.Errorf("token = %q, %v", token, err)
	}
	checkFiles(t, dir, false)
}

func TestDamagedSettings(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, settingsFile), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := openIn(dir, systemKeys{}); err == nil || !strings.Contains(err.Error(), settingsFile) {
		t.Errorf("err = %v", err)
	}
}
