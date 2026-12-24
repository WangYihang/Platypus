package cli

import (
	"bytes"
	"io"
	"strings"
	"testing"
	"testing/iotest"
	"time"
)

func TestProgress(t *testing.T) {
	var out bytes.Buffer
	p := &progress{out: &out, name: "big.iso"}
	p.show(3<<29, 3<<30)
	if !strings.Contains(out.String(), "big.iso  1.5 GiB of 3.0 GiB (50%)") {
		t.Errorf("a file: %q", out.String())
	}

	out.Reset()
	p.shown = time.Time{}
	if _, err := io.Copy(io.Discard, p.reader(iotest.OneByteReader(strings.NewReader("abc")))); err != nil || !strings.Contains(out.String(), "big.iso  1 B") {
		t.Errorf("a directory: %q, %v", out.String(), err)
	}
}
