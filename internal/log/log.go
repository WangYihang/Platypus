// Package log provides JSON-formatted structured logging built on
// log/slog. The server logs JSON to stdout, and also to a rotating
// file when one is configured (Init); the agent installs its own
// handler (SetHandler) so it can forward lines to the server. It keeps
// the legacy format-string API (Info/Warn/Error/etc.) so existing call
// sites keep working while emitting JSON on the wire.
package log

import (
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"sync"
)

// L is the shared structured logger. Use it directly for new code that
// wants typed attrs (e.g. L.Info("listener_ready", "port", 13337)).
var L *slog.Logger

var (
	mu sync.Mutex
	// out is where JSON lines go: stdout, plus the log file when one
	// is open.
	out     io.Writer = os.Stdout
	logFile io.Closer
	// extra is an optional second sink (OTLP log export). It sees
	// every line L logs at the shared level and every forwarded line.
	extra slog.Handler
	// base are the attributes SetBaseFields added, re-applied when the
	// handler is rebuilt.
	base []any
	// forwarded logs lines that agents forwarded (Forwarded).
	forwarded *slog.Logger
	// level is shared by every handler L is built with, so SetLevel
	// takes effect on the existing logger.
	level slog.LevelVar
)

// resolveLevel honours PLATYPUS_LOG_LEVEL so operators can flip on
// debug output without rebuilding. Unrecognised values fall back to INFO.
// The server later re-applies its validated --log-level via SetLevel.
func resolveLevel() slog.Level {
	return parseLevel(os.Getenv("PLATYPUS_LOG_LEVEL"))
}

// SetLevel changes the minimum level of L. Accepts debug, info, warn
// or error (case-insensitive); anything else selects info.
func SetLevel(name string) {
	level.Set(parseLevel(name))
}

// Level is the shared level variable, for handlers built outside this
// package that should follow SetLevel.
func Level() slog.Leveler { return &level }

func parseLevel(name string) slog.Level {
	switch strings.ToLower(name) {
	case "debug":
		return slog.LevelDebug
	case "warn":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

func init() {
	level.Set(resolveLevel())
	rebuild()
}

// FileConfig is the optional log file. An empty Path means stdout only.
type FileConfig struct {
	Path string
	// MaxBytes rotates the file once it would grow past this size.
	MaxBytes int64
	// MaxBackups is how many rotated files (Path.1 ... Path.N) are kept.
	MaxBackups int
}

// Init points the server logger at stdout and, when cfg.Path is set,
// at a size-rotated file as well (mode 0600). If the file cannot be
// opened the logger stays on stdout and the error is returned.
func Init(cfg FileConfig) error {
	mu.Lock()
	defer mu.Unlock()
	level.Set(resolveLevel())
	closeFileLocked()
	out = os.Stdout
	var err error
	if cfg.Path != "" {
		var f *RotatingFile
		f, err = OpenRotating(cfg.Path, cfg.MaxBytes, cfg.MaxBackups)
		if err == nil {
			logFile = f
			out = io.MultiWriter(os.Stdout, f)
		}
	}
	rebuildLocked()
	return err
}

// SetExtraHandler adds (or, with nil, removes) a second sink that
// receives every line besides the JSON output: the OTLP log export.
func SetExtraHandler(h slog.Handler) {
	mu.Lock()
	defer mu.Unlock()
	extra = h
	rebuildLocked()
}

// SetHandler replaces L's handler with h (wrapped with trace
// correlation and the base fields). The agent uses it to tee its
// lines into the log forwarder.
func SetHandler(h slog.Handler) {
	mu.Lock()
	defer mu.Unlock()
	L = slog.New(WithTrace(h)).With(base...)
}

// NewHandler is a handler on w at the shared level, in "json" (the
// default) or "text" format.
func NewHandler(w io.Writer, format string) slog.Handler {
	opts := &slog.HandlerOptions{Level: &level}
	if strings.EqualFold(format, "text") {
		return slog.NewTextHandler(w, opts)
	}
	return slog.NewJSONHandler(w, opts)
}

func rebuild() {
	mu.Lock()
	defer mu.Unlock()
	rebuildLocked()
}

// rebuildLocked builds L (shared level) and the forwarded-line logger
// (every level: the agent already applied its project's forwarding
// level) on the current outputs.
func rebuildLocked() {
	var h slog.Handler = slog.NewJSONHandler(out, &slog.HandlerOptions{Level: &level})
	fwd := slog.Handler(slog.NewJSONHandler(out, &slog.HandlerOptions{Level: slog.LevelDebug}))
	if extra != nil {
		h = Fanout(h, MinLevel(extra, &level))
		fwd = Fanout(fwd, extra)
	}
	L = slog.New(WithTrace(h)).With(base...)
	forwarded = slog.New(fwd)
}

// Forwarded is the logger for lines agents forwarded. It writes to the
// same outputs as L, without the server's base fields and regardless
// of the server's own --log-level.
func Forwarded() *slog.Logger {
	mu.Lock()
	defer mu.Unlock()
	return forwarded
}

func closeFileLocked() {
	if logFile != nil {
		_ = logFile.Close()
		logFile = nil
	}
}

// Close flushes and closes the log file if one is open, leaving the
// logger on stdout.
func Close() error {
	mu.Lock()
	defer mu.Unlock()
	closeFileLocked()
	out = os.Stdout
	rebuildLocked()
	return nil
}

// SetBaseFields permanently extends L with a fixed set of attributes
// emitted on every subsequent log line. Call exactly once at process
// startup with whatever always-on context the binary has —
// service, hostname, agent_id, version. Not safe to call concurrently
// with active log calls; the contract is "wire it in main() before
// goroutines spawn".
func SetBaseFields(attrs ...any) {
	mu.Lock()
	defer mu.Unlock()
	base = append(base, attrs...)
	L = L.With(attrs...)
}

func Data(format string, a ...interface{}) {
	L.Info(fmt.Sprintf(format, a...), "kind", "data")
}

func Debug(format string, a ...interface{}) {
	L.Debug(fmt.Sprintf(format, a...))
}

func Info(format string, a ...interface{}) {
	L.Info(fmt.Sprintf(format, a...))
}

func Error(format string, a ...interface{}) {
	L.Error(fmt.Sprintf(format, a...))
}

func Warn(format string, a ...interface{}) {
	L.Warn(fmt.Sprintf(format, a...))
}

func Success(format string, a ...interface{}) {
	L.Info(fmt.Sprintf(format, a...), "kind", "success")
}
