//go:build !windows

package agent

import "os"

func restrictTree(string) error { return nil }

// OwnDir makes the directory path, for the user of this process alone.
func OwnDir(path string) error { return os.MkdirAll(path, 0o700) }
