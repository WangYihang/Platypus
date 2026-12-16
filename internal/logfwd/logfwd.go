// Package logfwd holds what the agent's log shipper and the server's
// log ingest share: forwarding levels, the token bucket both sides
// rate limit with, and the size bounds and label normalisation every
// forwarded line passes through.
package logfwd

import (
	"fmt"
	"log/slog"
	"strings"

	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Level is a forwarding level as operators write it: off, error,
// warn, info or debug.
type Level string

// Forwarding levels.
const (
	LevelOff   Level = "off"
	LevelError Level = "error"
	LevelWarn  Level = "warn"
	LevelInfo  Level = "info"
	LevelDebug Level = "debug"
)

// DefaultLevel is what a project forwards until an admin changes it.
const DefaultLevel = LevelWarn

// Levels lists every valid forwarding level, quietest first.
var Levels = []Level{LevelOff, LevelError, LevelWarn, LevelInfo, LevelDebug}

// ParseLevel validates a forwarding level (case-insensitive; "warning"
// is accepted for warn).
func ParseLevel(s string) (Level, error) {
	l := Level(strings.ToLower(strings.TrimSpace(s)))
	if l == "warning" {
		l = LevelWarn
	}
	for _, v := range Levels {
		if v == l {
			return l, nil
		}
	}
	return "", fmt.Errorf("log forwarding level %q: must be one of off, error, warn, info, debug", s)
}

// Config is the wire form of l.
func (l Level) Config() *v2pb.LogForwardConfig {
	if l == LevelOff {
		return &v2pb.LogForwardConfig{Off: true}
	}
	return &v2pb.LogForwardConfig{MinLevel: protoLevels[l]}
}

// LevelFromConfig is the inverse of Level.Config. A config with no
// level falls back to DefaultLevel.
func LevelFromConfig(c *v2pb.LogForwardConfig) Level {
	if c.GetOff() {
		return LevelOff
	}
	for l, p := range protoLevels {
		if p == c.GetMinLevel() {
			return l
		}
	}
	return DefaultLevel
}

// Allows reports whether a line at slog level v is forwarded at l.
func (l Level) Allows(v slog.Level) bool {
	if l == LevelOff {
		return false
	}
	return v >= slogLevels[l]
}

var protoLevels = map[Level]v2pb.LogLevel{
	LevelError: v2pb.LogLevel_LOG_LEVEL_ERROR,
	LevelWarn:  v2pb.LogLevel_LOG_LEVEL_WARN,
	LevelInfo:  v2pb.LogLevel_LOG_LEVEL_INFO,
	LevelDebug: v2pb.LogLevel_LOG_LEVEL_DEBUG,
}

var slogLevels = map[Level]slog.Level{
	LevelError: slog.LevelError,
	LevelWarn:  slog.LevelWarn,
	LevelInfo:  slog.LevelInfo,
	LevelDebug: slog.LevelDebug,
}

// ProtoLevel maps a slog level to the wire level.
func ProtoLevel(v slog.Level) v2pb.LogLevel {
	switch {
	case v >= slog.LevelError:
		return v2pb.LogLevel_LOG_LEVEL_ERROR
	case v >= slog.LevelWarn:
		return v2pb.LogLevel_LOG_LEVEL_WARN
	case v >= slog.LevelInfo:
		return v2pb.LogLevel_LOG_LEVEL_INFO
	}
	return v2pb.LogLevel_LOG_LEVEL_DEBUG
}

// SlogLevel maps a wire level to slog. Unknown values read as info.
func SlogLevel(l v2pb.LogLevel) slog.Level {
	switch l {
	case v2pb.LogLevel_LOG_LEVEL_DEBUG:
		return slog.LevelDebug
	case v2pb.LogLevel_LOG_LEVEL_WARN:
		return slog.LevelWarn
	case v2pb.LogLevel_LOG_LEVEL_ERROR:
		return slog.LevelError
	}
	return slog.LevelInfo
}

// LevelName is the lower-case name of a wire level (debug, info,
// warn, error).
func LevelName(l v2pb.LogLevel) string {
	return strings.ToLower(SlogLevel(l).String())
}
