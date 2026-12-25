package agent

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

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

// The address in a key comes first if somebody asks for it: on the command line,
// with "join" or with the installation of the service. That of a file, read at
// every start, may be one that the server gave up: it comes last.
func TestAddressOfTheKey(t *testing.T) {
	key := testJoinKey(t)
	dir := enrolledDir(t, key.ServerKey)
	if err := os.WriteFile(filepath.Join(dir, serversFile), []byte("old.test:443\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	file := func(server string) string {
		k := *key
		k.Server = server
		path := filepath.Join(t.TempDir(), "key")
		if err := os.WriteFile(path, []byte(k.Text()), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	inKey := *key
	inKey.Server = "new.test:443"
	first, last := []string{"new.test:443", "old.test:443"}, []string{"old.test:443", "new.test:443"}
	for name, c := range map[string]struct {
		opts options.Options
		want []string
	}{
		"command line":             {options.Options{JoinKey: inKey.Text()}, first},
		"without an address":       {options.Options{JoinKey: key.Text()}, []string{"old.test:443"}},
		"file, join":               {options.Options{JoinKeyFile: file("new.test:443"), Join: true}, first},
		"file, service install":    {options.Options{JoinKeyFile: file("new.test:443"), Service: "install"}, first},
		"file, ordinary start":     {options.Options{JoinKeyFile: file("new.test:443")}, last},
		"file, known already":      {options.Options{JoinKeyFile: file("old.test:443")}, []string{"old.test:443"}},
		"file, without an address": {options.Options{JoinKeyFile: file("")}, []string{"old.test:443"}},
	} {
		t.Run(name, func(t *testing.T) {
			opts := &c.opts
			opts.DataDir = dir
			// What gives a running agent the address, and installs the service.
			o, same := forSameServer(opts, dir)
			if !same || (serverOf(&o) == "new.test:443") != slices.Equal(c.want, first) {
				t.Errorf("same server: %v, address %q", same, serverOf(&o))
			}
			if err := joinFirst(t.Context(), slog.New(slog.DiscardHandler), opts, dir); err != nil {
				t.Fatal(err)
			}
			if got := knownServers(slog.New(slog.DiscardHandler), opts, dir).all(); !slices.Equal(got, c.want) {
				t.Errorf("tries %q, want %q", got, c.want)
			}
		})
	}
}

// An agent whose key was deleted after it joined does not end when its
// certificate has expired: "join" with a new key has to find it.
func TestExpiredWithoutItsKey(t *testing.T) {
	dir := enrolledUntil(t, "key", -time.Minute)
	opts := &options.Options{DataDir: dir, JoinKeyFile: filepath.Join(dir, "gone")}
	if err := joinFirst(t.Context(), slog.New(slog.DiscardHandler), opts, dir); err != nil {
		t.Error(err)
	}
	if err := joinFirst(t.Context(), slog.New(slog.DiscardHandler), opts, t.TempDir()); err == nil {
		t.Error("a new host without its key goes on")
	}
}

// A key given to an agent that waits without a good identity is used in place of
// the one that starts it; one that somebody typed there stays.
func TestTakeKey(t *testing.T) {
	dir, old, given := t.TempDir(), testJoinKey(t), testJoinKey(t)
	give := func() {
		data, _ := json.Marshal(newServer{JoinKey: given.Text()})
		if err := os.WriteFile(filepath.Join(dir, newServerFile), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	start := &options.Options{JoinKey: old.Text()}
	give()
	if s := takeNewServer(quietLogger(), dir, false); s.JoinKey != "" || !fileExists(filepath.Join(dir, newServerFile)) {
		t.Errorf("the command took %+v", s)
	}
	if s := takeNewServer(quietLogger(), dir, true); s.JoinKey == "" || fileExists(filepath.Join(dir, newServerFile)) {
		t.Errorf("the service took %+v", s)
	}
	if k, err := readJoinKey(start, dir); err != nil || k.ServerKey != given.ServerKey {
		t.Errorf("the service starts with %v, %v", k, err)
	}
	if k, err := readJoinKey(&options.Options{JoinKey: old.Text(), Join: true}, dir); err != nil || k.ServerKey != old.ServerKey {
		t.Errorf("the command starts with %v, %v", k, err)
	}
}
