package mesh

import (
	"bytes"
	"errors"
	"log/slog"
	"strings"
	"testing"
)

func TestLogBrowseFailure_ErrorOnce(t *testing.T) {
	var buf bytes.Buffer
	n := &Node{logger: slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))}
	for range 3 {
		n.logBrowseFailure("mdns resolver", errors.New("no multicast"))
	}
	if e, d := strings.Count(buf.String(), "level=ERROR"), strings.Count(buf.String(), "level=DEBUG"); e != 1 || d != 2 {
		t.Errorf("%d errors and %d debug lines, want 1 and 2:\n%s", e, d, buf.String())
	}
}
