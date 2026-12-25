package agent

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/joinkey"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/pkg/options"
)

func testJoinKey(t *testing.T) *joinkey.Key {
	t.Helper()
	pair, err := link.GenerateStaticKey()
	if err != nil {
		t.Fatal(err)
	}
	return &joinkey.Key{ServerKey: link.EncodeServerKey(pair.Public), Token: "plt_" + strings.Repeat("a", 20) + "." + strings.Repeat("b", 20)}
}

func TestReadJoinKey(t *testing.T) {
	dir, key := t.TempDir(), testJoinKey(t)
	write := func(name, text string) string {
		path := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	if k, err := readJoinKey(&options.Options{}, dir); k != nil || err != nil {
		t.Errorf("without one: %v, %v", k, err)
	}
	if k, err := readJoinKey(&options.Options{JoinKeyFile: write("key", key.Text()+"\r\n")}, dir); err != nil || k.Token != key.Token {
		t.Errorf("from a file: %v, %v", k, err)
	}
	if _, err := readJoinKey(&options.Options{JoinKeyFile: filepath.Join(dir, "none")}, dir); err == nil {
		t.Error("no error for a file that is not there")
	}
	if _, err := readJoinKey(&options.Options{JoinKeyFile: write("bad", "pjoin_secrettext")}, dir); err == nil || strings.Contains(err.Error(), "secrettext") {
		t.Errorf("a broken key: %v", err)
	}
}

// The service of Windows gets a copy of the key, and keeps it until it joined.
func TestLeaveJoinKey(t *testing.T) {
	dir, key := t.TempDir(), testJoinKey(t)
	if joins, err := leaveJoinKey(&options.Options{}, dir); joins || err != nil {
		t.Errorf("without a key: %v, %v", joins, err)
	}
	joins, err := leaveJoinKey(&options.Options{JoinKey: key.Text(), RemoteHost: "p.example", RemotePort: 9443}, dir)
	if !joins || err != nil {
		t.Fatalf("%v, %v", joins, err)
	}
	k, err := readJoinKey(&options.Options{}, dir)
	if err != nil || k.Token != key.Token || k.Server != "p.example:9443" {
		t.Errorf("the service reads %+v, %v", k, err)
	}
	if k, err := readJoinKey(&options.Options{Token: "plt_a.b"}, dir); k != nil || err != nil {
		t.Errorf("a token was given, but it reads %v, %v", k, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := joinFirst(ctx, slog.New(slog.DiscardHandler), &options.Options{DataDir: dir}, dir); !errors.Is(err, context.Canceled) {
		t.Errorf("stopped while joining: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, joinKeyFile)); err != nil {
		t.Errorf("the key is gone before the host joined: %v", err)
	}
	if err := forgetJoinKey(dir); err != nil {
		t.Fatal(err)
	}
	if k, err := readJoinKey(&options.Options{}, dir); k != nil || err != nil {
		t.Errorf("after it joined: %v, %v", k, err)
	}
}

// An agent that stopped takes the address of the key, as of an install command,
// and tries those it knows after it. That of a file, read at every start, may be
// one that the server gave up.
func TestJoinAgainTakesTheAddress(t *testing.T) {
	key := testJoinKey(t)
	dir := enrolledDir(t, key.ServerKey)
	if err := os.WriteFile(filepath.Join(dir, serversFile), []byte("old.test:443\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		server string
		want   []string
	}{
		{"", []string{"old.test:443"}},
		{"new.test:443", []string{"new.test:443", "old.test:443"}},
		{"file.test:443", []string{"old.test:443"}},
	} {
		key.Server = c.server
		opts := &options.Options{DataDir: dir, JoinKey: key.Text()}
		if c.server == "file.test:443" {
			opts = &options.Options{DataDir: dir, JoinKeyFile: filepath.Join(t.TempDir(), "key")}
			if err := os.WriteFile(opts.JoinKeyFile, []byte(key.Text()), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if err := joinFirst(t.Context(), slog.New(slog.DiscardHandler), opts, dir); err != nil {
			t.Fatal(err)
		}
		if got := knownServers(slog.New(slog.DiscardHandler), opts, dir).all(); !slices.Equal(got, c.want) {
			t.Errorf("with %q it tries %q, want %q", c.server, got, c.want)
		}
	}
}
