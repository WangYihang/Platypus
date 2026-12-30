package agent

import (
	"testing"

	"github.com/WangYihang/Platypus/internal/agent/lookonly"
	"github.com/WangYihang/Platypus/pkg/options"
)

// The service starts without the environment of the install command, so the
// installer leaves the mark that it reads.
func TestLookOnlyFromCommand(t *testing.T) {
	for value, want := range map[string]bool{"": false, "0": false, "1": true} {
		t.Setenv(options.EnvLookOnly, value)
		data := t.TempDir()
		if err := lookOnlyFromCommand(data); err != nil {
			t.Fatal(err)
		}
		if got := lookonly.Read(data).Set; got != want {
			t.Errorf("%s=%q: set %v, want %v", options.EnvLookOnly, value, got, want)
		}
	}
}
