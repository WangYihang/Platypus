package agent

import (
	"errors"
	"testing"

	"github.com/WangYihang/Platypus/pkg/options"
)

// An enrolled agent started without --server goes to the server it knows,
// and says that it needs one if it knows none.
func TestServerIsRemembered(t *testing.T) {
	dir := t.TempDir()
	enrolled := func(string) bool { return true }
	if err := checkInputs(&options.Options{}, dir, enrolled); !errors.Is(err, options.ErrMissingServer) {
		t.Fatalf("no server known: %v", err)
	}
	for _, host := range []string{"platypus.example.com", "[2001:db8::1]"} {
		rememberServer(quietLogger(), &options.Options{RemoteHost: host, RemotePort: 9443}, dir)
		got := &options.Options{}
		recallServer(got, dir)
		if got.RemoteHost != host || got.RemotePort != 9443 {
			t.Errorf("recalled %q %d; want %q", got.RemoteHost, got.RemotePort, host)
		}
		if err := checkInputs(got, dir, enrolled); err != nil {
			t.Error(err)
		}
	}
	named := &options.Options{RemoteHost: "new.example.com", RemotePort: 443}
	if recallServer(named, dir); named.RemoteHost != "new.example.com" {
		t.Errorf("--server was replaced by %q", named.RemoteHost)
	}
}
