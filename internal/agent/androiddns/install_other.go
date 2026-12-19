//go:build !android && !linux

package androiddns

// Install is a no-op outside Android/Linux; the package exists so the
// agent's main can call it unconditionally across the release matrix.
func Install() bool { return false }
