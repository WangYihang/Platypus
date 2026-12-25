//go:build !windows

package plugin

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

// Links with many ".." that lead to one another do not keep the agent busy:
// whoever may make a link chooses them.
func TestPathWalk_Ends(t *testing.T) {
	f := newFSAtFixture(t)
	const depth = 600
	down := strings.Repeat("d/", depth)
	if err := os.MkdirAll(filepath.Join(f.allowed, down), 0o700); err != nil {
		t.Fatal(err)
	}
	name := func(i int) string { return "l" + string(rune('A'+i)) }
	for i := range maxLinks {
		symlink(t, down+strings.Repeat("../d/", 180)+strings.Repeat("../", depth)+name(i+1), filepath.Join(f.allowed, name(i)))
	}
	before := fdCount()
	if _, err := f.pctx.openFSRead(filepath.Join(f.allowed, name(0))); !errors.Is(err, unix.ELOOP) {
		t.Errorf("openFSRead: %v", err)
	}
	var w pathWalk
	_, err := w.to(filepath.Join(f.allowed, name(0)))
	w.close()
	// Not for the number of links, which allows many more steps.
	if !errors.Is(err, unix.ELOOP) || w.steps != maxSteps+1 || w.links > maxLinks {
		t.Errorf("%v after %d steps and %d links", err, w.steps, w.links)
	}
	if after := fdCount(); after != before {
		t.Errorf("%d files are open, before %d", after, before)
	}
}

func fdCount() int {
	n := 0
	for fd := range 1024 {
		if _, err := unix.FcntlInt(uintptr(fd), unix.F_GETFD, 0); err == nil {
			n++
		}
	}
	return n
}
