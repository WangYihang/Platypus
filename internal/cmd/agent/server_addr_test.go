package agent

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/WangYihang/Platypus/pkg/options"
)

func serverOpts(addr string) *options.Options {
	o := &options.Options{}
	if addr != "" {
		o.RemoteHost, o.RemotePort, _ = splitBundleHostPort(addr)
	}
	return o
}

func wantServers(t *testing.T, s *serverAddrs, want ...string) {
	t.Helper()
	if !slices.Equal(s.list, want) || !slices.Equal(readServers(s.dir)[:min(len(want), len(readServers(s.dir)))], want) {
		t.Fatalf("servers = %q, in the file %q; want %q", s.list, readServers(s.dir), want)
	}
}

// An enrolled agent started without --server goes to the server it knows,
// also one that an older agent wrote, and says that it needs one if it knows none.
func TestServerIsRemembered(t *testing.T) {
	enrolled := func(string) bool { return true }
	if err := checkInputs(&options.Options{}, t.TempDir(), enrolled); !errors.Is(err, options.ErrMissingServer) {
		t.Fatalf("no server known: %v", err)
	}
	for _, addr := range []string{"platypus.example.com:9443", "[2001:db8::1]:9443"} {
		dir := t.TempDir()
		rememberServer(quietLogger(), serverOpts(addr), dir)
		got := &options.Options{}
		knownServers(quietLogger(), got, dir)
		if serverOf(got) != addr {
			t.Errorf("recalled %q; want %q", serverOf(got), addr)
		}
		if err := checkInputs(got, dir, enrolled); err != nil {
			t.Error(err)
		}
	}
}

func TestServersAreTriedInTurnLastGoodFirst(t *testing.T) {
	dir := enrolledDir(t, "key")
	s := knownServers(quietLogger(), serverOpts("old.test:443"), dir)
	s.linked()
	s.told([]string{"new.test:443", "OLD.test:443", "lan.test:9443", "no port", "x\ny:1"})
	wantServers(t, s, "old.test:443", "new.test:443", "lan.test:9443")

	s.failed(io.EOF)
	if s.current() != "new.test:443" {
		t.Fatalf("after a failure: %q", s.current())
	}
	if !s.linked() || s.linked() {
		t.Fatal("linked: want a change once")
	}
	wantServers(t, s, "new.test:443", "old.test:443", "lan.test:9443")

	// A start with the old setting, and one with an address that is not known.
	for named, first := range map[string]string{"old.test:443": "new.test:443", "": "new.test:443", "other.test:443": "other.test:443"} {
		opts := serverOpts(named)
		if knownServers(quietLogger(), opts, dir); serverOf(opts) != first {
			t.Errorf("started with %q: %q; want %q", named, serverOf(opts), first)
		}
	}
	// A server with another key: nothing known is its.
	opts := serverOpts("b.test:443")
	opts.ServerKey = "other key"
	wantOnly := knownServers(quietLogger(), opts, dir)
	if !slices.Equal(wantOnly.list, []string{"b.test:443"}) {
		t.Errorf("for another server: %q", wantOnly.list)
	}
}

func TestHeardServerIsKeptOnlyAfterALink(t *testing.T) {
	dir := enrolledDir(t, "key")
	s := knownServers(quietLogger(), serverOpts("old.test:443"), dir)
	s.linked()
	s.hear("bad.test:443")
	s.failed(io.EOF)
	s.hear("later.test:443") // not while the other is tried
	if s.current() != "bad.test:443" {
		t.Fatalf("tries %q", s.current())
	}
	s.failed(io.EOF)
	if s.current() != "old.test:443" {
		t.Fatalf("tries %q", s.current())
	}
	wantServers(t, s, "old.test:443")
	s.hear("new.test:443")
	s.failed(io.EOF)
	s.linked()
	wantServers(t, s, "new.test:443", "old.test:443")
}

func TestTakeNewServer(t *testing.T) {
	dir := enrolledDir(t, "key")
	path := filepath.Join(dir, newServerFile)
	for content, want := range map[string]string{`{"address":"new.test:443"}`: "new.test:443", "{": ""} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := takeNewServer(quietLogger(), dir, true).Address; got != want {
			t.Errorf("%s: %q", content, got)
		}
		if _, err := os.Stat(path); err == nil {
			t.Error("the file is still there")
		}
	}
}

// What an agent has already is no reason to end its link.
func TestNewServerNews(t *testing.T) {
	for name, c := range map[string]struct {
		s    newServer
		want bool
	}{
		"nothing":            {newServer{}, false},
		"the address in use": {newServer{Address: "now.test:443"}, false},
		"another address":    {newServer{Address: "new.test:443"}, true},
		"a new CA":           {newServer{Address: "now.test:443", newCA: true}, true},
		"a key":              {newServer{JoinKey: "k"}, true},
	} {
		if got := c.s.news("now.test:443"); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
	if dir := enrolledDir(t, "key"); newTLSCA(dir, nil) || !newTLSCA(dir, []byte("ca")) {
		t.Error("a CA is not told from none")
	}
}
