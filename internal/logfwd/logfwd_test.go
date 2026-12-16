package logfwd

import (
	"log/slog"
	"strings"
	"testing"
	"time"

	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

func TestParseLevel(t *testing.T) {
	for in, want := range map[string]Level{"off": LevelOff, "WARN": LevelWarn, "warning": LevelWarn, " debug ": LevelDebug, "error": LevelError, "info": LevelInfo} {
		if got, err := ParseLevel(in); err != nil || got != want {
			t.Errorf("ParseLevel(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "trace", "verbose"} {
		if _, err := ParseLevel(bad); err == nil {
			t.Errorf("ParseLevel(%q) accepted", bad)
		}
	}
}

func TestLevelConfigRoundTrip(t *testing.T) {
	for _, l := range Levels {
		if got := LevelFromConfig(l.Config()); got != l {
			t.Errorf("round trip %q = %q", l, got)
		}
	}
	if got := LevelFromConfig(nil); got != DefaultLevel {
		t.Errorf("nil config = %q, want default %q", got, DefaultLevel)
	}
}

func TestLevelAllows(t *testing.T) {
	cases := []struct {
		l    Level
		v    slog.Level
		want bool
	}{
		{LevelWarn, slog.LevelWarn, true},
		{LevelWarn, slog.LevelError, true},
		{LevelWarn, slog.LevelInfo, false},
		{LevelDebug, slog.LevelDebug, true},
		{LevelOff, slog.LevelError, false},
		{LevelError, slog.LevelWarn, false},
	}
	for _, c := range cases {
		if got := c.l.Allows(c.v); got != c.want {
			t.Errorf("%q.Allows(%v) = %v", c.l, c.v, got)
		}
	}
}

func TestBucket(t *testing.T) {
	now := time.Unix(0, 0)
	b := NewBucket(2, 3, func() time.Time { return now })
	for i := range 3 {
		if !b.Allow(1) {
			t.Fatalf("burst token %d refused", i)
		}
	}
	if b.Allow(1) {
		t.Fatal("empty bucket allowed")
	}
	now = now.Add(500 * time.Millisecond) // +1 token
	if !b.Allow(1) || b.Allow(1) {
		t.Fatal("refill at rate 2/s not applied")
	}
	now = now.Add(time.Hour) // capped at burst
	if !b.Allow(3) || b.Allow(1) {
		t.Fatal("refill not capped at burst")
	}
}

func TestNormalizeLabel(t *testing.T) {
	cases := map[string]string{
		"Web-01.Example.COM":     "web-01.example.com",
		"host name/with$odd":     "host_name_with_odd",
		"":                       "",
		strings.Repeat("a", 200): strings.Repeat("a", MaxLabelBytes),
	}
	for in, want := range cases {
		if got := NormalizeLabel(in, true); got != want {
			t.Errorf("NormalizeLabel(%q) = %q, want %q", in, got, want)
		}
	}
	if got := NormalizeLabel("v1.2.3+Dirty", false); got != "v1.2.3+Dirty" {
		t.Errorf("case kept: got %q", got)
	}
}

func TestBound(t *testing.T) {
	attrs := map[string]string{"bad key!": "v", "ok": strings.Repeat("x", MaxAttrValueBytes+10)}
	for i := range MaxAttrs + 5 {
		attrs[string(rune('a'+i%26))+strings.Repeat("k", i)] = "v"
	}
	rec := &v2pb.LogRecord{
		Message:  strings.Repeat("é", MaxMessageBytes), // 2 bytes per rune
		PluginId: "Com.Example/Plugin",
		Attrs:    attrs,
	}
	if !Bound(rec) {
		t.Fatal("Bound reported nothing cut")
	}
	if len(rec.Message) > MaxMessageBytes || !strings.HasPrefix(strings.Repeat("é", MaxMessageBytes), rec.Message) {
		t.Errorf("message not cut on a rune boundary: %d bytes", len(rec.Message))
	}
	if rec.PluginId != "com.example_plugin" {
		t.Errorf("plugin id = %q", rec.PluginId)
	}
	if len(rec.Attrs) > MaxAttrs {
		t.Errorf("%d attrs kept, max %d", len(rec.Attrs), MaxAttrs)
	}
	for k, v := range rec.Attrs {
		if len(k) > MaxAttrKeyBytes || len(v) > MaxAttrValueBytes || strings.ContainsAny(k, " !") {
			t.Errorf("attr %q=%d bytes out of bounds", k, len(v))
		}
	}
	small := &v2pb.LogRecord{Message: "hi", Attrs: map[string]string{"k": "v"}}
	if Bound(small) {
		t.Error("Bound cut a small record")
	}
}

func TestLevelMappings(t *testing.T) {
	for _, v := range []slog.Level{slog.LevelDebug, slog.LevelInfo, slog.LevelWarn, slog.LevelError} {
		if got := SlogLevel(ProtoLevel(v)); got != v {
			t.Errorf("slog %v -> proto -> %v", v, got)
		}
	}
	if LevelName(v2pb.LogLevel_LOG_LEVEL_WARN) != "warn" {
		t.Errorf("LevelName(warn) = %q", LevelName(v2pb.LogLevel_LOG_LEVEL_WARN))
	}
}
