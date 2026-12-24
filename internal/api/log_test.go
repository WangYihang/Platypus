package api

import (
	"bytes"
	"log/slog"
	"os"
	"sync"
	"testing"

	"github.com/WangYihang/Platypus/internal/log"
)

// logged is a second place for the log of all tests, which holds it while a
// test asks for it. The log itself is set once, by TestMain: the links of an
// earlier test may still write to it.
var logged capturedLog

type capturedLog struct {
	mu sync.Mutex
	on bool
	b  bytes.Buffer
}

func (l *capturedLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.on {
		l.b.Write(p)
	}
	return len(p), nil
}

func (l *capturedLog) hold(on bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.on = on
	l.b.Reset()
}

func (l *capturedLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func setTestLog() {
	log.SetHandler(log.Fanout(log.NewHandler(os.Stdout, "json"),
		slog.NewTextHandler(&logged, &slog.HandlerOptions{Level: slog.LevelDebug})))
}

// captureLog returns what the server logs from now on, debug lines too.
func captureLog(t *testing.T) func() string {
	t.Helper()
	logged.hold(true)
	t.Cleanup(func() { logged.hold(false) })
	return logged.String
}
