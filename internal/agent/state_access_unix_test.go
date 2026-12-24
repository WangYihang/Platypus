//go:build !windows

package agent

import (
	"os"
	"testing"
)

// restricted reports whether path is for its owner alone, and the
// administrators.
func restricted(t *testing.T, path string) bool {
	t.Helper()
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return fi.Mode().Perm()&0o077 == 0
}
