package rfb

import (
	"errors"
	"io"
	"slices"
	"testing"
	"testing/synctest"
	"time"
)

// A long text takes its time on the way to the desktop, and what somebody types
// by hand takes none.
func TestTyping(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		took := func(keys int) time.Duration {
			began := time.Now()
			if _, err := toDesktop(false, slices.Repeat([]byte{msgKey, 1, 0, 0, 0, 0, 0, 'a'}, keys)); !errors.Is(err, io.EOF) {
				t.Fatal(err)
			}
			return time.Since(began).Round(time.Millisecond)
		}
		if d := took(keysAtOnce); d != 0 {
			t.Errorf("a few keys took %s", d)
		}
		if d, want := took(keysAtOnce+2*keysEachSecond), 2*time.Second; d != want {
			t.Errorf("many keys took %s, want %s", d, want)
		}
	})
}
