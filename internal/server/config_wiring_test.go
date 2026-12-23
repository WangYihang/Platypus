package server

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/WangYihang/Platypus/internal/utils/config"
)

// The marketplace bundle under <data-dir> is only auto-detected in
// --dev; containers name it explicitly with --plugin-index.
func TestResolvePluginIndex(t *testing.T) {
	dir := t.TempDir()
	bundle := filepath.Join(dir, "plugin-marketplace", "index.json")
	if err := os.MkdirAll(filepath.Dir(bundle), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bundle, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name string
		cfg  config.Options
		want string
	}{
		{"explicit wins", config.Options{DataDir: dir, Dev: true, PluginIndex: "https://x/index.json"}, "https://x/index.json"},
		{"dev auto-detects", config.Options{DataDir: dir, Dev: true}, "file://" + bundle},
		{"no auto-detect outside dev", config.Options{DataDir: dir}, ""},
		{"dev without bundle", config.Options{DataDir: t.TempDir(), Dev: true}, ""},
	}
	for _, c := range cases {
		if got := resolvePluginIndex(&c.cfg); got != c.want {
			t.Errorf("%s: got %q; want %q", c.name, got, c.want)
		}
	}
}
