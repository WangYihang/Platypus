package server

import (
	"os"
	"testing"

	"github.com/WangYihang/Platypus/internal/utils/config"
)

// removeBootstrapSecret deletes the first-run secret file and is a
// no-op when it is already gone.
func TestRemoveBootstrapSecret(t *testing.T) {
	cfg := &config.Options{DataDir: t.TempDir()}
	path := bootstrapSecretPath(cfg)
	if err := os.WriteFile(path, []byte("s\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	removeBootstrapSecret(cfg)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("bootstrap.secret still there: %v", err)
	}
	removeBootstrapSecret(cfg)
}
