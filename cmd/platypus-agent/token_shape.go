package main

import (
	"encoding/base32"
	"log/slog"
	"strings"

	"github.com/WangYihang/Platypus/pkg/options"
)

func prepareInstallToken(logger *slog.Logger, opts *options.Options) {
	if opts.Token == "" {
		return
	}
	if trimmed, changed := trimInstallToken(opts.Token); changed {
		logger.Warn("trimmed surrounding whitespace from install token",
			slog.Int("raw_length", len(opts.Token)),
			slog.Int("length", len(trimmed)),
		)
		opts.Token = trimmed
	}
	logInstallTokenShape(logger, opts.Token)
}

// enrollmentTokenWellFormed mirrors the server's enrollment.Parse shape
// check (plt_<id>.<base32-secret>) so the agent can report a safe,
// non-secret diagnostic before burning retries on a request the server
// will always reject as malformed.
func enrollmentTokenWellFormed(raw string) bool {
	if !strings.HasPrefix(raw, "plt_") {
		return false
	}
	parts := strings.SplitN(strings.TrimPrefix(raw, "plt_"), ".", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return false
	}
	enc := base32.StdEncoding.WithPadding(base32.NoPadding)
	_, err := enc.DecodeString(strings.ToUpper(parts[1]))
	return err == nil
}

// tokenPrefixClass returns only a known, non-secret prefix category.
// It never echoes token bytes, so logs stay safe to forward.
func tokenPrefixClass(raw string) string {
	switch {
	case raw == "":
		return "empty"
	case strings.HasPrefix(raw, "plt_"):
		return "plt_"
	case strings.HasPrefix(raw, "pinst_"):
		return "pinst_"
	case strings.HasPrefix(raw, "dl_"):
		return "dl_"
	default:
		return "other"
	}
}

// trimInstallToken strips leading/trailing whitespace from the token.
// Tokens never contain whitespace by construction, so any surrounding
// whitespace is transport noise (copy/paste, shell, env). It reports
// whether anything changed so the caller can log a safe warning.
func trimInstallToken(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	return trimmed, trimmed != raw
}

func logInstallTokenShape(logger *slog.Logger, raw string) {
	logger.Info("install token loaded",
		slog.Int("length", len(raw)),
		slog.String("prefix_class", tokenPrefixClass(raw)),
		slog.Bool("well_formed", enrollmentTokenWellFormed(raw)),
	)
	if !enrollmentTokenWellFormed(raw) {
		logger.Warn("install token does not match the expected plt_<id>.<secret> shape; enrollment will likely be rejected",
			slog.Int("length", len(raw)),
			slog.String("prefix_class", tokenPrefixClass(raw)),
			slog.Bool("has_dot", strings.Contains(raw, ".")),
			slog.Int("dot_count", strings.Count(raw, ".")),
			slog.Int("first_dot_index", strings.Index(raw, ".")),
			slog.Int("equals_count", strings.Count(raw, "=")),
			slog.Bool("starts_agent_token_assignment", strings.HasPrefix(raw, "AGENT_TOKEN=")),
			slog.Bool("has_whitespace", strings.ContainsAny(raw, " \t\r\n")),
			slog.Bool("has_non_ascii", hasNonASCII(raw)),
		)
	}
}

func hasNonASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return true
		}
	}
	return false
}
