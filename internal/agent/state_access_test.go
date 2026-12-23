package agent

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestForeignState(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"active", "active.tmp", "agent.lock", "plugins", "0123456789abcdef", "notes.txt", "0123"} {
		if err := os.WriteFile(filepath.Join(root, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	own, foreign, err := foreignState(root, []string{"agent.lock"})
	if err != nil || !slices.Equal(foreign, []string{"0123", "notes.txt"}) ||
		!slices.Equal(own, []string{"0123456789abcdef", "active", "active.tmp", "agent.lock", "plugins"}) {
		t.Errorf("own %q, foreign %q, %v", own, foreign, err)
	}
}
