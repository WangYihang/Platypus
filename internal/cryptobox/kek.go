// Package cryptobox seals what the server stores encrypted, such as CA keys
// and project secrets, with AES-256-GCM and one key for the installation, the
// KEK. It imports neither pki nor storage, as both use it.
package cryptobox

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/WangYihang/Platypus/internal/log"
)

const (
	// EnvVar has the KEK, 32 bytes in hex. Without one nothing is sealed or
	// opened, instead of being stored in the clear. The name says CA for
	// historical reasons.
	EnvVar = "PLATYPUS_CA_KEK"

	NonceLen = 12 // AES-GCM standard nonce length
	keyLen   = 32 // AES-256
)

// ErrKEKMissing is returned when EnvVar isn't set at the moment we
// need to seal / unseal a value. Handled as "encryption not
// configured" at the admin layer.
var ErrKEKMissing = errors.New("cryptobox: PLATYPUS_CA_KEK not set")

// ErrKEKMalformed is returned when the env var is set but isn't 32
// bytes of hex.
var ErrKEKMalformed = errors.New("cryptobox: PLATYPUS_CA_KEK must be 64 hex chars (32 bytes)")

// FilePath, when set, is where readKEK finds the KEK if EnvVar is unset, and
// writes a new one (0600) if the file is missing. The server sets it to
// "<data-dir>/ca.kek", so that it starts without configuration.
//
// The key is then next to the database: whoever can read the volume can read
// the secrets. Set EnvVar in production.
var FilePath string

var autoWarnOnce sync.Once

// Seal encrypts plaintext under the configured KEK with a fresh
// 12-byte nonce. Returns (nonce, ciphertext) separately so callers
// can persist them in distinct columns.
func Seal(plaintext []byte) (nonce, ciphertext []byte, err error) {
	kek, err := readKEK()
	if err != nil {
		return nil, nil, err
	}
	return aesGCMSeal(kek, plaintext)
}

// Open is the inverse of Seal. (nonce, ciphertext) → plaintext or
// error.
func Open(nonce, ciphertext []byte) ([]byte, error) {
	kek, err := readKEK()
	if err != nil {
		return nil, err
	}
	return aesGCMOpen(kek, nonce, ciphertext)
}

// Derive returns a key for one purpose other than sealing. It is always the
// same for a KEK and a purpose, and tells nothing about the KEK.
func Derive(purpose string) ([]byte, error) {
	kek, err := readKEK()
	if err != nil {
		return nil, err
	}
	return derive(kek, purpose), nil
}

func derive(kek []byte, purpose string) []byte {
	mac := hmac.New(sha256.New, kek)
	mac.Write([]byte(purpose))
	return mac.Sum(nil)
}

// Mark is a short value that is the same for the same KEK (64 hex
// characters) and tells nothing about it, to see whether two are the same.
func Mark(raw string) (string, error) {
	kek, err := decodeKEK(raw)
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(derive(kek, "platypus-kek-mark/v1")[:8]), nil
}

// OpenWith is Open with raw as the KEK, to see whether it is the right one.
func OpenWith(raw string, nonce, ciphertext []byte) ([]byte, error) {
	kek, err := decodeKEK(raw)
	if err != nil {
		return nil, err
	}
	return aesGCMOpen(kek, nonce, ciphertext)
}

// KEK is the KEK that is in use, as hex: for a backup, which is worthless
// without it.
func KEK() (string, error) {
	kek, err := readKEK()
	return hex.EncodeToString(kek), err
}

// readKEK takes the KEK from EnvVar, else from the file at FilePath, else
// makes one there and warns. It returns ErrKEKMissing without any of them, and
// ErrKEKMalformed for a value that is not 32 bytes of hex.
func readKEK() ([]byte, error) {
	if raw := os.Getenv(EnvVar); raw != "" {
		return decodeKEK(raw)
	}
	if FilePath == "" {
		return nil, ErrKEKMissing
	}

	data, err := os.ReadFile(FilePath)
	if err == nil {
		return decodeKEK(strings.TrimSpace(string(data)))
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("cryptobox: read kek file %q: %w", FilePath, err)
	}

	kek := make([]byte, keyLen)
	if _, err := rand.Read(kek); err != nil {
		return nil, fmt.Errorf("cryptobox: generate kek: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(FilePath), 0o700); err != nil {
		return nil, fmt.Errorf("cryptobox: create kek dir: %w", err)
	}
	encoded := hex.EncodeToString(kek) + "\n"
	if err := os.WriteFile(FilePath, []byte(encoded), 0o600); err != nil {
		return nil, fmt.Errorf("cryptobox: write kek file %q: %w", FilePath, err)
	}
	autoWarnOnce.Do(func() {
		log.L.Warn("auto_generated_ca_kek",
			"path", FilePath,
			"hint", "set PLATYPUS_CA_KEK in production to keep the key outside the data volume",
		)
	})
	return kek, nil
}

func decodeKEK(raw string) ([]byte, error) {
	kek, err := hex.DecodeString(raw)
	if err != nil || len(kek) != keyLen {
		return nil, ErrKEKMalformed
	}
	return kek, nil
}

func aesGCMSeal(kek, plaintext []byte) (nonce, ciphertext []byte, err error) {
	block, err := aes.NewCipher(kek)
	if err != nil {
		return nil, nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, nil, err
	}
	nonce = make([]byte, NonceLen)
	if _, err := rand.Read(nonce); err != nil {
		return nil, nil, err
	}
	ciphertext = gcm.Seal(nil, nonce, plaintext, nil)
	return nonce, ciphertext, nil
}

func aesGCMOpen(kek, nonce, ct []byte) ([]byte, error) {
	block, err := aes.NewCipher(kek)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return gcm.Open(nil, nonce, ct, nil)
}

// ValidateKEK reports whether raw is a well-formed KEK: 64 hex
// characters decoding to 32 bytes. Used for startup validation so a
// malformed key fails at boot rather than at the first seal.
func ValidateKEK(raw string) error {
	_, err := decodeKEK(raw)
	return err
}

// Check loads the KEK through the normal resolution order (env, then
// FilePath, generating the file when it is missing) and reports any
// error. Call it once at startup so an unreadable or unwritable key
// file fails fast instead of on the first seal.
func Check() error {
	_, err := readKEK()
	return err
}
