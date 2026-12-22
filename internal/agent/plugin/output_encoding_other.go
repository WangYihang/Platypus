//go:build !windows

package plugin

// fromOEM: only Windows has code pages.
func fromOEM([]byte) (string, bool) { return "", false }
