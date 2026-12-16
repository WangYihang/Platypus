package logship

import (
	"context"
	"log/slog"

	"github.com/WangYihang/Platypus/internal/logfwd"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Attribute keys with a special meaning on the way to the server.
const (
	// KeyPluginID marks a plugin's host_log line (see
	// internal/agent/plugin/host_log.go); the line is forwarded with
	// source=plugin and this plugin id.
	KeyPluginID = "plugin_id"
	// keyPluginMsg carries the plugin's text on a host_log line,
	// whose slog message is the fixed "plugin.log".
	keyPluginMsg = "msg"
)

// skipKeys are per-process base fields the server already knows
// (it labels every line with the host and agent version itself).
var skipKeys = map[string]bool{
	"service": true, "hostname": true, "build_version": true, "build_commit": true, "agent_id": true,
}

// Handler returns a slog handler that writes every record next
// handles to next, and also offers records at or above the
// forwarding level to the shipper.
func (s *Shipper) Handler(next slog.Handler) slog.Handler {
	return &handler{s: s, next: next}
}

type handler struct {
	s     *Shipper
	next  slog.Handler
	attrs []slog.Attr
	group string
}

func (h *handler) Enabled(ctx context.Context, l slog.Level) bool {
	return h.next.Enabled(ctx, l) || h.s.Level().Allows(l)
}

func (h *handler) Handle(ctx context.Context, r slog.Record) error {
	var err error
	if h.next.Enabled(ctx, r.Level) {
		err = h.next.Handle(ctx, r)
	}
	if h.s.Level().Allows(r.Level) {
		h.s.Enqueue(h.record(r))
	}
	return err
}

func (h *handler) WithAttrs(attrs []slog.Attr) slog.Handler {
	c := *h
	c.next = h.next.WithAttrs(attrs)
	c.attrs = append(append([]slog.Attr(nil), h.attrs...), qualify(h.group, attrs)...)
	return &c
}

func (h *handler) WithGroup(name string) slog.Handler {
	c := *h
	c.next = h.next.WithGroup(name)
	c.group = joinKey(h.group, name)
	return &c
}

// record converts r into a wire record.
func (h *handler) record(r slog.Record) *v2pb.LogRecord {
	rec := &v2pb.LogRecord{
		UnixNano: r.Time.UnixNano(),
		Level:    logfwd.ProtoLevel(r.Level),
		Message:  r.Message,
		Source:   v2pb.LogSource_LOG_SOURCE_AGENT,
		Attrs:    map[string]string{},
	}
	for _, a := range h.attrs {
		addAttr(rec, a)
	}
	r.Attrs(func(a slog.Attr) bool {
		addAttr(rec, slog.Attr{Key: joinKey(h.group, a.Key), Value: a.Value})
		return true
	})
	if rec.PluginId != "" {
		rec.Source = v2pb.LogSource_LOG_SOURCE_PLUGIN
		if m, ok := rec.Attrs[keyPluginMsg]; ok {
			rec.Message = m
			delete(rec.Attrs, keyPluginMsg)
		}
	}
	return rec
}

func addAttr(rec *v2pb.LogRecord, a slog.Attr) {
	switch {
	case a.Key == "" || skipKeys[a.Key]:
	case a.Key == KeyPluginID:
		rec.PluginId = a.Value.Resolve().String()
	case len(rec.Attrs) <= logfwd.MaxAttrs:
		// One past the bound so logfwd.Bound sees, and counts, a cut.
		rec.Attrs[a.Key] = a.Value.Resolve().String()
	}
}

func qualify(group string, attrs []slog.Attr) []slog.Attr {
	if group == "" {
		return attrs
	}
	out := make([]slog.Attr, len(attrs))
	for i, a := range attrs {
		out[i] = slog.Attr{Key: joinKey(group, a.Key), Value: a.Value}
	}
	return out
}

func joinKey(group, key string) string {
	if group == "" {
		return key
	}
	return group + "." + key
}
