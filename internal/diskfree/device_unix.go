//go:build unix

package diskfree

import (
	"fmt"
	"os"
	"syscall"
)

// device tells file systems apart.
func device(dir string) string {
	st, err := os.Stat(dir)
	if err != nil {
		return dir
	}
	if s, ok := st.Sys().(*syscall.Stat_t); ok {
		return fmt.Sprint(s.Dev)
	}
	return dir
}
