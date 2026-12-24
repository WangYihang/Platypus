package server

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/utils/config"
)

func TestBackupCommand(t *testing.T) {
	ctx := context.Background()
	cfg := &config.Options{DataDir: t.TempDir(), CAKEK: strings.Repeat("ab", 32)}
	db, err := storage.Open(cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	dir := t.TempDir()
	secret := filepath.Join(dir, "password")
	if err := os.WriteFile(secret, []byte("correct horse\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(cfg.DataDir, "plugin-artifacts/a"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"plugin-artifacts/a/1", "plugin-artifacts/2"} {
		if err := os.WriteFile(filepath.Join(cfg.DataDir, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	flags := passwordFlags{PasswordFile: secret}
	out := filepath.Join(dir, "server.tar.gz.age")

	var said bytes.Buffer
	if err := makeBackup(ctx, cfg, backupCmd{passwordFlags: flags, Output: out}, io.Discard, &said); err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(said.String(), passwordWarning); n != 2 {
		t.Errorf("warned %d times of the password, want before and after:\n%s", n, &said)
	}
	for _, want := range []string{"In it        platypus.db, files: 1, ", "In it        keys, files: 1, ", "In it        plugin-artifacts, files: 2, "} {
		if !strings.Contains(said.String(), want) {
			t.Errorf("does not say %q:\n%s", want, &said)
		}
	}
	st, err := os.Stat(out)
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Errorf("%v, %v", st, err)
	}
	var last storage.LastBackup
	if ok, err := db.State(ctx, storage.StateLastBackup, &last); !ok || err != nil || last.Bytes != st.Size() {
		t.Errorf("the server knows of %+v, %v", last, err)
	}
	var kek bytes.Buffer
	if err := restoreBackup(ctx, cfg, restoreCmd{passwordFlags: flags, File: out, PrintKEK: true}, nil, &kek, io.Discard); err != nil || kek.String() != cfg.CAKEK+"\n" {
		t.Errorf("--print-kek: %q, %v", &kek, err)
	}
	if err := makeBackup(ctx, cfg, backupCmd{Output: filepath.Join(cfg.DataDir, "x"), NoEncryption: true}, nil, io.Discard); err == nil {
		t.Error("wrote into the data directory")
	}
	// Eleven characters, though more bytes. A restore takes any password.
	short := passwordFlags{Password: "éééééééé123"}
	if err := makeBackup(ctx, cfg, backupCmd{passwordFlags: short, Output: out}, nil, io.Discard); err == nil || !strings.Contains(err.Error(), "12 characters") {
		t.Errorf("a short password: %v", err)
	}
	if _, err := short.password(ctx, io.Discard, false); err != nil {
		t.Errorf("a short password for a restore: %v", err)
	}
}

// A backup that fails keeps the good one of before, and does not look like one.
func TestWriteWhole(t *testing.T) {
	path := filepath.Join(t.TempDir(), "backup")
	if err := os.WriteFile(path, []byte("before"), 0o600); err != nil {
		t.Fatal(err)
	}
	broken := errors.New("broken")
	err := writeWhole(path, func(w io.Writer) error { _, _ = w.Write([]byte("half")); return broken })
	if got, _ := os.ReadFile(path); !errors.Is(err, broken) || string(got) != "before" {
		t.Errorf("%q, %v", got, err)
	}
	if _, err := os.Stat(path + ".part"); err == nil {
		t.Error("the half is still there")
	}
}
