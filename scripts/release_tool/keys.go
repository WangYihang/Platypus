package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// keygen writes a new release keypair. It never overwrites: a lost or
// replaced key would orphan every agent that trusts the old one.
func keygen(secretPath, pubPath string, out io.Writer) error {
	for _, p := range []string{secretPath, pubPath} {
		if _, err := os.Stat(p); err == nil {
			return fmt.Errorf("%s already exists; refusing to overwrite (a new key would orphan every agent built with the old one)", p)
		}
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	der, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(secretPath), 0o700); err != nil {
		return err
	}
	// O_EXCL: still refuse if the file appeared since the check.
	f, err := os.OpenFile(secretPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if err := pem.Encode(f, &pem.Block{Type: "PRIVATE KEY", Bytes: der}); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	encoded := base64.StdEncoding.EncodeToString(pub)
	if err := os.WriteFile(pubPath, []byte(encoded+"\n"), 0o644); err != nil { //nolint:gosec // G306: a public key, committed
		return err
	}
	_, _ = fmt.Fprintf(out, "Release signing key written:\n  secret %s (mode 0600, gitignored; back it up offline now)\n  public %s = %s (commit this)\n", secretPath, pubPath, encoded)
	return nil
}

func loadSecret(path string) (ed25519.PrivateKey, error) {
	raw, err := os.ReadFile(path) //nolint:gosec // G304: operator-given path
	if err != nil {
		return nil, fmt.Errorf("release signing secret: %w (run `task release:keygen` once, or restore it from your backup)", err)
	}
	block, _ := pem.Decode(raw)
	if block == nil {
		return nil, fmt.Errorf("%s: no PEM block", path)
	}
	key, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	ed, ok := key.(ed25519.PrivateKey)
	if !ok {
		return nil, fmt.Errorf("%s: not an Ed25519 key", path)
	}
	return ed, nil
}

func loadPub(path string) (ed25519.PublicKey, error) {
	raw, err := os.ReadFile(path) //nolint:gosec // G304: operator-given path
	if err != nil {
		return nil, fmt.Errorf("release public key: %w (commit the file `task release:keygen` wrote)", err)
	}
	key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(raw)))
	if err != nil || len(key) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("%s: not a base64 Ed25519 public key", path)
	}
	return ed25519.PublicKey(key), nil
}

// checkPair fails unless secret and pub are the two halves of one key.
func checkPair(secretPath, pubPath string) error {
	priv, err := loadSecret(secretPath)
	if err != nil {
		return err
	}
	pub, err := loadPub(pubPath)
	if err != nil {
		return err
	}
	if !pub.Equal(priv.Public()) {
		return errors.New(secretPath + " does not match " + pubPath)
	}
	return nil
}
