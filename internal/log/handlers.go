package log

import (
	"context"
	"errors"
	"log/slog"
)

// Fanout is a handler that passes every record to each of hs that is
// enabled for its level.
func Fanout(hs ...slog.Handler) slog.Handler {
	return fanout(hs)
}

type fanout []slog.Handler

func (f fanout) Enabled(ctx context.Context, l slog.Level) bool {
	for _, h := range f {
		if h.Enabled(ctx, l) {
			return true
		}
	}
	return false
}

func (f fanout) Handle(ctx context.Context, r slog.Record) error {
	var errs []error
	for _, h := range f {
		if h.Enabled(ctx, r.Level) {
			errs = append(errs, h.Handle(ctx, r.Clone()))
		}
	}
	return errors.Join(errs...)
}

func (f fanout) WithAttrs(attrs []slog.Attr) slog.Handler {
	out := make(fanout, len(f))
	for i, h := range f {
		out[i] = h.WithAttrs(attrs)
	}
	return out
}

func (f fanout) WithGroup(name string) slog.Handler {
	out := make(fanout, len(f))
	for i, h := range f {
		out[i] = h.WithGroup(name)
	}
	return out
}

// MinLevel restricts h to records at or above min.
func MinLevel(h slog.Handler, min slog.Leveler) slog.Handler {
	return minLevel{Handler: h, min: min}
}

type minLevel struct {
	slog.Handler
	min slog.Leveler
}

func (m minLevel) Enabled(ctx context.Context, l slog.Level) bool {
	return l >= m.min.Level() && m.Handler.Enabled(ctx, l)
}

func (m minLevel) WithAttrs(attrs []slog.Attr) slog.Handler {
	return minLevel{Handler: m.Handler.WithAttrs(attrs), min: m.min}
}

func (m minLevel) WithGroup(name string) slog.Handler {
	return minLevel{Handler: m.Handler.WithGroup(name), min: m.min}
}

// InstallDefault makes slog's default logger, and with it the standard
// library's log package, write through L: third-party and older code
// that logs with slog.Default() or log.Printf ends up in the same JSON
// output (and OTLP export) as everything else. It follows later
// changes to L (base fields, the log file, the OTLP sink).
func InstallDefault() {
	slog.SetDefault(slog.New(liveHandler{}))
}

// liveHandler delegates to L's current handler, replaying the attrs
// and groups it was derived with.
type liveHandler struct {
	derive []func(slog.Handler) slog.Handler
}

func (h liveHandler) current() slog.Handler {
	mu.Lock()
	c := L.Handler()
	mu.Unlock()
	for _, d := range h.derive {
		c = d(c)
	}
	return c
}

func (h liveHandler) Enabled(ctx context.Context, l slog.Level) bool {
	return h.current().Enabled(ctx, l)
}

func (h liveHandler) Handle(ctx context.Context, r slog.Record) error {
	return h.current().Handle(ctx, r)
}

func (h liveHandler) with(d func(slog.Handler) slog.Handler) liveHandler {
	return liveHandler{derive: append(append([]func(slog.Handler) slog.Handler(nil), h.derive...), d)}
}

func (h liveHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return h.with(func(c slog.Handler) slog.Handler { return c.WithAttrs(attrs) })
}

func (h liveHandler) WithGroup(name string) slog.Handler {
	return h.with(func(c slog.Handler) slog.Handler { return c.WithGroup(name) })
}
