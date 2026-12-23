package log

import (
	"bytes"
	"context"
	stdlog "log"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFanoutAndMinLevel(t *testing.T) {
	var all, warnUp bytes.Buffer
	h := Fanout(
		slog.NewTextHandler(&all, &slog.HandlerOptions{Level: slog.LevelDebug}),
		MinLevel(slog.NewTextHandler(&warnUp, &slog.HandlerOptions{Level: slog.LevelDebug}), slog.LevelWarn),
	)
	l := slog.New(h).With("k", "v")
	l.Info("one")
	l.Warn("two")
	if strings.Count(all.String(), "\n") != 2 || strings.Count(warnUp.String(), "\n") != 1 {
		t.Fatalf("all=%q warn=%q", all.String(), warnUp.String())
	}
	if !strings.Contains(warnUp.String(), "k=v") {
		t.Error("WithAttrs not passed to every handler")
	}
	if !h.Enabled(context.Background(), slog.LevelDebug) {
		t.Error("fanout disabled while one child is enabled")
	}
}

func TestRotatingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "p.log")
	r, err := OpenRotating(path, 10, 2)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"aaaaaa\n", "bbbbbb\n", "cccccc\n", "dddddd\n"} {
		if _, err := r.Write([]byte(s)); err != nil {
			t.Fatal(err)
		}
	}
	_ = r.Close()
	read := func(p string) string {
		b, _ := os.ReadFile(p)
		return string(b)
	}
	if read(path) != "dddddd\n" || read(path+".1") != "cccccc\n" || read(path+".2") != "bbbbbb\n" {
		t.Fatalf("rotation: %q %q %q", read(path), read(path+".1"), read(path+".2"))
	}
	if _, err := os.Stat(path + ".3"); !os.IsNotExist(err) {
		t.Error("kept more backups than asked")
	}
	if st, _ := os.Stat(path); st.Mode().Perm() != 0o600 {
		t.Errorf("mode %v, want 0600", st.Mode().Perm())
	}
	if _, err := r.Write([]byte("x")); err == nil {
		t.Error("write after close succeeded")
	}
}

func TestRotatingFileNoBackups(t *testing.T) {
	path := filepath.Join(t.TempDir(), "p.log")
	r, err := OpenRotating(path, 4, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close() }()
	_, _ = r.Write([]byte("abc\n"))
	_, _ = r.Write([]byte("def\n"))
	if b, _ := os.ReadFile(path); string(b) != "def\n" {
		t.Errorf("file = %q", b)
	}
	if _, err := os.Stat(path + ".1"); !os.IsNotExist(err) {
		t.Error("backup written with MaxBackups 0")
	}
}

func TestInitFileAndExtraHandler(t *testing.T) {
	path := filepath.Join(t.TempDir(), "server.log")
	if err := Init(FileConfig{Path: path}); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = Close()
		base = nil
		rebuild()
	}()
	SetBaseFields("service", "test")
	var extra bytes.Buffer
	SetExtraHandler(slog.NewJSONHandler(&extra, &slog.HandlerOptions{Level: slog.LevelDebug}))
	defer SetExtraHandler(nil)

	L.Debug("hidden") // below the shared info level, also for the extra sink
	L.Info("shown")
	Forwarded().Debug("forwarded debug")
	b, _ := os.ReadFile(path)
	file := string(b)
	if strings.Contains(file, "hidden") || !strings.Contains(file, `"service":"test"`) || !strings.Contains(file, "forwarded debug") {
		t.Errorf("file = %q", file)
	}
	if strings.Contains(extra.String(), "hidden") || !strings.Contains(extra.String(), "shown") || !strings.Contains(extra.String(), "forwarded debug") {
		t.Errorf("extra = %q", extra.String())
	}
	if strings.Contains(extractLine(file, "forwarded debug"), `"service":"test"`) {
		t.Error("forwarded line carries the server's base fields")
	}
}

func extractLine(s, sub string) string {
	for _, l := range strings.Split(s, "\n") {
		if strings.Contains(l, sub) {
			return l
		}
	}
	return ""
}

func TestNewHandlerFormat(t *testing.T) {
	var buf bytes.Buffer
	slog.New(NewHandler(&buf, "text")).Warn("hello")
	if !strings.HasPrefix(buf.String(), "time=") {
		t.Errorf("text format: %q", buf.String())
	}
	buf.Reset()
	slog.New(NewHandler(&buf, "json")).Warn("hello")
	if !strings.HasPrefix(buf.String(), "{") {
		t.Errorf("json format: %q", buf.String())
	}
}

func TestInstallDefaultFollowsL(t *testing.T) {
	prev := slog.Default()
	defer slog.SetDefault(prev)
	var first, second bytes.Buffer
	SetHandler(slog.NewJSONHandler(&first, nil))
	defer func() { base = nil; rebuild() }()
	InstallDefault()
	link := slog.Default().With("component", "link")

	link.Info("one")
	SetHandler(slog.NewJSONHandler(&second, nil)) // e.g. the OTLP sink added later
	link.Info("two")
	stdlog.Print("three")

	if !strings.Contains(first.String(), `"msg":"one","component":"link"`) {
		t.Errorf("first = %q", first.String())
	}
	if !strings.Contains(second.String(), `"msg":"two","component":"link"`) || !strings.Contains(second.String(), `"msg":"three"`) {
		t.Errorf("second = %q", second.String())
	}
	if !slog.Default().WithGroup("g").Enabled(context.Background(), slog.LevelInfo) {
		t.Error("default logger disabled at info")
	}
}
