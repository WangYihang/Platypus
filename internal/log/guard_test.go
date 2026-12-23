package log

import (
	"bytes"
	"errors"
	"log/slog"
	"strings"
	"testing"
)

func TestGuard(t *testing.T) {
	var buf bytes.Buffer
	old := L
	L = slog.New(slog.NewJSONHandler(&buf, nil))
	t.Cleanup(func() { L = old })

	want := errors.New("failed")
	if err := Guard("work", func() error { return want }); !errors.Is(err, want) || buf.Len() > 0 {
		t.Fatalf("err = %v, log %q", err, buf.String())
	}
	var p *struct{ n int }
	err := Guard("work", func() error { p.n++; return nil })
	if err == nil || !strings.Contains(err.Error(), "work") {
		t.Fatalf("err = %v", err)
	}
	if out := buf.String(); !strings.Contains(out, "nil pointer") || !strings.Contains(out, "guard_test.go") {
		t.Fatalf("log = %s", out)
	}
}
