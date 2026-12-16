// Package secretfile implements the "<NAME>_FILE" convention used by
// Docker secrets and Kubernetes Secret volumes: instead of putting a
// secret in an environment variable (visible in `docker inspect`,
// /proc/<pid>/environ and crash dumps), the operator mounts it as a
// file and points the *_FILE setting at the path.
package secretfile

import (
	"fmt"
	"os"
	"strings"
)

// Read returns the contents of path with trailing line endings
// removed, so a file written by `echo secret > file` or a Kubernetes
// Secret with a trailing newline yields the bare value. Leading and
// inner whitespace is preserved: it may be part of the secret.
func Read(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return strings.TrimRight(string(data), "\r\n"), nil
}

// Resolve merges a direct value and its *_FILE counterpart. name is
// the human-facing setting name used in errors (e.g. "--ca-kek").
//
//   - neither set → "", nil
//   - only value  → value
//   - only file   → the file's contents (see Read)
//   - both set    → error: the operator must pick one source
func Resolve(name, value, file string) (string, error) {
	if file == "" {
		return value, nil
	}
	if value != "" {
		return "", fmt.Errorf("%s and %s-file are both set; set only one of them", name, name)
	}
	v, err := Read(file)
	if err != nil {
		return "", fmt.Errorf("%s-file: %w", name, err)
	}
	if v == "" {
		return "", fmt.Errorf("%s-file: %s is empty", name, file)
	}
	return v, nil
}
