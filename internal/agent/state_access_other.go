//go:build !windows

package agent

func restrictTree(string) error { return nil }
