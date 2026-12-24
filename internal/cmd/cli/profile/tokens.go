package profile

import (
	"errors"
	"path/filepath"
	"time"

	"github.com/zalando/go-keyring"
)

const tokensFile = "tokens.json"

// keyStore keeps a token by the name of its profile.
type keyStore interface {
	get(name string) (string, error)
	set(name, token string) error
	remove(name string) error
}

// systemKeys is Secret Service, Keychain or Credential Manager.
type systemKeys struct{}

// keyStoreWait is how long the key store may take: it may ask the user to
// unlock it, but on some systems it never answers.
const keyStoreWait = time.Minute

var errNoAnswer = errors.New("it does not answer")

func (systemKeys) get(name string) (string, error) {
	return answered(func() (string, error) { return keyring.Get(folder, name) })
}

func (systemKeys) set(name, token string) error {
	_, err := answered(func() (string, error) { return "", keyring.Set(folder, name, token) })
	return err
}

func (systemKeys) remove(name string) error {
	_, err := answered(func() (string, error) { return "", keyring.Delete(folder, name) })
	if errors.Is(err, keyring.ErrNotFound) {
		return nil
	}
	return err
}

func answered(ask func() (string, error)) (string, error) {
	type answer struct {
		token string
		err   error
	}
	got := make(chan answer, 1)
	go func() {
		token, err := ask()
		got <- answer{token, err}
	}()
	select {
	case a := <-got:
		return a.token, a.err
	case <-time.After(keyStoreWait):
		return "", errNoAnswer
	}
}

// TokenFile is where the tokens are on a computer without a key store.
func (s *Store) TokenFile() string { return filepath.Join(s.dir, tokensFile) }

func (s *Store) tokens() (map[string]string, error) {
	tokens := map[string]string{}
	return tokens, readJSON(s.TokenFile(), &tokens)
}

func (s *Store) setInFile(name, token string) error {
	tokens, err := s.tokens()
	if err != nil {
		return err
	}
	tokens[name] = token
	return s.writeJSON(tokensFile, tokens)
}

func (s *Store) removeFromFile(name string) error {
	tokens, err := s.tokens()
	if err != nil || tokens[name] == "" {
		return err
	}
	delete(tokens, name)
	return s.writeJSON(tokensFile, tokens)
}
