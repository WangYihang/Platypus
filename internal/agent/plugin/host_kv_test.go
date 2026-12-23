package plugin

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestValidKVKey(t *testing.T) {
	cases := []struct {
		key string
		ok  bool
	}{
		{"", false},
		{".", false},
		{"..", false},
		{".hidden", false},
		{"plain", true},
		{"a-b_c.d", true},
		{"with/slash", false},
		{"a b", false},
		{"a\x00b", false},
		{"abc/../etc/passwd", false},
	}
	for _, tc := range cases {
		t.Run(tc.key, func(t *testing.T) {
			if got := validKVKey(tc.key); got != tc.ok {
				t.Errorf("validKVKey(%q) = %v, want %v", tc.key, got, tc.ok)
			}
		})
	}
	// 129-char key — over the cap.
	long := make([]byte, 129)
	for i := range long {
		long[i] = 'a'
	}
	if validKVKey(string(long)) {
		t.Errorf("expected over-long key to be rejected")
	}
}

func TestKVRoom(t *testing.T) {
	dir := t.TempDir()
	for name, size := range map[string]int{"a": 10, "b": 30, ".c.1.tmp": 5} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(strings.Repeat("x", size)), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name     string
		key      string
		size     int64
		maxKeys  int
		maxBytes int64
		ok       bool
	}{
		{"a new key that fits", "n", 55, 3, 100, true},
		{"one byte too many", "n", 56, 3, 100, false},
		{"one key too many", "n", 1, 2, 100, false},
		{"replace at the key limit", "a", 20, 2, 100, true},
		{"grow over the size", "a", 66, 2, 100, false},
		{"shrink when over both limits", "b", 30, 1, 10, true},
	} {
		if err := kvRoom(dir, tc.key, tc.size, tc.maxKeys, tc.maxBytes); (err == nil) != tc.ok {
			t.Errorf("%s: %v, want ok=%v", tc.name, err, tc.ok)
		}
	}
}
