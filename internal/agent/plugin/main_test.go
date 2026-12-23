package plugin

import (
	"os"
	"testing"

	"github.com/tetratelabs/wazero"
)

// TestMain keeps the machine code of each module for the whole run: most
// tests install the same few plugins into a registry of their own, and
// compiling them took most of the time.
func TestMain(m *testing.M) {
	cache := wazero.NewCompilationCache()
	compilerConfig = func() wazero.RuntimeConfig {
		return wazero.NewRuntimeConfig().WithCompilationCache(cache)
	}
	os.Exit(m.Run())
}
