//go:build !unix

package diskfree

import "path/filepath"

// device tells drives apart; a volume that is mounted in a directory counts as
// the drive of that directory.
func device(dir string) string {
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	return filepath.VolumeName(dir)
}
